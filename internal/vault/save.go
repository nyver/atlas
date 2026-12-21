package vault

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

type SaveInput struct {
	FileID           string `json:"fileId"`
	ExpectedRevision string `json:"expectedRevision"`
	Text             string `json:"text"`
	EditSeq          int    `json:"editSeq"`
	OperationID      string `json:"operationId"`
	NormalizeEOL     string `json:"normalizeEol"`
}

type Receipt struct {
	FileID         string          `json:"fileId"`
	Revision       string          `json:"revision"`
	EditSeq        int             `json:"editSeq"`
	IndexState     string          `json:"indexState"`
	Path           string          `json:"path,omitempty"`
	Created        bool            `json:"created,omitempty"`
	Attachment     *Attachment     `json:"attachment,omitempty"`
	HistoryWarning *HistoryWarning `json:"historyWarning,omitempty"`
}

type OperationStatus struct {
	Status  string   `json:"status"`
	Receipt *Receipt `json:"receipt,omitempty"`
}

type operation struct {
	fingerprint string
	at          time.Time
	receipt     Receipt
	err         error
}

const operationTTL = 10 * time.Minute

func (w *Workspace) Save(ctx context.Context, input SaveInput) (Receipt, error) {
	return w.saveSource(ctx, input, "manual")
}

// SaveSource records the snapshot origin (manual or auto) in local history.
func (w *Workspace) SaveSource(ctx context.Context, input SaveInput, source string) (Receipt, error) {
	return w.saveSource(ctx, input, source)
}

func (w *Workspace) saveSource(ctx context.Context, input SaveInput, source string) (Receipt, error) {
	if !validRevision(input.ExpectedRevision) || !validID(input.OperationID) || !validSeq(input.EditSeq) {
		return Receipt{}, ErrOperation
	}
	if len(input.Text) > MaxText {
		return Receipt{}, ErrExceeded
	}
	return w.runOperation(input.OperationID, saveFingerprint(input), func() (Receipt, error) {
		return w.save(ctx, input, source)
	})
}

func saveFingerprint(input SaveInput) string {
	return fingerprint(input.FileID, input.ExpectedRevision, input.NormalizeEOL, input.Text, input.EditSeq)
}

type FileInspection struct {
	FileID   string `json:"fileId"`
	Path     string `json:"path"`
	Identity string `json:"identity"`
	Revision string `json:"revision"`
	Text     string `json:"text"`
	Raw      []byte `json:"-"`
	BOM      bool   `json:"bom"`
	EOL      string `json:"eol"`
	ReadOnly bool   `json:"readOnly"`
}

// Inspect reads the current raw bytes, revision, and durable identity without
// registering new nodes or mutating drafts. Callers must still validate the
// revision before any write.
func (w *Workspace) Inspect(id string) (FileInspection, error) {
	node, err := w.node(id)
	if err != nil {
		return FileInspection{}, err
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return FileInspection{}, err
	}
	defer dir.Close()
	raw, meta, err := boundedRead(dir, path.Base(node.Path), MaxText)
	if err != nil {
		return FileInspection{}, err
	}
	doc := document(node, raw)
	return FileInspection{FileID: node.ID, Path: node.Path, Identity: meta.ID, Revision: doc.Revision,
		Text: doc.Text, Raw: raw, BOM: doc.BOM, EOL: doc.EOL, ReadOnly: doc.ReadOnly || meta.ReadOnly || meta.Links != 1}, nil
}

