package vault

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"
)

type OpenDailyInput struct {
	OperationID string `json:"operationId"`
}

func (w *Workspace) openDailyExisting(relative string) (Receipt, error) {
	node, err := w.lookup(relative)
	if err != nil {
		return Receipt{}, err
	}
	if node.Kind != "note" {
		return Receipt{}, ErrTarget
	}
	doc, err := w.Read(node.ID)
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{FileID: node.ID, Path: node.Path, Revision: doc.Revision, Created: false}, nil
}

// OpenDaily resolves the current local daily path and opens the existing note
// or publishes a new one. beforeCreate is called only when a new file is
// required so read-only modes can still open an existing daily note.
func (w *Workspace) OpenDaily(ctx context.Context, input OpenDailyInput, beforeCreate func() error) (NoteResult, error) {
	if !validID(input.OperationID) {
		return NoteResult{}, ErrOperation
	}
	receipt, err := w.runOperation(input.OperationID, noteFingerprint("daily.open"), func() (Receipt, error) {
		settings, err := ReadNotesSettings(w.DataDir)
		if err != nil {
			return Receipt{}, err
		}
		now := w.nowTime()
		relative, err := ResolveDailyPath(settings.DailyMask, now)
		if err != nil {
			return Receipt{}, err
		}
		existing, err := w.openDailyExisting(relative)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return Receipt{}, err
		}
		if beforeCreate != nil {
			if err := beforeCreate(); err != nil {
				return Receipt{}, err
			}
		}
		parent := path.Dir(relative)
		folder := ""
		if parent != "." {
			folder = parent
		}
		name := path.Base(relative)
		stem := strings.TrimSuffix(name, path.Ext(name))
		content, err := w.RenderDailyContent(settings.DailyTemplate, localDate(now), stem, folder)
		if err != nil {
			return Receipt{}, err
		}
		dir, err := w.ensureDirectory(ctx, parent)
		if err != nil {
			return Receipt{}, err
		}
		defer dir.Close()
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		receipt, err := w.publishNew(ctx, dir, relative, []byte(content))
		if err != nil {
			if errors.Is(err, fs.ErrExist) {
				existing, readErr := w.openDailyExisting(relative)
				if readErr == nil {
					return existing, nil
				}
				return Receipt{}, readErr
			}
			return receipt, err
		}
		return receipt, nil
	})
	if err != nil {
		return NoteResult{}, err
	}
	node, err := w.node(receipt.FileID)
	if err != nil {
		node, err = w.lookup(receipt.Path)
		if err != nil {
			return NoteResult{}, err
		}
	}
	return NoteResult{Node: node, Revision: receipt.Revision, Created: receipt.Created}, nil
}
