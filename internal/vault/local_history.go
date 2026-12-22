package vault

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	historyVersion   = 1
	HistoryMaxEvents = 100
	HistoryMaxBytes  = 256 << 20
	// HistoryMaxBlobSize bounds a single snapshot by the normal document limit.
	HistoryMaxBlobSize = MaxText
)

var (
	ErrHistoryDamaged  = errors.New("local history damaged")
	ErrHistorySnapshot = errors.New("history snapshot unavailable")
	ErrHistoryStale    = errors.New("history version changed")
	ErrHistoryProfile  = errors.New("history profile unavailable")
)

type HistoryEvent struct {
	ID          string    `json:"id"`
	OperationID string    `json:"operationId"`
	At          time.Time `json:"at"`
	Source      string    `json:"source"`
	Revision    string    `json:"revision"`
	Blob        string    `json:"blob"`
	Size        int64     `json:"size"`
}

type HistoryGap struct {
	OperationID string    `json:"operationId,omitempty"`
	At          time.Time `json:"at"`
	Source      string    `json:"source,omitempty"`
	Revision    string    `json:"revision,omitempty"`
	Reason      string    `json:"reason"`
}

type HistoryDocument struct {
	ID       string         `json:"id"`
	Path     string         `json:"path"`
	Identity string         `json:"identity,omitempty"`
	Revision string         `json:"revision,omitempty"`
	Events   []HistoryEvent `json:"events"`
	Gaps     []HistoryGap   `json:"gaps,omitempty"`
}

type historyManifest struct {
	Version int               `json:"schemaVersion"`
	Docs    []HistoryDocument `json:"docs"`
}

type HistoryWarning struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type HistoryLimits struct {
	MaxEvents int   `json:"maxEvents"`
	MaxBytes  int64 `json:"maxBytes"`
}

type HistoryView struct {
	DocumentID string         `json:"documentId,omitempty"`
	Path       string         `json:"path"`
	Events     []HistoryEvent `json:"events"`
	Incomplete bool           `json:"incomplete"`
	Warning    string         `json:"warning,omitempty"`
	Limits     HistoryLimits  `json:"limits"`
	UsageBytes int64          `json:"usageBytes"`
}

type HistoryVersionView struct {
	Event           HistoryEvent `json:"event"`
	Text            string       `json:"text"`
	CurrentRevision string       `json:"currentRevision"`
	Diff            string       `json:"diff"`
}

type historyPending struct {
	Version        int           `json:"schemaVersion"`
	ID             string        `json:"id"`
	OperationID    string        `json:"operationId"`
	DocumentID     string        `json:"documentId,omitempty"`
	Path           string        `json:"path"`
	BeforeIdentity string        `json:"beforeIdentity,omitempty"`
	AfterIdentity  string        `json:"afterIdentity,omitempty"`
	BeforeRevision string        `json:"beforeRevision"`
	AfterRevision  string        `json:"afterRevision"`
	Source         string        `json:"source"`
	At             time.Time     `json:"at"`
	Initial        *HistoryEvent `json:"initial,omitempty"`
	Event          HistoryEvent  `json:"event"`
	Raw            []byte        `json:"-"`
	AfterRaw       []byte        `json:"-"`
}

func validHistoryHash(value string) bool {
	if !strings.HasPrefix(value, "sha256:") || len(value) != 71 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value[7:])
	return err == nil
}

func historySource(value string) string {
	switch value {
	case "auto", "restore", "retry", "property", "refactor":
		return value
	case "initial":
		return "initial"
	default:
		return "manual"
	}
}

func historyDir(w *Workspace) string {
	return filepath.Join(w.DataDir, "history")
}

func historyManifestName(w *Workspace) string {
	return filepath.Join(historyDir(w), "manifest.json")
}

func historyBlobName(w *Workspace, blob string) string {
	return filepath.Join(historyDir(w), "blobs", strings.TrimPrefix(blob, "sha256:"))
}

func (w *Workspace) readHistoryManifest() (historyManifest, error) {
	file := historyManifest{Version: historyVersion, Docs: []HistoryDocument{}}
	err := ReadJSON(historyManifestName(w), &file)
	if errors.Is(err, fs.ErrNotExist) {
		return historyManifest{Version: historyVersion, Docs: []HistoryDocument{}}, nil
	}
	if err != nil {
		return historyManifest{}, errors.Join(ErrHistoryDamaged, err)
	}
	if err := validateHistoryManifest(file); err != nil {
		return w.repairHistoryManifest(file)
	}
	return file, nil
}