// ExpectedRevision applies the same durable encoding Save would use without
// writing anything. It returns the revision and exact bytes for the next save.
func (w *Workspace) ExpectedRevision(id, expectedRevision, text, normalizeEOL string) (string, []byte, error) {
	if !validRevision(expectedRevision) {
		return "", nil, ErrOperation
	}
	node, err := w.node(id)
	if err != nil {
		return "", nil, err
	}
	if !editable(node) {
		return "", nil, ErrReadOnly
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return "", nil, err
	}
	defer dir.Close()
	raw, meta, err := boundedRead(dir, path.Base(node.Path), MaxText)
	if err != nil {
		return "", nil, err
	}
	doc := document(node, raw)
	if doc.Revision != expectedRevision || meta.ID != node.identity || doc.ReadOnly || meta.ReadOnly || meta.Links != 1 {
		if doc.Revision != expectedRevision || meta.ID != node.identity {
			return "", nil, ErrConflict
		}
		return "", nil, ErrReadOnly
	}
	next, err := encode(doc, text, normalizeEOL, raw)
	if err != nil {
		return "", nil, err
	}
	if len(next) > MaxText {
		return "", nil, ErrExceeded
	}
	return revision(next), next, nil
}

type RestoreInput struct {
	FileID           string `json:"fileId"`
	ExpectedRevision string `json:"expectedRevision"`
	Raw              []byte `json:"-"`
	OperationID      string `json:"operationId"`
}

// Restore publishes exact original bytes through the same recovery journal and
// revision checks as Save. It never touches editor drafts.
func (w *Workspace) Restore(ctx context.Context, input RestoreInput) (Receipt, error) {
	return w.RestoreSource(ctx, input, "restore")
}

func (w *Workspace) RestoreSource(ctx context.Context, input RestoreInput, source string) (Receipt, error) {
	if !validRevision(input.ExpectedRevision) || !validID(input.OperationID) || len(input.Raw) > MaxText {
		return Receipt{}, ErrOperation
	}
	return w.runOperation(input.OperationID,
		fingerprint("restore", input.FileID, input.ExpectedRevision, revision(input.Raw)),
		func() (Receipt, error) { return w.restore(ctx, input, source) })
}

