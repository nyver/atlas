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
	"time"
	"unicode/utf8"

	"atlas/internal/platform"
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
	case "auto", "restore", "retry":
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
	if file.Version != historyVersion {
		return historyManifest{}, ErrHistoryDamaged
	}
	if file.Docs == nil {
		file.Docs = []HistoryDocument{}
	}
	seenDocs := map[string]bool{}
	seenPaths := map[string]bool{}
	for index := range file.Docs {
		doc := &file.Docs[index]
		if !validID(doc.ID) || seenDocs[doc.ID] || !IndexPathAllowed(doc.Path) || seenPaths[strings.ToLower(doc.Path)] {
			return historyManifest{}, ErrHistoryDamaged
		}
		seenDocs[doc.ID] = true
		seenPaths[strings.ToLower(doc.Path)] = true
		if doc.Events == nil {
			doc.Events = []HistoryEvent{}
		}
		if len(doc.Events) > HistoryMaxEvents {
			return historyManifest{}, ErrHistoryDamaged
		}
		seenEvents := map[string]bool{}
		for _, event := range doc.Events {
			if !validID(event.ID) || seenEvents[event.ID] || event.At.IsZero() || event.Source == "" ||
				!validRevision(event.Revision) || !validHistoryHash(event.Blob) || event.Blob != event.Revision ||
				event.Size < 0 || event.Size > HistoryMaxBlobSize {
				return historyManifest{}, ErrHistoryDamaged
			}
			seenEvents[event.ID] = true
		}
		for _, gap := range doc.Gaps {
			if gap.At.IsZero() || gap.Reason == "" {
				return historyManifest{}, ErrHistoryDamaged
			}
		}
	}
	return file, nil
}