func validateHistoryManifest(file historyManifest) error {
	if file.Version != historyVersion {
		return ErrHistoryDamaged
	}
	seenDocs := map[string]bool{}
	seenPaths := map[string]bool{}
	for index := range file.Docs {
		doc := &file.Docs[index]
		if !validID(doc.ID) || seenDocs[doc.ID] || !IndexPathAllowed(doc.Path) || seenPaths[strings.ToLower(doc.Path)] {
			return ErrHistoryDamaged
		}
		seenDocs[doc.ID] = true
		seenPaths[strings.ToLower(doc.Path)] = true
		if doc.Events == nil {
			doc.Events = []HistoryEvent{}
		}
		if len(doc.Events) > HistoryMaxEvents {
			return ErrHistoryDamaged
		}
		seenEvents := map[string]bool{}
		for _, event := range doc.Events {
			if !validID(event.ID) || seenEvents[event.ID] || event.At.IsZero() || event.Source == "" ||
				!validRevision(event.Revision) || !validHistoryHash(event.Blob) || event.Blob != event.Revision ||
				event.Size < 0 || event.Size > HistoryMaxBlobSize {
				return ErrHistoryDamaged
			}
			seenEvents[event.ID] = true
		}
		for _, gap := range doc.Gaps {
			if gap.At.IsZero() || gap.Reason == "" {
				return ErrHistoryDamaged
			}
		}
	}
	return nil
}

func (w *Workspace) writeHistoryManifest(file historyManifest) error {
	file.Version = historyVersion
	if file.Docs == nil {
		file.Docs = []HistoryDocument{}
	}
	slices.SortFunc(file.Docs, func(a, b HistoryDocument) int {
		return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path))
	})
	if err := validateHistoryManifest(file); err != nil {
		return err
	}
	return WriteJSON(historyManifestName(w), file)
}

func (w *Workspace) historyPhase(name string) error {
	if w.historyFail != nil {
		return w.historyFail(name)
	}
	return nil
}

func (w *Workspace) writeHistoryBlob(blob string, raw []byte) error {
	if err := os.MkdirAll(filepath.Join(historyDir(w), "blobs"), 0700); err != nil {
		return err
	}
	name := historyBlobName(w, blob)
	if existing, err := os.ReadFile(name); err == nil {
		if len(existing) == len(raw) && revision(existing) == blob {
			return nil
		}
		if err := os.Remove(name); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(name)
	file, err := os.CreateTemp(parent, ".atlas-history-")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	writeErr := func() error {
		if _, err := file.Write(raw); err != nil {
			return err
		}
		return file.Sync()
	}()
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(temp, name)
}

func historyTotalBytes(file historyManifest) int64 {
	seen := map[string]int64{}
	for _, doc := range file.Docs {
		for _, event := range doc.Events {
			if _, ok := seen[event.Blob]; !ok {
				seen[event.Blob] = event.Size
			}
		}
	}
	var total int64
	for _, size := range seen {
		total += size
	}
	return total
}

func (w *Workspace) gcHistoryBlobs(file historyManifest) {
	referenced := map[string]bool{}
	for _, doc := range file.Docs {
		for _, event := range doc.Events {
			referenced[strings.TrimPrefix(event.Blob, "sha256:")] = true
		}
	}
	for _, pending := range w.historyPendingList() {
		referenced[strings.TrimPrefix(pending.Event.Blob, "sha256:")] = true
		if pending.Initial != nil {
			referenced[strings.TrimPrefix(pending.Initial.Blob, "sha256:")] = true
		}
	}
	entries, err := os.ReadDir(filepath.Join(historyDir(w), "blobs"))
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || referenced[entry.Name()] {
			continue
		}
		_ = os.Remove(filepath.Join(historyDir(w), "blobs", entry.Name()))
	}
}

func (w *Workspace) trimHistory(file *historyManifest) {
	// Per-document limit: the newest events remain.
	for index := range file.Docs {
		doc := &file.Docs[index]
		if len(doc.Events) > HistoryMaxEvents {
			doc.Events = append([]HistoryEvent(nil), doc.Events[len(doc.Events)-HistoryMaxEvents:]...)
		}
	}
	// Profile byte limit: evict the globally oldest event first.
	for historyTotalBytes(*file) > HistoryMaxBytes {
		docIndex, eventIndex := -1, -1
		var oldest time.Time
		for index, doc := range file.Docs {
			if len(doc.Events) == 0 {
				continue
			}
			event := doc.Events[0]
			if docIndex < 0 || event.At.Before(oldest) {
				oldest = event.At
				docIndex, eventIndex = index, 0
			}
		}
		if docIndex < 0 {
			break
		}
		doc := &file.Docs[docIndex]
		doc.Events = append(doc.Events[:eventIndex], doc.Events[eventIndex+1:]...)
	}
	kept := file.Docs[:0]
	for _, doc := range file.Docs {
		if len(doc.Events) > 0 || len(doc.Gaps) > 0 {
			kept = append(kept, doc)
		}
	}
	file.Docs = kept
}

