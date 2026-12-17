package vault

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"atlas/internal/platform"
)

type DraftInput struct {
	FileID       string `json:"fileId"`
	BaseRevision string `json:"baseRevision"`
	Text         string `json:"text"`
	EditSeq      int    `json:"editSeq"`
}

type Draft struct {
	ID               string    `json:"id"`
	VaultID          string    `json:"vaultId"`
	Path             string    `json:"path"`
	BaseRevision     string    `json:"baseRevision"`
	Text             string    `json:"text"`
	EditSeq          int       `json:"editSeq"`
	UpdatedAt        time.Time `json:"updatedAt"`
	Checksum         string    `json:"checksum"`
	IntendedRevision string    `json:"intendedRevision,omitempty"`
}

type DraftEntry struct {
	Draft  Draft     `json:"draft"`
	Disk   *Document `json:"disk,omitempty"`
	Status string    `json:"status"`
}

type Recovery struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	ParentID string `json:"parentId"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Stage    string `json:"stage"`
	Backup   string `json:"backup"`
	EditSeq  int    `json:"editSeq"`
}

type RecoveryEntry struct {
	ID       string            `json:"id"`
	Path     string            `json:"path"`
	Versions []RecoveryVersion `json:"versions"`
}

type RecoveryVersion struct {
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Revision string `json:"revision"`
}

type RecoverySnapshot struct {
	Drafts     []DraftEntry    `json:"drafts"`
	Uncertain  []RecoveryEntry `json:"uncertain"`
	Unreadable int             `json:"unreadable"`
}

func fingerprint(value ...any) string {
	payload, _ := json.Marshal(value)
	return revision(payload)
}

func draftID(relative string) string {
	return revision([]byte(strings.ToLower(relative)))[7:]
}

func (w *Workspace) PutDraft(input DraftInput) error {
	node, err := w.node(input.FileID)
	if err != nil {
		return err
	}
	return w.putDraft(node, input, "")
}

func (w *Workspace) putDraft(node Node, input DraftInput, intended string) error {
	if !editable(node) || !validRevision(input.BaseRevision) || !validSeq(input.EditSeq) ||
		!utf8.ValidString(input.Text) || strings.ContainsRune(input.Text, '\r') {
		return ErrOperation
	}
	if len(input.Text) > MaxText {
		return ErrExceeded
	}
	id := draftID(node.Path)
	filename := filepath.Join(w.DataDir, "drafts", id+".json")
	var existing Draft
	if err := ReadJSON(filename, &existing); err == nil {
		if !w.validDraft(existing, id) {
			return ErrUncertain
		}
		if existing.EditSeq > input.EditSeq {
			return nil
		}
		if existing.EditSeq == input.EditSeq && existing.Text != input.Text {
			return ErrOperation
		}
		if intended == "" && input.EditSeq == existing.EditSeq {
			intended = existing.IntendedRevision
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	draft := Draft{ID: id, VaultID: w.VaultID, Path: node.Path, BaseRevision: input.BaseRevision,
		Text: input.Text, EditSeq: input.EditSeq, UpdatedAt: time.Now().UTC(), IntendedRevision: intended}
	draft.Checksum = draft.checksum()
	return WriteJSON(filename, draft)
}

func (d Draft) checksum() string {
	return fingerprint(d.ID, d.VaultID, d.Path, d.BaseRevision, d.Text, d.EditSeq, d.UpdatedAt, d.IntendedRevision)
}

func (w *Workspace) validDraft(draft Draft, id string) bool {
	return draft.valid(w.VaultID, id)
}

func (d Draft) valid(vaultID, id string) bool {
	return d.VaultID == vaultID && d.ID == id && draftID(d.Path) == id &&
		validRevision(d.BaseRevision) && validSeq(d.EditSeq) && d.Checksum == d.checksum()
}

// RecoveryPath inspects a service record without opening the original vault.
func RecoveryPath(vaultID, directory, name string, data []byte) (string, bool) {
	id, ok := strings.CutSuffix(name, ".json")
	if !ok {
		return "", false
	}
	switch directory {
	case "drafts":
		var draft Draft
		if json.Unmarshal(data, &draft) == nil && draft.valid(vaultID, id) && IndexPathAllowed(draft.Path) {
			return draft.Path, true
		}
	case "recovery":
		var record Recovery
		if json.Unmarshal(data, &record) == nil && record.valid(id) && IndexPathAllowed(record.Path) {
			return record.Path, true
		}
	}
	return "", false
}

func (w *Workspace) clearDraft(relative string, editSeq int) {
	id := draftID(relative)
	filename := filepath.Join(w.DataDir, "drafts", id+".json")
	var existing Draft
	if ReadJSON(filename, &existing) == nil && w.validDraft(existing, id) && existing.EditSeq <= editSeq {
		_ = os.Remove(filename)
	}
}

func (w *Workspace) RemoveDraft(id, checksum string) error {
	if len(id) != 64 || !validRevision("sha256:"+id) {
		return ErrOperation
	}
	filename := filepath.Join(w.DataDir, "drafts", id+".json")
	var old Draft
	if err := ReadJSON(filename, &old); err != nil {
		return err
	}
	if !w.validDraft(old, id) || old.Checksum != checksum {
		return ErrConflict
	}
	return os.Remove(filename)
}

func (w *Workspace) DraftID(fileID string) (string, error) {
	node, err := w.node(fileID)
	if err != nil {
		return "", err
	}
	return draftID(node.Path), nil
}

func (w *Workspace) DiscardBuffer(fileID string, seq int) error {
	id, err := w.DraftID(fileID)
	if err != nil || !validSeq(seq) {
		return ErrOperation
	}
	var old Draft
	err = ReadJSON(filepath.Join(w.DataDir, "drafts", id+".json"), &old)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !w.validDraft(old, id) || old.EditSeq > seq {
		return ErrConflict
	}
	return w.RemoveDraft(id, old.Checksum)
}

func (w *Workspace) writeRecovery(record Recovery) error {
	if err := WriteJSON(filepath.Join(w.DataDir, "recovery", record.ID+".json"), record); err != nil {
		return err
	}
	w.recovery[record.ID] = record
	return nil
}

func (w *Workspace) blocked(relative string) bool {
	for _, pending := range w.recovery {
		if strings.EqualFold(pending.Path, relative) {
			return true
		}
	}
	return false
}

func (w *Workspace) finishRecovery(dir *platform.Directory, record Recovery) {
	if ignoreAbsent(dir.Remove(record.Stage)) != nil || ignoreAbsent(dir.Remove(record.Backup)) != nil {
		return
	}
	if ignoreAbsent(os.Remove(filepath.Join(w.DataDir, "recovery", record.ID+".json"))) == nil {
		delete(w.recovery, record.ID)
	}
}

func (w *Workspace) CollectRecovery() (RecoverySnapshot, error) {
	out := RecoverySnapshot{Drafts: []DraftEntry{}, Uncertain: []RecoveryEntry{}}
	records, err := serviceEntries(filepath.Join(w.DataDir, "recovery"))
	if err != nil {
		return out, err
	}
	for _, filename := range records {
		var record Recovery
		id := strings.TrimSuffix(filepath.Base(filename), ".json")
		if ReadJSON(filename, &record) != nil || !record.valid(id) {
			out.Unreadable++
			continue
		}
		w.recovery[id] = record
		if item := w.reconcile(record); item != nil {
			out.Uncertain = append(out.Uncertain, *item)
		}
	}
	drafts, err := serviceEntries(filepath.Join(w.DataDir, "drafts"))
	if err != nil {
		return out, err
	}
	for _, filename := range drafts {
		var draft Draft
		id := strings.TrimSuffix(filepath.Base(filename), ".json")
		if ReadJSON(filename, &draft) != nil || !w.validDraft(draft, id) {
			out.Unreadable++
			continue
		}
		entry := DraftEntry{Draft: draft, Status: "missing"}
		if node, err := w.lookup(draft.Path); err == nil {
			if doc, err := w.readNode(node); err == nil {
				if doc.Revision == draft.IntendedRevision || (doc.Revision == draft.BaseRevision && doc.Text == draft.Text) {
					if w.RemoveDraft(draft.ID, draft.Checksum) == nil {
						continue
					}
				}
				entry.Disk = &doc
				entry.Status = "restore"
				if doc.Revision != draft.BaseRevision {
					entry.Status = "conflict"
				}
			}
		}
		out.Drafts = append(out.Drafts, entry)
	}
	return out, nil
}

func (r Recovery) valid(id string) bool {
	parent := path.Dir(r.Path)
	if path.Clean(r.Path) != r.Path || !allowedName(path.Base(r.Path)) || parent == ".." ||
		strings.HasPrefix(r.Path, "../") || strings.HasPrefix(r.Path, "/") {
		return false
	}
	stem := strings.TrimSuffix(r.Stage, ".tmp")
	return validID(id) && r.ID == id && validRevision(r.Before) && validRevision(r.After) && r.ParentID != "" &&
		strings.HasPrefix(stem, tempPrefix) && validID(strings.TrimPrefix(stem, tempPrefix)) &&
		r.Stage == stem+".tmp" && r.Backup == stem+".bak" && validSeq(r.EditSeq)
}

func (w *Workspace) reconcile(record Recovery) *RecoveryEntry {
	entry := &RecoveryEntry{ID: record.ID, Path: record.Path, Versions: []RecoveryVersion{}}
	dir, err := w.directory(path.Dir(record.Path))
	if err != nil {
		return entry
	}
	defer dir.Close()
	if dir.Info.ID != record.ParentID {
		return entry
	}
	name := path.Base(record.Path)
	disk, _, diskErr := boundedRead(dir, name, MaxText)
	backup, _, backupErr := boundedRead(dir, record.Backup, MaxText)
	stage, _, stageErr := boundedRead(dir, record.Stage, MaxText)
	diskRev, backupRev, stageRev := revision(disk), revision(backup), revision(stage)
	switch {
	case diskErr == nil && diskRev == record.After && backupErr == nil && backupRev == record.Before:
		w.clearDraft(record.Path, record.EditSeq)
		w.finishRecovery(dir, record)
		return nil
	case diskErr == nil && diskRev == record.Before && errors.Is(backupErr, fs.ErrNotExist) &&
		(errors.Is(stageErr, fs.ErrNotExist) || (stageErr == nil && stageRev == record.After)):
		w.finishRecovery(dir, record)
		return nil
	}
	for _, version := range []struct {
		name string
		raw  []byte
		err  error
	}{{"disk", disk, diskErr}, {"backup", backup, backupErr}, {"staged", stage, stageErr}} {
		if version.err == nil {
			doc := document(Node{}, version.raw)
			entry.Versions = append(entry.Versions, RecoveryVersion{version.name, doc.Text, doc.Revision})
		}
	}
	return entry
}

func serviceEntries(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".json") {
			result = append(result, filepath.Join(dir, entry.Name()))
		}
	}
	slices.Sort(result)
	return result, nil
}

func ReadJSON(filename string, dest any) error {
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close()
	limited := &io.LimitedReader{R: file, N: 6*MaxText + 65536}
	decoder := json.NewDecoder(limited)
	if err := decoder.Decode(dest); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF || limited.N == 0 {
		return ErrOperation
	}
	return nil
}

func WriteJSON(filename string, value any) error {
	parent := filepath.Dir(filename)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(parent, ".atlas-state-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(value)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filename)
}