func (w *Workspace) writeHistoryManifest(file historyManifest) error {
	file.Version = historyVersion
	if file.Docs == nil {
		file.Docs = []HistoryDocument{}
	}
	slices.SortFunc(file.Docs, func(a, b HistoryDocument) int {
		return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path))
	})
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
		if len(doc.Events) > 0 {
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
	if pending.Version != historyVersion || pending.ID != id || !validID(pending.OperationID) ||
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
func (w *Workspace) prepareHistory(relative, beforeIdentity string, beforeRaw, afterRaw []byte,
	beforeRevision, afterRevision, operationID, source string) (historyPending, *HistoryWarning) {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	pending, warning := w.prepareHistoryLocked(relative, beforeIdentity, beforeRaw, afterRaw,
		beforeRevision, afterRevision, operationID, source)
	if warning != nil {
		w.recordHistoryFailureLocked(relative, operationID, source, afterRevision, warning.Message, &pending)
	}
	return pending, warning
}

func (w *Workspace) prepareHistoryLocked(relative, beforeIdentity string, beforeRaw, afterRaw []byte,
	beforeRevision, afterRevision, operationID, source string) (historyPending, *HistoryWarning) {
	warn := func(err error) *HistoryWarning {
		return &HistoryWarning{Code: "HISTORY_INCOMPLETE", Message: "Документ сохранён, но версия не попала в локальную историю: " + err.Error() + ". Повторите запись версии.", Retryable: true}
	}
	if !validID(operationID) {
		return historyPending{}, warn(ErrOperation)
	}
	if err := w.historyPhase("prepare"); err != nil {
		return historyPending{}, warn(err)
	}
	file, err := w.readHistoryManifest()
	if err != nil {
		return historyPending{}, warn(err)
	}
	now := time.Now().UTC()
	pending := historyPending{Version: historyVersion, ID: uuid.NewString(), OperationID: operationID,
		Path: relative, BeforeIdentity: beforeIdentity, BeforeRevision: beforeRevision,
		AfterRevision: afterRevision, Source: historySource(source), At: now,
		Raw: append([]byte(nil), beforeRaw...), AfterRaw: append([]byte(nil), afterRaw...)}
	// Resolve a stable document binding. A file at an old path with another
	// identity is a new document and does not inherit the old history.
	for index := range file.Docs {
		doc := &file.Docs[index]
		if strings.EqualFold(doc.Path, relative) && (doc.Identity == "" || doc.Identity == beforeIdentity) {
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
		initialBlob, size, err := w.storeHistoryBlobLocked(beforeRaw)
		if err != nil {
			return pending, warn(err)
		}
		pending.Initial = &HistoryEvent{ID: uuid.NewString(), OperationID: operationID + "-initial",
			At: now, Source: "initial", Revision: beforeRevision, Blob: initialBlob, Size: size}
	}
	blob, size, err := w.storeHistoryBlobLocked(afterRaw)
	if err != nil {
		return pending, warn(err)
	}
	pending.Event = HistoryEvent{ID: uuid.NewString(), OperationID: operationID, At: now,
		Source: pending.Source, Revision: afterRevision, Blob: blob, Size: size}
	if err := WriteJSON(w.historyPendingPath(pending.ID), pending); err != nil {
		return pending, warn(err)
	}
	return pending, nil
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

func (w *Workspace) publishHistory(pending historyPending, afterIdentity string) *HistoryWarning {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	if err := w.publishHistoryLocked(pending, afterIdentity); err != nil {
		warning := HistoryWarning{Code: "HISTORY_INCOMPLETE",
			Message: "Документ сохранён, но версия не попала в локальную историю: " + err.Error() + ". Повторите запись версии.", Retryable: true}
		w.recordHistoryFailureLocked(pending.Path, pending.OperationID, pending.Source, pending.AfterRevision, warning.Message, &pending)
		return &warning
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

func (w *Workspace) recordHistoryFailureLocked(relative, operationID, source, revision, message string, pending *historyPending) {
	if pending != nil && pending.ID != "" {
		if w.historyFailed == nil {
			w.historyFailed = make(map[string]historyPending)
		}
		w.historyFailed[strings.ToLower(relative)] = *pending
	}
	file, err := w.readHistoryManifest()
	if err != nil {
		return
	}
	docID := ""
	if pending != nil {
		docID = pending.DocumentID
	}
	index := -1
	for i := range file.Docs {
		if (docID != "" && file.Docs[i].ID == docID) || strings.EqualFold(file.Docs[i].Path, relative) {
			index = i
			break
		}
	}
	if index < 0 {
		if docID == "" {
			docID = uuid.NewString()
		}
		file.Docs = append(file.Docs, HistoryDocument{ID: docID, Path: relative, Events: []HistoryEvent{}})
		index = len(file.Docs) - 1
	}
	doc := &file.Docs[index]
	gap := HistoryGap{OperationID: operationID, At: time.Now().UTC(), Source: historySource(source),
		Revision: revision, Reason: message}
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
		if pending.Raw != nil {
			// Keep in-memory pending data for retry.
			if w.historyFailed == nil {
				w.historyFailed = make(map[string]historyPending)
			}
			if _, exists := w.historyFailed[strings.ToLower(pending.Path)]; !exists {
				// The file has no raw bytes; retry reads the on-disk revision.
			}
		}
		dir, err := w.directory(path.Dir(pending.Path))
		if err != nil {
			continue
		}
		raw, meta, readErr := boundedRead(dir, path.Base(pending.Path), MaxText)
		dir.Close()
		if readErr != nil {
			continue
		}
		if revision(raw) == pending.AfterRevision {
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
			if doc.Identity == "" || doc.Identity == node.identity {
				doc.Path = node.Path
				if doc.Identity == "" {
					doc.Identity = node.identity
				}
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
		if failed, present := w.historyFailed[strings.ToLower(node.Path)]; present {
			view.Incomplete = true
			view.Warning = "Последняя версия не записана в локальную историю. Повторите запись версии."
			_ = failed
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
	_, failed := w.historyFailed[strings.ToLower(node.Path)]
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
		if len(failed.Raw) > 0 {
			if _, _, err := w.storeHistoryBlobLocked(failed.Raw); err != nil {
				return w.buildHistoryViewLocked(file, node), err
			}
		}
		if len(failed.AfterRaw) > 0 {
			if _, _, err := w.storeHistoryBlobLocked(failed.AfterRaw); err != nil {
				return w.buildHistoryViewLocked(file, node), err
			}
		}
		identity := node.identity
		if dir, dirErr := w.directory(path.Dir(node.Path)); dirErr == nil {
			if _, meta, statErr := boundedRead(dir, path.Base(node.Path), MaxText); statErr == nil {
				identity = meta.ID
			}
			dir.Close()
		}
		if publishErr := w.publishHistoryLocked(failed, identity); publishErr != nil {
			return w.buildHistoryViewLocked(file, node), publishErr
		}
		delete(w.historyFailed, strings.ToLower(node.Path))
		// Clear matching gap if any remains.
		if file, err = w.readHistoryManifest(); err != nil {
			return HistoryView{}, err
		}
		if doc, ok := w.resolveHistoryDocumentLocked(&file, node); ok && len(doc.Gaps) > 0 {
			doc.Gaps = slices.DeleteFunc(doc.Gaps, func(gap HistoryGap) bool { return gap.OperationID == failed.OperationID })
			if err := w.writeHistoryManifest(file); err != nil {
				return HistoryView{}, err
			}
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

func (w *Workspace) HistoryClear() error {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	root := historyDir(w)
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	w.historyFailed = nil
	w.reconciledHistory = false
	return nil
}

// historyMovePaths updates manifest paths after a confirmed rename or move.
func (w *Workspace) historyMovePaths(oldPath, newPath string, files []string) {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
	file, err := w.readHistoryManifest()
	if err != nil {
		return
	}
	changed := false
	for index := range file.Docs {
		doc := &file.Docs[index]
		for _, item := range files {
			if strings.EqualFold(doc.Path, item) {
				if item == oldPath {
					doc.Path = newPath
				} else if strings.HasPrefix(strings.ToLower(item), strings.ToLower(oldPath)+"/") {
					doc.Path = newPath + item[len(oldPath):]
				}
				changed = true
				break
			}
		}
	}
	if changed {
		_ = w.writeHistoryManifest(file)
	}
}

// historyDeletePaths removes path bindings for deleted files so a later file
// at the same path cannot inherit old snapshots.
func (w *Workspace) historyDeletePaths(relative string) {
	w.historyMu.Lock()
	defer w.historyMu.Unlock()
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
		_ = w.writeHistoryManifest(file)
		w.gcHistoryBlobs(file)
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

var _ = platform.ErrBoundary