func (w *Workspace) historyPendingPath(id string) string {
	return filepath.Join(historyDir(w), "pending", id+".json")
}

func (w *Workspace) readHistoryPending(id string) (historyPending, error) {
	if !validID(id) {
		return historyPending{}, ErrHistoryDamaged
	}
	var pending historyPending
	if err := ReadJSON(w.historyPendingPath(id), &pending); err != nil {
		return historyPending{}, err
	}
	if !validID(pending.DocumentID) || pending.Event.Revision != pending.AfterRevision || pending.Version != historyVersion || pending.ID != id || !validID(pending.OperationID) ||
		!IndexPathAllowed(pending.Path) || !validRevision(pending.BeforeRevision) ||
		!validRevision(pending.AfterRevision) || pending.At.IsZero() ||
		!validID(pending.Event.ID) || !validRevision(pending.Event.Revision) ||
		pending.Event.Blob != pending.Event.Revision || !validHistoryHash(pending.Event.Blob) ||
		pending.Event.Size < 0 || pending.Event.Size > HistoryMaxBlobSize {
		return historyPending{}, ErrHistoryDamaged
	}
	if pending.Initial != nil {
		if !validID(pending.Initial.ID) || !validRevision(pending.Initial.Revision) ||
			pending.Initial.Blob != pending.Initial.Revision || !validHistoryHash(pending.Initial.Blob) ||
			pending.Initial.Size < 0 || pending.Initial.Size > HistoryMaxBlobSize {
			return historyPending{}, ErrHistoryDamaged
		}
	}
	return pending, nil
}

func (w *Workspace) historyPendingList() []historyPending {
	entries, err := os.ReadDir(filepath.Join(historyDir(w), "pending"))
	if err != nil {
		return nil
	}
	var result []historyPending
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if pending, err := w.readHistoryPending(id); err == nil {
			result = append(result, pending)
		}
	}
	return result
}

// prepareHistory snapshots both sides of a confirmed write outside the vault
// directory. It does not publish the manifest until the document replacement
// is confirmed.
func (w *Workspace) prepareHistory(relative, beforeIdentity, afterIdentity string, beforeRaw, afterRaw []byte,
	beforeRevision, afterRevision, operationID, source string) (historyPending, *HistoryWarning) {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	now := time.Now().UTC()
	pending := historyPending{Version: historyVersion, ID: uuid.NewString(), OperationID: operationID,
		Path: relative, BeforeIdentity: beforeIdentity, AfterIdentity: afterIdentity, BeforeRevision: beforeRevision,
		AfterRevision: afterRevision, Source: historySource(source), At: now, Raw: beforeRaw, AfterRaw: afterRaw}
	pending.Event = HistoryEvent{ID: uuid.NewString(), OperationID: operationID, At: now, Source: pending.Source,
		Revision: afterRevision, Blob: afterRevision, Size: int64(len(afterRaw))}
	file, err := w.readHistoryManifest()
	if err != nil {
		return pending, historyFailure(err)
	}
	// Resolve a stable document binding. A file at an old path with another
	// identity is a new document and does not inherit the old history.
	for index := range file.Docs {
		doc := &file.Docs[index]
		if strings.EqualFold(doc.Path, relative) && doc.Identity == beforeIdentity {
			pending.DocumentID = doc.ID
			break
		}
	}
	if pending.DocumentID == "" && beforeIdentity != "" {
		for _, doc := range file.Docs {
			if doc.Identity == beforeIdentity {
				pending.DocumentID = doc.ID
				break
			}
		}
	}
	if pending.DocumentID == "" {
		pending.DocumentID = uuid.NewString()
		pending.Initial = &HistoryEvent{ID: uuid.NewString(), OperationID: operationID + "-initial",
			At: now, Source: "initial", Revision: beforeRevision, Blob: beforeRevision, Size: int64(len(beforeRaw))}
	}
	if err := w.historyPhase("prepare"); err != nil {
		return pending, historyFailure(err)
	}
	if err := w.storePendingBlobs(pending); err != nil {
		return pending, historyFailure(err)
	}
	if err := WriteJSON(w.historyPendingPath(pending.ID), pending); err != nil {
		return pending, historyFailure(err)
	}
	return pending, nil
}

