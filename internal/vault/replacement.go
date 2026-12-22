package vault

import (
	"context"
	"errors"
	"io/fs"
	"path"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

// Only editor saves own a draft. Property operations also expose the target
// path and revision so an uncertain result can be reconciled without a retry.
type replacement struct {
	operationID, source string
	draft               *SaveInput
	reportPath          bool
}

func (w *Workspace) replaceRefactorFile(ctx context.Context, dir *platform.Directory, read refactorRead, next []byte) error {
	if read.meta.ID != read.node.identity {
		return ErrConflict
	}
	_, err := w.publishReplacement(ctx, dir, read.node, read.raw, next, replacement{operationID: uuid.NewString(), source: "refactor"})
	return err
}

// publishReplacement is the commit boundary for existing vault documents.
// Callers authorize the operation and supply the exact bytes they inspected.
func (w *Workspace) publishReplacement(ctx context.Context, dir *platform.Directory, node Node, raw, next []byte, opts replacement) (Receipt, error) {
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if len(next) > MaxText {
		return Receipt{}, ErrExceeded
	}
	before, after := revision(raw), revision(next)
	out := Receipt{FileID: node.ID, Revision: after, IndexState: "pendingRescan"}
	if opts.reportPath {
		out.Path = node.Path
	}
	if opts.draft != nil {
		out.EditSeq = opts.draft.EditSeq
	}
	if before == after {
		if opts.draft != nil {
			w.clearDraft(node.Path, out.EditSeq)
		}
		return out, nil
	}
	stem := tempPrefix + uuid.NewString()
	record := Recovery{ID: opts.operationID, Path: node.Path, ParentID: dir.Info.ID,
		Before: before, After: after, Stage: stem + ".tmp", Backup: stem + ".bak", EditSeq: out.EditSeq}
	if input := opts.draft; input != nil {
		if err := w.putDraft(node, DraftInput{FileID: node.ID, BaseRevision: before,
			EditSeq: out.EditSeq, Text: input.Text}, after); err != nil {
			return Receipt{}, err
		}
		record.DraftID = w.currentDraftID(node.Path)
		w.phase("draft")
	}
	if err := w.writeRecovery(record); err != nil {
		return Receipt{}, err
	}
	w.phase("journal")
	if err := stageFile(dir, record.Stage, next); err != nil {
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	staged, err := dir.Stat(record.Stage)
	if err != nil {
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	pending, warning := w.prepareHistory(node.Path, node.identity, staged.ID, raw, next, before, after, opts.operationID, opts.source)
	abort := func(err error) (Receipt, error) {
		w.abortHistory(pending)
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	w.phase("stage")
	name := path.Base(node.Path)
	current, now, err := boundedRead(dir, name, MaxText)
	if err != nil || now.ID != node.identity || revision(current) != before || now.Links != 1 || now.ReadOnly {
		return abort(ErrConflict)
	}
	if err := ctx.Err(); err != nil {
		return abort(err)
	}
	replaceErr := w.replace(dir, name, record.Stage, record.Backup)
	w.phase("replace")
	final, actual, readErr := boundedRead(dir, name, MaxText)
	prior, _, backupErr := boundedRead(dir, record.Backup, MaxText)
	switch {
	case readErr == nil && backupErr == nil && actual.ID == staged.ID && revision(final) == after && revision(prior) == before:
		node.identity = actual.ID
		node.ReadOnly = actual.ReadOnly || actual.Links != 1
		w.nodes[node.ID] = node
		if opts.draft != nil {
			w.clearDraft(node.Path, out.EditSeq)
		}
		out.HistoryWarning = w.commitHistory(pending, warning)
		w.phase("cleanup")
		w.finishRecovery(dir, record)
		return out, nil
	case replaceErr != nil && readErr == nil && revision(final) == before && errors.Is(backupErr, fs.ErrNotExist):
		return abort(replaceErr)
	default:
		if opts.reportPath {
			return out, ErrUncertain
		}
		return Receipt{}, ErrUncertain
	}
}