func (w *Workspace) restore(ctx context.Context, input RestoreInput, source string) (Receipt, error) {
	node, err := w.node(input.FileID)
	if err != nil {
		return Receipt{}, err
	}
	if !editable(node) {
		return Receipt{}, ErrReadOnly
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return Receipt{}, err
	}
	defer dir.Close()
	name := path.Base(node.Path)
	raw, meta, err := boundedRead(dir, name, MaxText)
	if err != nil {
		return Receipt{}, err
	}
	doc := document(node, raw)
	if doc.Revision != input.ExpectedRevision || meta.ID != node.identity {
		return Receipt{}, ErrConflict
	}
	if doc.ReadOnly || meta.ReadOnly || meta.Links != 1 {
		return Receipt{}, ErrReadOnly
	}
	if w.blocked(node.Path) {
		return Receipt{}, ErrUncertain
	}
	after := revision(input.Raw)
	if after == doc.Revision {
		return Receipt{FileID: node.ID, Revision: after, IndexState: "pendingRescan"}, nil
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	stem := tempPrefix + uuid.NewString()
	record := Recovery{ID: input.OperationID, Path: node.Path, ParentID: dir.Info.ID,
		Before: doc.Revision, After: after, Stage: stem + ".tmp", Backup: stem + ".bak"}
	if err := w.writeRecovery(record); err != nil {
		return Receipt{}, err
	}
	w.phase("journal")
	historyPending, historyWarning := w.prepareHistory(node.Path, node.identity, raw, input.Raw,
		doc.Revision, after, input.OperationID, source)
	if err := stageFile(dir, record.Stage, input.Raw); err != nil {
		w.abortHistory(historyPending)
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	w.phase("stage")
	current, now, err := boundedRead(dir, name, MaxText)
	if err != nil || now.ID != meta.ID || revision(current) != doc.Revision || now.Links != 1 {
		w.abortHistory(historyPending)
		w.finishRecovery(dir, record)
		return Receipt{}, ErrConflict
	}
	if err := ctx.Err(); err != nil {
		w.abortHistory(historyPending)
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	replaceErr := w.replace(dir, name, record.Stage, record.Backup)
	w.phase("replace")
	final, actual, readErr := boundedRead(dir, name, MaxText)
	prior, _, backupErr := boundedRead(dir, record.Backup, MaxText)
	switch {
	case readErr == nil && backupErr == nil && revision(final) == record.After && revision(prior) == record.Before:
		node.identity = actual.ID
		w.nodes[node.ID] = node
		if historyPending.ID != "" {
			if publishWarning := w.publishHistory(historyPending, actual.ID); publishWarning != nil {
				historyWarning = publishWarning
			}
		}
		w.phase("cleanup")
		w.finishRecovery(dir, record)
		return Receipt{FileID: node.ID, Revision: record.After, IndexState: "pendingRescan", HistoryWarning: historyWarning}, nil
	case replaceErr != nil && readErr == nil && revision(final) == record.Before && errors.Is(backupErr, fs.ErrNotExist):
		w.abortHistory(historyPending)
		w.finishRecovery(dir, record)
		return Receipt{}, replaceErr
	default:
		return Receipt{}, ErrUncertain
	}
}

func (w *Workspace) HasOperation(id string) bool {
	op, ok := w.operations[id]
	return ok && time.Since(op.at) <= operationTTL
}

func (w *Workspace) ReplaySave(input SaveInput) (Receipt, bool, error) {
	if !w.HasOperation(input.OperationID) {
		return Receipt{}, false, nil
	}
	op := w.operations[input.OperationID]
	if len(input.Text) > MaxText || op.fingerprint != saveFingerprint(input) {
		return Receipt{}, true, ErrOperation
	}
	return op.receipt, true, op.err
}

func (w *Workspace) save(ctx context.Context, input SaveInput, source string) (Receipt, error) {
	node, err := w.node(input.FileID)
	if err != nil {
		return Receipt{}, err
	}
	if !editable(node) {
		return Receipt{}, ErrReadOnly
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return Receipt{}, err
	}
	defer dir.Close()
	name := path.Base(node.Path)
	raw, meta, err := boundedRead(dir, name, MaxText)
	if err != nil {
		return Receipt{}, err
	}
	node.ReadOnly = meta.ReadOnly || meta.Links != 1
	doc := document(node, raw)
	if doc.Revision != input.ExpectedRevision || meta.ID != node.identity {
		return Receipt{}, ErrConflict
	}
	if doc.ReadOnly {
		return Receipt{}, ErrReadOnly
	}
	if w.blocked(node.Path) {
		return Receipt{}, ErrUncertain
	}
	next, err := encode(doc, input.Text, input.NormalizeEOL, raw)
	if err != nil {
		return Receipt{}, err
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	nextRevision := revision(next)
	if nextRevision == doc.Revision {
		w.clearDraft(node.Path, input.EditSeq)
		return Receipt{FileID: node.ID, Revision: nextRevision, EditSeq: input.EditSeq, IndexState: "pendingRescan"}, nil
	}
	// Persist the submitted buffer first. Recovery never relies on the WebView
	// staying alive or on a temporary file still being listed after a failure.
	if err := w.putDraft(node, DraftInput{
		FileID: input.FileID, BaseRevision: input.ExpectedRevision, EditSeq: input.EditSeq, Text: input.Text,
	}, nextRevision); err != nil {
		return Receipt{}, err
	}
	w.phase("draft")
	stem := tempPrefix + uuid.NewString()
	record := Recovery{ID: input.OperationID, Path: node.Path, ParentID: dir.Info.ID,
		Before: doc.Revision, After: nextRevision, Stage: stem + ".tmp", Backup: stem + ".bak", EditSeq: input.EditSeq,
		DraftID: w.currentDraftID(node.Path)}
	if err := w.writeRecovery(record); err != nil {
		return Receipt{}, err
	}
	w.phase("journal")
	historyPending, historyWarning := w.prepareHistory(node.Path, node.identity, raw, next,
		doc.Revision, nextRevision, input.OperationID, source)
	if err := stageFile(dir, record.Stage, next); err != nil {
		w.abortHistory(historyPending)
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	w.phase("stage")
	current, now, err := boundedRead(dir, name, MaxText)
	if err != nil || now.ID != meta.ID || revision(current) != doc.Revision || now.Links != 1 {
		w.abortHistory(historyPending)
		w.finishRecovery(dir, record)
		return Receipt{}, ErrConflict
	}
	if err := ctx.Err(); err != nil {
		w.abortHistory(historyPending)
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	replaceErr := w.replace(dir, name, record.Stage, record.Backup)
	w.phase("replace")
	final, actual, readErr := boundedRead(dir, name, MaxText)
	prior, _, backupErr := boundedRead(dir, record.Backup, MaxText)
	switch {
	case readErr == nil && backupErr == nil && revision(final) == record.After && revision(prior) == record.Before:
		node.identity = actual.ID
		w.nodes[node.ID] = node
		w.clearDraft(node.Path, input.EditSeq)
		if historyPending.ID != "" {
			if publishWarning := w.publishHistory(historyPending, actual.ID); publishWarning != nil {
				historyWarning = publishWarning
			}
		}
		w.phase("cleanup")
		w.finishRecovery(dir, record)
		return Receipt{FileID: node.ID, Revision: record.After, EditSeq: input.EditSeq, IndexState: "pendingRescan",
			HistoryWarning: historyWarning}, nil
	case replaceErr != nil && readErr == nil && revision(final) == record.Before && errors.Is(backupErr, fs.ErrNotExist):
		w.abortHistory(historyPending)
		w.finishRecovery(dir, record)
		return Receipt{}, replaceErr
	default:
		return Receipt{}, ErrUncertain
	}
}

func (w *Workspace) phase(name string) {
	if w.savePhase != nil {
		w.savePhase(name)
	}
}

func validID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value && id != uuid.Nil
}

func validSeq(seq int) bool {
	return seq >= 0 && seq <= 1<<31-1
}

func (w *Workspace) runOperation(id, fingerprint string, run func() (Receipt, error)) (Receipt, error) {
	if !validID(id) {
		return Receipt{}, ErrOperation
	}
	w.expireOperations()
	if old, ok := w.operations[id]; ok {
		if old.fingerprint != fingerprint {
			return Receipt{}, ErrOperation
		}
		old = w.reconcileOperation(id, old)
		return old.receipt, old.err
	}
	if len(w.operations) >= 1000 {
		var oldestID string
		var oldest time.Time
		for key, item := range w.operations {
			if oldestID == "" || item.at.Before(oldest) {
				oldest, oldestID = item.at, key
			}
		}
		delete(w.operations, oldestID)
	}
	receipt, err := run()
	w.operations[id] = operation{fingerprint, time.Now(), receipt, err}
	return receipt, err
}

func (w *Workspace) expireOperations() {
	cutoff := time.Now().Add(-operationTTL)
	for id, item := range w.operations {
		if item.at.Before(cutoff) {
			delete(w.operations, id)
		}
	}
}

func (w *Workspace) Operation(id string) OperationStatus {
	w.expireOperations()
	op, ok := w.operations[id]
	if !ok {
		return OperationStatus{Status: "unknown"}
	}
	op = w.reconcileOperation(id, op)
	switch {
	case errors.Is(op.err, ErrUncertain):
		status := OperationStatus{Status: "uncertain"}
		if op.receipt.Path != "" || op.receipt.Revision != "" {
			receipt := op.receipt
			status.Receipt = &receipt
		}
		return status
	case op.err != nil:
		return OperationStatus{Status: "failed"}
	default:
		return OperationStatus{Status: "saved", Receipt: &op.receipt}
	}
}

// reconcileOperation confirms an uncertain publication against the calculated
// path and expected revision. It never writes or publishes anything.
func (w *Workspace) reconcileOperation(id string, op operation) operation {
	if !errors.Is(op.err, ErrUncertain) || op.receipt.Path == "" || !validRevision(op.receipt.Revision) {
		return op
	}
	if op.receipt.Attachment != nil {
		return w.reconcileAttachmentOperation(id, op)
	}
	node, err := w.lookup(op.receipt.Path)
	if err != nil || node.Kind != "note" || !editable(node) {
		return op
	}
	doc, err := w.Read(node.ID)
	if err != nil || doc.Revision != op.receipt.Revision {
		return op
	}
	op.err = nil
	op.receipt.FileID = node.ID
	op.receipt.Revision = doc.Revision
	w.operations[id] = op
	return op
}

type CreateInput struct {
	ParentID    string `json:"parentId"`
	Name        string `json:"name"`
	OperationID string `json:"operationId"`
}

func (w *Workspace) Create(ctx context.Context, input CreateInput, folder bool) (Node, error) {
	name := input.Name
	if !validName(name) {
		return Node{}, ErrName
	}
	if !folder && objectKind(name, platform.Info{}) != "note" {
		name += ".md"
	}
	if !allowedName(name) {
		return Node{}, ErrName
	}
	receipt, err := w.runOperation(input.OperationID, fingerprint("create", input.ParentID, name, folder), func() (Receipt, error) {
		parent, err := w.node(input.ParentID)
		if err != nil || parent.Kind != "directory" {
			return Receipt{}, ErrStaleNode
		}
		dir, err := w.directory(parent.Path)
		if err != nil {
			return Receipt{}, err
		}
		defer dir.Close()
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		if folder {
			if err := dir.CreateDir(name); err != nil {
				return Receipt{}, err
			}
			data, err := dir.Stat(name)
			if err != nil {
				return Receipt{}, ErrUncertain
			}
			return Receipt{FileID: w.register(path.Join(parent.Path, name), data).ID}, nil
		}
		relative := path.Join(parent.Path, name)
		return w.publishNew(dir, relative, nil)
	})
	if err != nil {
		return Node{}, err
	}
	return w.node(receipt.FileID)
}

func stageFile(dir *platform.Directory, name string, data []byte) error {
	file, err := dir.CreateFile(name)
	if err != nil {
		return fmt.Errorf("create staging file: %w", err)
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = dir.Remove(name)
		return fmt.Errorf("flush and close staging file: %w", err)
	}
	return nil
}

// publishVerified stages complete initial bytes, publishes them without
// replacing an existing object and confirms the published contents.
func publishVerified(dir *platform.Directory, name string, data []byte) (platform.Info, error) {
	staged := tempPrefix + uuid.NewString() + ".tmp"
	if err := stageFile(dir, staged, data); err != nil {
		return platform.Info{}, err
	}
	defer dir.Remove(staged)
	if err := dir.Publish(staged, name); err != nil {
		return platform.Info{}, fmt.Errorf("publish staging file: %w", err)
	}
	raw, meta, err := boundedRead(dir, name, len(data))
	if err != nil || revision(raw) != revision(data) || meta.Directory || meta.Links != 1 {
		return platform.Info{}, ErrUncertain
	}
	return meta, nil
}

func publish(dir *platform.Directory, name string, data []byte) error {
	_, err := publishVerified(dir, name, data)
	return err
}

// SaveCopy is called only with a path returned by the native Save dialog.
func SaveCopy(ctx context.Context, destination, text string) error {
	return saveExport(ctx, destination, text, ".md")
}

func SaveDiagnosticReport(ctx context.Context, destination, text string) error {
	return saveExport(ctx, destination, text, ".json")
}

func saveExport(ctx context.Context, destination, text, extension string) error {
	if len(text) > MaxText {
		return ErrExceeded
	}
	if !allowedName(filepath.Base(destination)) || !strings.EqualFold(filepath.Ext(destination), extension) {
		return ErrName
	}
	dir, err := platform.OpenDirectory(filepath.Dir(destination))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	return publish(dir, filepath.Base(destination), []byte(text))
}

func ignoreAbsent(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