func (w *Workspace) storePendingBlobs(pending historyPending) error {
	if pending.Initial != nil {
		if err := w.writeHistoryBlob(pending.Initial.Blob, pending.Raw); err != nil {
			return err
		}
	}
	return w.writeHistoryBlob(pending.Event.Blob, pending.AfterRaw)
}

func historyFailure(err error) *HistoryWarning {
	return &HistoryWarning{Code: "HISTORY_INCOMPLETE", Message: "Документ сохранён, но версия не попала в локальную историю: " + err.Error() + ". Повторите запись версии.", Retryable: true}
}

func (w *Workspace) storeHistoryBlobLocked(raw []byte) (string, int64, error) {
	if len(raw) > HistoryMaxBlobSize {
		return "", 0, ErrExceeded
	}
	blob := revision(raw)
	if err := w.writeHistoryBlob(blob, raw); err != nil {
		return "", 0, err
	}
	return blob, int64(len(raw)), nil
}

// A failed preparation must never publish an event, even when its ID exists.
// Record a retry only after the actual replacement has been verified.
func (w *Workspace) commitHistory(pending historyPending, warning *HistoryWarning) *HistoryWarning {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	if warning == nil {
		if err := w.publishHistoryLocked(pending, pending.AfterIdentity); err != nil {
			warning = historyFailure(err)
		}
	}
	if warning != nil {
		if pending.DocumentID != "" {
			w.recordHistoryFailureLocked(pending, warning.Message)
		}
		return warning
	}
	delete(w.historyFailed, strings.ToLower(pending.Path))
	return nil
}

func (w *Workspace) publishHistoryLocked(pending historyPending, afterIdentity string) error {
	if err := w.historyPhase("publish"); err != nil {
		return err
	}
	file, err := w.readHistoryManifest()
	if err != nil {
		return err
	}
	index := -1
	for i := range file.Docs {
		if file.Docs[i].ID == pending.DocumentID {
			index = i
			break
		}
	}
	if index < 0 {
		// A new file at an old path replaces the active binding; the old
		// history is never exposed for a different identity.
		for i := range file.Docs {
			if strings.EqualFold(file.Docs[i].Path, pending.Path) {
				file.Docs = append(file.Docs[:i], file.Docs[i+1:]...)
				break
			}
		}
		doc := HistoryDocument{ID: pending.DocumentID, Path: pending.Path, Identity: afterIdentity,
			Revision: pending.AfterRevision, Events: []HistoryEvent{}}
		file.Docs = append(file.Docs, doc)
		index = len(file.Docs) - 1
	}
	doc := &file.Docs[index]
	// Do not bind a pending record to a path now occupied by another file.
	for i := range file.Docs {
		if i != index && strings.EqualFold(file.Docs[i].Path, pending.Path) && file.Docs[i].Identity != pending.BeforeIdentity {
			return ErrHistoryStale
		}
	}
	doc.Path = pending.Path
	doc.Identity = afterIdentity
	doc.Revision = pending.AfterRevision
	if pending.Initial != nil && len(doc.Events) == 0 {
		doc.Events = append(doc.Events, *pending.Initial)
	}
	duplicate := false
	for _, event := range doc.Events {
		if event.OperationID == pending.Event.OperationID && event.Revision == pending.Event.Revision {
			duplicate = true
			break
		}
	}
	if !duplicate {
		doc.Events = append(doc.Events, pending.Event)
	}
	// Clear gaps matching this operation after a successful publication.
	if len(doc.Gaps) > 0 {
		doc.Gaps = slices.DeleteFunc(doc.Gaps, func(gap HistoryGap) bool { return gap.OperationID == pending.OperationID })
	}
	w.trimHistory(&file)
	if err := w.writeHistoryManifest(file); err != nil {
		return err
	}
	_ = os.Remove(w.historyPendingPath(pending.ID))
	w.gcHistoryBlobs(file)
	return nil
}

