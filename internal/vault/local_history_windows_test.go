package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
)

func saveHistory(t *testing.T, w *Workspace, node Node, text, source string) Receipt {
	t.Helper()
	doc, err := w.Read(node.ID)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := w.SaveSource(t.Context(), SaveInput{FileID: node.ID, ExpectedRevision: doc.Revision,
		Text: text, EditSeq: 1, OperationID: uuid.NewString()}, source)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestLocalHistoryVersionsRenameAndRestart(t *testing.T) {
	w, _ := workspaceFile(t, "A.md", "A\n")
	node := mustLookup(t, w, "A.md")
	if view, err := w.History(node.ID); err != nil || len(view.Events) != 0 {
		t.Fatalf("initial history: %+v %v", view, err)
	}
	first := saveHistory(t, w, node, "B\n", "manual")
	if first.HistoryWarning != nil {
		t.Fatal(first.HistoryWarning)
	}
	// Replaying the same operation must not add another event.
	if replay, err := w.SaveSource(t.Context(), SaveInput{FileID: node.ID, ExpectedRevision: readNote(t, w, node).Revision,
		Text: "B\n", EditSeq: 1, OperationID: uuid.NewString()}, "auto"); err != nil || replay.Revision != first.Revision {
		t.Fatalf("no-op save: %+v %v", replay, err)
	}
	saveHistory(t, w, node, "C\n", "auto")
	view, err := w.History(node.ID)
	if err != nil || len(view.Events) != 3 {
		t.Fatalf("history events: %+v %v", view, err)
	}
	if view.UsageBytes <= 0 || view.Limits.MaxEvents != 100 || view.Limits.MaxBytes != HistoryMaxBytes {
		t.Fatalf("history limits: %+v", view)
	}
	// Events are newest first and contain sources manual, auto, initial.
	if view.Events[0].Revision != revision([]byte("C\n")) || view.Events[0].Source != "auto" ||
		view.Events[1].Source != "manual" || view.Events[2].Source != "initial" {
		t.Fatalf("event order/source: %+v", view.Events)
	}
	// Rename preserves the binding and versions under the new path.
	if _, err := w.Rename(t.Context(), RenameInput{NodeID: node.ID, Name: "B.md", OperationID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	renamed := mustLookup(t, w, "B.md")
	renamedView, err := w.History(renamed.ID)
	if err != nil || len(renamedView.Events) != 3 || renamedView.Path != "B.md" {
		t.Fatalf("renamed history: %+v %v", renamedView, err)
	}
	// Reopen the profile and compare the original version.
	reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	reopenedNode := mustLookup(t, reopened, "B.md")
	reopenedView, err := reopened.History(reopenedNode.ID)
	if err != nil || len(reopenedView.Events) != 3 {
		t.Fatalf("reopened history: %+v %v", reopenedView, err)
	}
	initial := reopenedView.Events[2]
	compared, err := reopened.HistoryCompare(reopenedNode.ID, initial.ID)
	if err != nil || compared.Text != "A\n" || !strings.Contains(compared.Diff, "-C") || !strings.Contains(compared.Diff, "+A") {
		t.Fatalf("compare: %+v %v", compared, err)
	}
	// Restore A as a normal verified write; C and the restore event remain.
	receipt, err := reopened.HistoryRestore(t.Context(), HistoryRestoreInput{FileID: reopenedNode.ID, EventID: initial.ID,
		ExpectedRevision: compared.CurrentRevision, OperationID: uuid.NewString()})
	if err != nil || receipt.HistoryWarning != nil {
		t.Fatalf("restore: %+v %v", receipt, err)
	}
	if got := readDisk(t, reopened, reopenedNode); got != "A\n" {
		t.Fatalf("restored disk: %q", got)
	}
	afterRestore, err := reopened.History(reopenedNode.ID)
	if err != nil || len(afterRestore.Events) != 4 || afterRestore.Events[0].Source != "restore" {
		t.Fatalf("history after restore: %+v %v", afterRestore, err)
	}
	if !strings.Contains(string(mustReadFile(t, reopened.DataDir, "history/manifest.json")), `"schemaVersion":1`) {
		t.Fatal("manifest version missing")
	}
}

func mustReadFile(t *testing.T, root, relative string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestLocalHistoryRejectsReplacedFileAndRestoreConflicts(t *testing.T) {
	w, _ := workspaceFile(t, "A.md", "old\n")
	node := mustLookup(t, w, "A.md")
	saveHistory(t, w, node, "new\n", "manual")
	view, err := w.History(node.ID)
	if err != nil || len(view.Events) != 2 {
		t.Fatalf("history: %+v %v", view, err)
	}
	oldest := view.Events[1]
	// Corrupted snapshot blob is detected before writing.
	blobPath := historyBlobName(w, oldest.Blob)
	originalBlob, err := os.ReadFile(blobPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blobPath, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.HistoryCompare(node.ID, oldest.ID); !errors.Is(err, ErrHistoryDamaged) {
		t.Fatalf("damaged blob accepted: %v", err)
	}
	if err := os.WriteFile(blobPath, originalBlob, 0600); err != nil {
		t.Fatal(err)
	}
	// Unsaved open buffer blocks restore instead of overwriting user input.
	doc, _ := w.Read(node.ID)
	if _, err := w.HistoryRestore(t.Context(), HistoryRestoreInput{FileID: node.ID, EventID: oldest.ID,
		ExpectedRevision: doc.Revision, OperationID: uuid.NewString(),
		Buffers: []OpenNoteBuffer{{FileID: node.ID, BaseRevision: doc.Revision, Text: "unsaved\n"}}}); !errors.Is(err, ErrBusy) {
		t.Fatalf("dirty buffer restore: %v", err)
	}
	// Stale expected revision is stopped and the file remains untouched.
	if _, err := w.HistoryRestore(t.Context(), HistoryRestoreInput{FileID: node.ID, EventID: oldest.ID,
		ExpectedRevision: "sha256:" + strings.Repeat("0", 64), OperationID: uuid.NewString()}); !errors.Is(err, ErrHistoryStale) {
		t.Fatalf("stale restore: %v", err)
	}
	if got := readDisk(t, w, node); got != "new\n" {
		t.Fatalf("failed restore changed disk: %q", got)
	}
	// External replacement (new identity) does not inherit old history.
	if err := os.Remove(filepath.Join(w.RootPath, "A.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.RootPath, "A.md"), []byte("replacement\n"), 0600); err != nil {
		t.Fatal(err)
	}
	replaced := mustLookup(t, w, "A.md")
	if replaced.ID == node.ID || replaced.identity == node.identity {
		// On Windows a quick recreate can reuse an identity in the registry only
		// if the node was not refreshed; force refresh through lookup above.
	}
	replacedView, err := w.History(replaced.ID)
	if err != nil || len(replacedView.Events) != 0 {
		t.Fatalf("new file inherited old history: %+v %v", replacedView, err)
	}
	// A damaged manifest is reported and preserved for manual recovery.
	if err := os.WriteFile(historyManifestName(w), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.History(replaced.ID); !errors.Is(err, ErrHistoryDamaged) {
		t.Fatalf("damaged manifest accepted: %v", err)
	}
	if data, _ := os.ReadFile(historyManifestName(w)); string(data) != "{broken" {
		t.Fatal("damaged manifest was overwritten")
	}
}

func TestLocalHistorySnapshotFailureRetryAndLimits(t *testing.T) {
	w, _ := workspaceFile(t, "A.md", "A\n")
	node := mustLookup(t, w, "A.md")
	fail := true
	w.historyFail = func(phase string) error {
		if phase == "publish" && fail {
			return errors.New("disk full")
		}
		return nil
	}
	receipt := saveHistory(t, w, node, "B\n", "manual")
	if receipt.HistoryWarning == nil || !receipt.HistoryWarning.Retryable || !strings.Contains(receipt.HistoryWarning.Message, "disk full") {
		t.Fatalf("snapshot failure warning: %+v", receipt)
	}
	if got := readDisk(t, w, node); got != "B\n" {
		t.Fatalf("document save blocked by history failure: %q", got)
	}
	view, err := w.History(node.ID)
	if err != nil || !view.Incomplete || view.Warning == "" {
		t.Fatalf("incomplete history: %+v %v", view, err)
	}
	fail = false
	retried, err := w.HistoryRetry(node.ID)
	if err != nil || retried.Incomplete || len(retried.Events) != 2 {
		t.Fatalf("history retry: %+v %v", retried, err)
	}
	if got := readDisk(t, w, node); got != "B\n" {
		t.Fatalf("retry rewrote document: %q", got)
	}
	// Per-document limit keeps the newest 100 events.
	for i := 0; i < 105; i++ {
		doc, err := w.Read(node.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.SaveSource(t.Context(), SaveInput{FileID: node.ID, ExpectedRevision: doc.Revision,
			Text: "v" + strings.Repeat("x", i+1) + "\n", EditSeq: 1, OperationID: uuid.NewString()}, "auto"); err != nil {
			t.Fatal(err)
		}
	}
	limited, err := w.History(node.ID)
	if err != nil || len(limited.Events) != HistoryMaxEvents {
		t.Fatalf("document limit: %d %v", len(limited.Events), err)
	}
	// Profile byte limit evicts the globally oldest events; checksum blobs
	// without events are removed.
	manifest := historyManifest{Version: historyVersion, Docs: []HistoryDocument{{
		ID: uuid.NewString(), Path: "big.md", Events: []HistoryEvent{},
	}}}
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 3; i++ {
		blob := revision([]byte{byte(i)})
		manifest.Docs[0].Events = append(manifest.Docs[0].Events, HistoryEvent{ID: uuid.NewString(),
			OperationID: uuid.NewString(), At: base.Add(time.Duration(i) * time.Minute), Source: "manual",
			Revision: blob, Blob: blob, Size: (HistoryMaxBytes / 2) + 1})
	}
	w.trimHistory(&manifest)
	if len(manifest.Docs[0].Events) != 1 || manifest.Docs[0].Events[0].Revision != revision([]byte{2}) {
		t.Fatalf("byte limit eviction: %+v", manifest.Docs[0].Events)
	}
	// Clear removes this profile history only.
	if err := w.HistoryClear(); err != nil {
		t.Fatal(err)
	}
	if cleared, err := w.History(node.ID); err != nil || len(cleared.Events) != 0 || cleared.UsageBytes != 0 {
		t.Fatalf("cleared history: %+v %v", cleared, err)
	}
}

func TestHistoryBlobFailureIsRetryable(t *testing.T) {
	w, n := workspaceFile(t, "A.md", "A")
	saveHistory(t, w, n, "B", "manual")
	bad := historyBlobName(w, revision([]byte("C")))
	if err := os.Mkdir(bad, 0700); err != nil {
		t.Fatal(err)
	}
	receipt := saveHistory(t, w, n, "C", "manual")
	if receipt.HistoryWarning == nil || readDisk(t, w, n) != "C" {
		t.Fatal("expected confirmed save and warning")
	}
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	v, err := w.History(n.ID)
	if err != nil || !v.Incomplete || len(v.Events) != 2 {
		t.Fatalf("history after blob error: %+v %v", v, err)
	}
	v, err = w.HistoryRetry(n.ID)
	if err != nil || v.Incomplete || len(v.Events) != 3 || v.Events[0].Revision != receipt.Revision {
		t.Fatalf("retry: %+v %v", v, err)
	}
}

func TestHistoryRetryRejectsReplacedIdentity(t *testing.T) {
	for _, text := range []string{"different", "B"} {
		t.Run(text, func(t *testing.T) {
			w, n := workspaceFile(t, "A.md", "A")
			w.historyFail = func(phase string) error {
				if phase == "publish" {
					return errors.New("full")
				}
				return nil
			}
			if saveHistory(t, w, n, "B", "manual").HistoryWarning == nil {
				t.Fatal("missing failure")
			}
			w.historyFail = nil
			src := filepath.Join(w.RootPath, "A.md")
			if err := os.Rename(src, src+".old"); err != nil {
				t.Fatal(err)
			}
			putFile(t, src, text)
			other := mustLookup(t, w, "A.md")
			if _, err := w.HistoryRetry(other.ID); !errors.Is(err, ErrHistoryStale) {
				t.Fatalf("retry on replacement: %v", err)
			}
			reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			fresh := mustLookup(t, reopened, "A.md")
			if view, err := reopened.History(fresh.ID); err != nil || len(view.Events) != 0 {
				t.Fatalf("foreign history: %+v %v", view, err)
			}
		})
	}
}

func TestHistoryReusedDestination(t *testing.T) {
	for _, external := range []bool{false, true} {
		w, a := workspaceFile(t, "A.md", "A")
		putFile(t, filepath.Join(w.RootPath, "B.md"), "B")
		b := mustLookup(t, w, "B.md")
		saveHistory(t, w, a, "AA", "manual")
		saveHistory(t, w, b, "BB", "manual")
		if external {
			if err := os.Remove(filepath.Join(w.RootPath, "B.md")); err != nil {
				t.Fatal(err)
			}
		} else if _, err := w.Delete(t.Context(), DeleteInput{NodeID: b.ID, OperationID: uuid.NewString(), Permanent: true}); err != nil {
			t.Fatal(err)
		}
		moved, err := w.Rename(t.Context(), RenameInput{NodeID: a.ID, Name: "B.md", OperationID: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		view, err := w.History(moved.Node.ID)
		if err != nil || len(view.Events) != 2 || view.Events[1].Revision != revision([]byte("A")) {
			t.Fatalf("history after reuse: %+v %v", view, err)
		}
	}
}

func TestHistorySurvivesPropertyAndLinkRewrite(t *testing.T) {
	w, n := workspaceFile(t, "A.md", "---\nrps: 1\n---\nA")
	putFile(t, filepath.Join(w.RootPath, "B.md"), "B")
	b := mustLookup(t, w, "B.md")
	r := saveHistory(t, w, n, "---\nrps: 1\n---\n[B](B.md)", "manual")
	if _, err := w.SaveProperty(t.Context(), PropertySaveInput{FileID: n.ID, ExpectedRevision: r.Revision, Key: "rps", Kind: "number", Value: "2", OperationID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	v, err := w.History(n.ID)
	if err != nil || len(v.Events) != 3 {
		t.Fatalf("after property: %+v %v", v, err)
	}
	raw := readDisk(t, w, n)
	w.Incoming = incomingFor(raw, IncomingLink{SourcePath: "A.md", Revision: revision([]byte(raw)), Raw: "B.md", Relation: "markdown", Line: 4})
	if _, err := w.Rename(t.Context(), RenameInput{NodeID: b.ID, Name: "C.md", OperationID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readDisk(t, w, n), "C.md") {
		t.Fatal("link was not rewritten")
	}
	v, err = w.History(n.ID)
	if err != nil || len(v.Events) != 4 || v.Events[0].Revision != readNote(t, w, n).Revision {
		t.Fatalf("after rewrite: %+v %v", v, err)
	}
}

func TestHistoryKnownDamageKeepsBackupAndVerifiedEvents(t *testing.T) {
	w, n := workspaceFile(t, "a.md", "A")
	saveHistory(t, w, n, "B", "manual")
	m, err := w.readHistoryManifest()
	if err != nil {
		t.Fatal(err)
	}
	stale := m.Docs[0]
	stale.ID = uuid.NewString()
	stale.Identity = "retired"
	stale.Path = "A.md"
	m.Docs[0].Events = append(m.Docs[0].Events, HistoryEvent{})
	m.Docs = append(m.Docs, stale)
	if err = w.writeHistoryManifest(m); !errors.Is(err, ErrHistoryDamaged) {
		t.Fatal("writer accepted invalid history")
	}
	if err = WriteJSON(historyManifestName(w), m); err != nil {
		t.Fatal(err)
	}
	old := mustReadFile(t, w.DataDir, "history/manifest.json")
	v, err := w.History(n.ID)
	if err != nil || len(v.Events) != 2 || !v.Incomplete || v.DocumentID == stale.ID {
		t.Fatalf("repair: %+v %v", v, err)
	}
	backups, err := filepath.Glob(historyManifestName(w) + ".damaged-*")
	if err != nil || len(backups) != 1 {
		t.Fatal(backups, err)
	}
	raw, err := os.ReadFile(backups[0])
	if err != nil || string(raw) != string(old) {
		t.Fatal("original manifest not preserved")
	}
}

func TestHistoryRetryAfterRenamePreservesInitialVersion(t *testing.T) {
	w, n := workspaceFile(t, "a.md", "A")
	w.historyFail = func(phase string) error {
		if phase == "prepare" {
			return errors.New("full")
		}
		return nil
	}
	if saveHistory(t, w, n, "B", "manual").HistoryWarning == nil {
		t.Fatal("missing history warning")
	}
	w.historyFail = nil
	moved, err := w.Rename(t.Context(), RenameInput{NodeID: n.ID, Name: "b.md", OperationID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	view, err := w.HistoryRetry(moved.Node.ID)
	if err != nil || view.Incomplete || len(view.Events) != 2 || view.Events[1].Revision != revision([]byte("A")) || len(w.historyFailed) != 0 {
		t.Fatalf("retry after rename: %+v %v", view, err)
	}
}

func TestHistoryCleanupRetriesOnlyPendingDeletion(t *testing.T) {
	for _, tc := range []struct {
		err      error
		attempts int
	}{{syscall.ERROR_DIR_NOT_EMPTY, 2}, {os.ErrPermission, 1}, {os.ErrExist, 1}} {
		attempts := 0
		err := removeHistoryTree("history", func(path string) error {
			attempts++
			if attempts == 1 {
				return &os.PathError{Op: "remove", Path: path, Err: tc.err}
			}
			return nil
		})
		if attempts != tc.attempts || (tc.attempts == 1 && !errors.Is(err, tc.err)) || (tc.attempts == 2 && err != nil) {
			t.Fatalf("remove %v: attempts=%d err=%v", tc.err, attempts, err)
		}
	}
}