func (w *Workspace) abortHistory(pending historyPending) {
	if pending.ID == "" {
		return
	}
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	if err := os.Remove(w.historyPendingPath(pending.ID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return
	}
	if file, err := w.readHistoryManifest(); err == nil {
		w.gcHistoryBlobs(file)
	}
}

func (w *Workspace) recordHistoryFailureLocked(pending historyPending, message string) {
	if w.historyFailed == nil {
		w.historyFailed = make(map[string]historyPending)
	}
	w.historyFailed[strings.ToLower(pending.Path)] = pending
	file, err := w.readHistoryManifest()
	if err != nil {
		return
	}
	index := slices.IndexFunc(file.Docs, func(doc HistoryDocument) bool { return doc.ID == pending.DocumentID })
	if index < 0 {
		file.Docs = slices.DeleteFunc(file.Docs, func(doc HistoryDocument) bool { return strings.EqualFold(doc.Path, pending.Path) })
		file.Docs = append(file.Docs, HistoryDocument{ID: pending.DocumentID, Path: pending.Path, Events: []HistoryEvent{}})
		index = len(file.Docs) - 1
	}
	doc := &file.Docs[index]
	doc.Identity = pending.AfterIdentity
	doc.Revision = pending.AfterRevision
	gap := HistoryGap{OperationID: pending.OperationID, At: pending.At, Source: pending.Source, Revision: pending.AfterRevision, Reason: message}
	if len(doc.Gaps) >= 20 {
		doc.Gaps = append([]HistoryGap(nil), doc.Gaps[len(doc.Gaps)-19:]...)
	}
	doc.Gaps = append(doc.Gaps, gap)
	_ = w.writeHistoryManifest(file)
}

// reconcileHistoryLocked publishes pending writes that reached disk and drops
// records that were never confirmed. It requires historyMu.
func (w *Workspace) reconcileHistoryLocked() {
	if w.reconciledHistory && len(w.historyFailed) == 0 {
		return
	}
	w.reconciledHistory = true
	pendingList := w.historyPendingList()
	for _, pending := range pendingList {
		dir, err := w.directory(path.Dir(pending.Path))
		if err != nil {
			continue
		}
		raw, meta, readErr := boundedRead(dir, path.Base(pending.Path), MaxText)
		dir.Close()
		if readErr != nil {
			continue
		}
		if revision(raw) == pending.AfterRevision && pending.AfterIdentity == meta.ID {
			if err := w.publishHistoryLocked(pending, meta.ID); err != nil {
				continue
			}
			delete(w.historyFailed, strings.ToLower(pending.Path))
		} else if revision(raw) == pending.BeforeRevision {
			_ = os.Remove(w.historyPendingPath(pending.ID))
		}
	}
	if file, err := w.readHistoryManifest(); err == nil {
		w.gcHistoryBlobs(file)
	}
}

func (w *Workspace) resolveHistoryDocumentLocked(file *historyManifest, node Node) (*HistoryDocument, bool) {
	for index := range file.Docs {
		doc := &file.Docs[index]
		if strings.EqualFold(doc.Path, node.Path) {
			if doc.Identity == node.identity {
				doc.Path = node.Path
				return doc, true
			}
			// Same path, different identity: this file cannot use old history.
			return nil, false
		}
	}
	return nil, false
}

func historyWarningText(doc *HistoryDocument, failed bool) string {
	if len(doc.Gaps) > 0 {
		return doc.Gaps[len(doc.Gaps)-1].Reason
	}
	if failed {
		return "Последняя версия не записана в локальную историю. Повторите запись версии."
	}
	return ""
}

func (w *Workspace) buildHistoryViewLocked(file historyManifest, node Node) HistoryView {
	view := HistoryView{Path: node.Path, Events: []HistoryEvent{},
		Limits:     HistoryLimits{MaxEvents: HistoryMaxEvents, MaxBytes: HistoryMaxBytes},
		UsageBytes: historyTotalBytes(file)}
	doc, ok := w.resolveHistoryDocumentLocked(&file, node)
	if !ok {
		if failed, present := w.historyFailed[strings.ToLower(node.Path)]; present && failed.AfterIdentity == node.identity {
			view.Incomplete = true
			view.Warning = "Последняя версия не записана в локальную историю. Повторите запись версии."
		}
		return view
	}
	view.DocumentID = doc.ID
	events := append([]HistoryEvent(nil), doc.Events...)
	// Manifest order is chronological; reverse first so identical timestamps
	// (initial and first save) still list the newest save first.
	slices.Reverse(events)
	slices.SortStableFunc(events, func(a, b HistoryEvent) int {
		if a.At.Equal(b.At) {
			return 0
		}
		if a.At.After(b.At) {
			return -1
		}
		return 1
	})
	view.Events = events
	pending, present := w.historyFailed[strings.ToLower(node.Path)]
	failed := present && pending.AfterIdentity == node.identity
	view.Incomplete = len(doc.Gaps) > 0 || failed
	view.Warning = historyWarningText(doc, failed)
	return view
}

func (w *Workspace) History(fileID string) (HistoryView, error) {
	node, err := w.node(fileID)
	if err != nil {
		return HistoryView{}, err
	}
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	w.reconcileHistoryLocked()
	file, err := w.readHistoryManifest()
	if err != nil {
		// Damaged history is surfaced without touching the document.
		return HistoryView{Path: node.Path, Events: []HistoryEvent{},
			Limits: HistoryLimits{MaxEvents: HistoryMaxEvents, MaxBytes: HistoryMaxBytes}}, err
	}
	return w.buildHistoryViewLocked(file, node), nil
}

func (w *Workspace) historyEventLocked(file historyManifest, node Node, eventID string) (HistoryEvent, error) {
	doc, ok := w.resolveHistoryDocumentLocked(&file, node)
	if !ok {
		return HistoryEvent{}, ErrHistorySnapshot
	}
	index := slices.IndexFunc(doc.Events, func(event HistoryEvent) bool { return event.ID == eventID })
	if index < 0 {
		return HistoryEvent{}, ErrHistorySnapshot
	}
	return doc.Events[index], nil
}

func readHistoryBlob(w *Workspace, event HistoryEvent) ([]byte, error) {
	if !validHistoryHash(event.Blob) || event.Blob != event.Revision || event.Size < 0 || event.Size > HistoryMaxBlobSize {
		return nil, ErrHistoryDamaged
	}
	file, err := os.Open(historyBlobName(w, event.Blob))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrHistoryDamaged
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, int64(event.Size)+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != event.Size || revision(raw) != event.Blob {
		return nil, ErrHistoryDamaged
	}
	return raw, nil
}

func (w *Workspace) HistoryCompare(fileID, eventID string) (HistoryVersionView, error) {
	node, err := w.node(fileID)
	if err != nil {
		return HistoryVersionView{}, err
	}
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	w.reconcileHistoryLocked()
	file, err := w.readHistoryManifest()
	if err != nil {
		return HistoryVersionView{}, err
	}
	event, err := w.historyEventLocked(file, node, eventID)
	if err != nil {
		return HistoryVersionView{}, err
	}
	raw, err := readHistoryBlob(w, event)
	if err != nil {
		return HistoryVersionView{}, err
	}
	doc, err := w.Read(fileID)
	if err != nil {
		return HistoryVersionView{}, err
	}
	snapshot := document(node, raw)
	text := snapshot.Text
	if !utf8.Valid(raw) {
		text = string(raw)
	}
	return HistoryVersionView{Event: event, Text: text, CurrentRevision: doc.Revision,
		Diff: unifiedDiff(node.Path, doc.Text, text)}, nil
}

type HistoryRestoreInput struct {
	FileID           string
	EventID          string
	ExpectedRevision string
	OperationID      string
	Buffers          []OpenNoteBuffer
}

func (w *Workspace) HistoryRestore(ctx context.Context, input HistoryRestoreInput) (Receipt, error) {
	if !validRevision(input.ExpectedRevision) || !validID(input.OperationID) {
		return Receipt{}, ErrOperation
	}
	node, err := w.node(input.FileID)
	if err != nil {
		return Receipt{}, err
	}
	// Validate all open buffers and reject unsaved input for the target.
	valid, err := validateOpenBuffers(w, input.Buffers)
	if err != nil {
		return Receipt{}, err
	}
	current, err := w.Read(input.FileID)
	if err != nil {
		return Receipt{}, err
	}
	if current.Revision != input.ExpectedRevision {
		return Receipt{}, ErrHistoryStale
	}
	if buffer, open := valid[strings.ToLower(node.Path)]; open {
		if buffer.buffer.BaseRevision != "" && buffer.buffer.BaseRevision != current.Revision {
			return Receipt{}, ErrBusy
		}
		if buffer.buffer.Text != current.Text {
			return Receipt{}, ErrBusy
		}
	}
	w.historyMu.Lock()
	w.reconcileHistoryLocked()
	file, err := w.readHistoryManifest()
	if err != nil {
		w.historyMu.Unlock()
		return Receipt{}, err
	}
	event, err := w.historyEventLocked(file, node, input.EventID)
	if err != nil {
		w.historyMu.Unlock()
		return Receipt{}, err
	}
	raw, err := readHistoryBlob(w, event)
	w.historyMu.Unlock()
	if err != nil {
		return Receipt{}, err
	}
	if !utf8.Valid(bytesWithoutBOM(raw)) {
		return Receipt{}, ErrHistorySnapshot
	}
	// Restore through the same verified write journal, revision check and
	// history recording as a normal save.
	return w.RestoreSource(ctx, RestoreInput{FileID: input.FileID, ExpectedRevision: input.ExpectedRevision,
		Raw: raw, OperationID: input.OperationID}, "restore")
}

func bytesWithoutBOM(raw []byte) []byte {
	if len(raw) >= 3 && raw[0] == 0xef && raw[1] == 0xbb && raw[2] == 0xbf {
		return raw[3:]
	}
	return raw
}

func (w *Workspace) HistoryRetry(fileID string) (HistoryView, error) {
	node, err := w.node(fileID)
	if err != nil {
		return HistoryView{}, err
	}
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	w.reconcileHistoryLocked()
	file, err := w.readHistoryManifest()
	if err != nil {
		return HistoryView{}, err
	}
	failed, hasFailed := w.historyFailed[strings.ToLower(node.Path)]
	if hasFailed {
		dir, err := w.directory(path.Dir(node.Path))
		if err != nil {
			return HistoryView{}, err
		}
		raw, meta, err := boundedRead(dir, path.Base(node.Path), MaxText)
		dir.Close()
		if err != nil {
			return HistoryView{}, err
		}
		if meta.ID != failed.AfterIdentity || node.identity != meta.ID || revision(raw) != failed.AfterRevision {
			return HistoryView{}, ErrHistoryStale
		}
		if err := w.storePendingBlobs(failed); err != nil {
			return w.buildHistoryViewLocked(file, node), err
		}
		if publishErr := w.publishHistoryLocked(failed, meta.ID); publishErr != nil {
			return w.buildHistoryViewLocked(file, node), publishErr
		}
		delete(w.historyFailed, strings.ToLower(node.Path))
		if file, err = w.readHistoryManifest(); err != nil {
			return HistoryView{}, err
		}
		return w.buildHistoryViewLocked(file, node), nil
	}
	doc, ok := w.resolveHistoryDocumentLocked(&file, node)
	if !ok || (len(doc.Gaps) == 0) {
		return w.buildHistoryViewLocked(file, node), nil
	}
	// After restart, retry records the current verified on-disk revision if
	// it is not already present, without writing the document again.
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return HistoryView{}, err
	}
	raw, meta, err := boundedRead(dir, path.Base(node.Path), MaxText)
	dir.Close()
	if err != nil {
		return HistoryView{}, err
	}
	rev := revision(raw)
	if meta.ID != node.identity || rev != doc.Revision {
		return HistoryView{}, ErrHistoryStale
	}
	exists := slices.ContainsFunc(doc.Events, func(event HistoryEvent) bool { return event.Revision == rev })
	if !exists {
		blob, size, err := w.storeHistoryBlobLocked(raw)
		if err != nil {
			return w.buildHistoryViewLocked(file, node), err
		}
		doc.Events = append(doc.Events, HistoryEvent{ID: uuid.NewString(), OperationID: uuid.NewString(),
			At: time.Now().UTC(), Source: "retry", Revision: rev, Blob: blob, Size: size})
	}
	doc.Identity = meta.ID
	doc.Revision = rev
	doc.Gaps = nil
	w.trimHistory(&file)
	if err := w.writeHistoryManifest(file); err != nil {
		return w.buildHistoryViewLocked(file, node), err
	}
	w.gcHistoryBlobs(file)
	return w.buildHistoryViewLocked(file, node), nil
}

// NTFS can report a non-empty directory briefly while removed children
// are still pending deletion. Never retry permission or sharing errors.
func removeHistoryTree(root string, remove func(string) error) error {
	for attempt := 0; ; attempt++ {
		err := remove(root)
		if !errors.Is(err, syscall.ERROR_DIR_NOT_EMPTY) || attempt >= 5 {
			return err
		}
		time.Sleep((10 * time.Millisecond) << attempt)
	}
}

func (w *Workspace) HistoryClear() error {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	root := historyDir(w)
	if err := removeHistoryTree(root, os.RemoveAll); err != nil {
		return err
	}
	w.historyFailed = nil
	w.reconciledHistory = false
	return nil
}

func (w *Workspace) forgetFailedHistoryUnder(relative string) {
	for key, pending := range w.historyFailed {
		if isSameOrUnder(pending.Path, relative) {
			delete(w.historyFailed, key)
			_ = os.Remove(w.historyPendingPath(pending.ID))
		}
	}
}

// historyMovePaths updates manifest paths after a confirmed rename or move.
func (w *Workspace) historyMovePaths(oldPath, newPath string, files []string) {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	file, err := w.readHistoryManifest()
	if err != nil {
		return
	}
	// The verified destination was absent before the move. Drop stale bindings left by external deletes or recycling.
	w.forgetFailedHistoryUnder(newPath)
	oldCount := len(file.Docs)
	file.Docs = slices.DeleteFunc(file.Docs, func(doc HistoryDocument) bool { return isSameOrUnder(doc.Path, newPath) })
	changed := len(file.Docs) != oldCount
	for index := range file.Docs {
		doc := &file.Docs[index]
		for _, item := range files {
			if strings.EqualFold(doc.Path, item) {
				previous := strings.ToLower(doc.Path)
				if item == oldPath {
					doc.Path = newPath
				} else if strings.HasPrefix(strings.ToLower(item), strings.ToLower(oldPath)+"/") {
					doc.Path = newPath + item[len(oldPath):]
				}
				if pending, ok := w.historyFailed[previous]; ok && pending.DocumentID == doc.ID && pending.AfterIdentity == doc.Identity {
					delete(w.historyFailed, previous)
					pending.Path = doc.Path
					w.historyFailed[strings.ToLower(doc.Path)] = pending
					// Only a fully prepared write has a durable pending record.
					name := w.historyPendingPath(pending.ID)
					if _, err := os.Stat(name); err == nil {
						_ = WriteJSON(name, pending)
					}
				}
				changed = true
				break
			}
		}
	}
	if changed && w.writeHistoryManifest(file) == nil {
		w.gcHistoryBlobs(file)
	}
}

// historyDeletePaths removes path bindings for deleted files so a later file
// at the same path cannot inherit old snapshots.
func (w *Workspace) historyDeletePaths(relative string) {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	w.forgetFailedHistoryUnder(relative)
	file, err := w.readHistoryManifest()
	if err != nil {
		return
	}
	kept := file.Docs[:0]
	removed := false
	for _, doc := range file.Docs {
		if isSameOrUnder(doc.Path, relative) {
			removed = true
			continue
		}
		kept = append(kept, doc)
	}
	if removed {
		file.Docs = kept
		if w.writeHistoryManifest(file) == nil {
			w.gcHistoryBlobs(file)
		}
	}
}

// ReconcileHistory is called after opening a profile to publish or discard
// interrupted snapshot records.
func (w *Workspace) ReconcileHistory() {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	w.reconciledHistory = false
	w.reconcileHistoryLocked()
}

// Repair only the two known defects of older manifests. Preserve the original
// and refuse ambiguous paths, unknown schema versions and unrelated damage.
func (w *Workspace) repairHistoryManifest(file historyManifest) (historyManifest, error) {
	if file.Version != historyVersion {
		return historyManifest{}, ErrHistoryDamaged
	}
	seen := map[string]int{}
	var keep []HistoryDocument
	changed := false
	for _, doc := range file.Docs {
		if !IndexPathAllowed(doc.Path) {
			return historyManifest{}, ErrHistoryDamaged
		}
		events := slices.DeleteFunc(doc.Events, func(e HistoryEvent) bool { return e == (HistoryEvent{}) })
		if len(events) != len(doc.Events) {
			changed = true
			doc.Events = events
			doc.Gaps = append(doc.Gaps, HistoryGap{At: time.Now().UTC(), Reason: "Не удалось записать снимок.", Revision: doc.Revision})
		}
		key := strings.ToLower(doc.Path)
		if i, ok := seen[key]; ok {
			dir, err := w.directory(path.Dir(doc.Path))
			if err != nil {
				return historyManifest{}, ErrHistoryDamaged
			}
			meta, err := dir.Stat(path.Base(doc.Path))
			dir.Close()
			if err != nil || (meta.ID == doc.Identity) == (meta.ID == keep[i].Identity) {
				return historyManifest{}, ErrHistoryDamaged
			}
			if meta.ID == doc.Identity {
				keep[i] = doc
			}
			changed = true
			continue
		}
		seen[key] = len(keep)
		keep = append(keep, doc)
	}
	file.Docs = keep
	if !changed || validateHistoryManifest(file) != nil {
		return historyManifest{}, ErrHistoryDamaged
	}
	name := historyManifestName(w)
	original, err := os.ReadFile(name)
	if err != nil {
		return historyManifest{}, err
	}
	if err = os.WriteFile(name+".damaged-"+uuid.NewString(), original, 0600); err != nil {
		return historyManifest{}, err
	}
	if err = w.writeHistoryManifest(file); err != nil {
		return historyManifest{}, err
	}
	return file, nil
}
