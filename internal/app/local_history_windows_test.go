package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func TestLocalHistoryBridgeRestoreIndexForget(t *testing.T) {
	root := t.TempDir()
	home := testutil.TempProfile(t)
	writeAppFiles(t, root, map[string]string{"Note.md": "alphaorigin\n"})
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		status := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
		if !status.Running && status.Available && status.State != "error" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20}))
	var note vault.Node
	for _, item := range page.Items {
		if item.Path == "Note.md" {
			note = item
		}
	}
	if note.ID == "" {
		t.Fatal("note not listed")
	}
	doc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: note.ID}))
	firstSave := require(t, a.SaveFile(SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: note.ID, ExpectedRevision: doc.Revision, Text: "betamanual\n", EditSeq: 1, OperationID: uuid.NewString(),
	}}))
	if firstSave.HistoryWarning != nil {
		t.Fatalf("history warning: %+v", firstSave.HistoryWarning)
	}
	secondSave := require(t, a.SaveFile(SaveRequest{SessionRef: ref, Auto: true, SaveInput: vault.SaveInput{
		FileID: note.ID, ExpectedRevision: firstSave.Revision, Text: "gammac\n", EditSeq: 2, OperationID: uuid.NewString(),
	}}))
	history := require(t, a.ListHistory(FileRequest{SessionRef: ref, FileID: note.ID}))
	if len(history.Events) != 3 || history.Events[0].Source != "auto" || history.Events[1].Source != "manual" ||
		history.Events[2].Source != "initial" {
		t.Fatalf("history: %+v", history)
	}
	origin := history.Events[2]
	compared := require(t, a.CompareHistory(HistoryCompareRequest{SessionRef: ref, FileID: note.ID, EventID: origin.ID}))
	if compared.Text != "alphaorigin\n" || compared.CurrentRevision != secondSave.Revision ||
		!contains(compared.Diff, "-gammac") || !contains(compared.Diff, "+alphaorigin") {
		t.Fatalf("compare: %+v", compared)
	}
	// An external change after the comparison requires a fresh preview.
	if err := os.WriteFile(filepath.Join(root, "Note.md"), []byte("external\n"), 0600); err != nil {
		t.Fatal(err)
	}
	expectCode(t, a.RestoreHistory(HistoryRestoreRequest{SessionRef: ref, FileID: note.ID, EventID: origin.ID,
		ExpectedRevision: compared.CurrentRevision, OperationID: uuid.NewString()}), "HISTORY_STALE")
	if data, _ := os.ReadFile(filepath.Join(root, "Note.md")); string(data) != "external\n" {
		t.Fatalf("stale restore wrote disk: %q", data)
	}
	// Refresh the node and restore through the app bridge.
	page = require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20}))
	for _, item := range page.Items {
		if item.Path == "Note.md" {
			note = item
		}
	}
	doc = require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: note.ID}))
	// Save external text as an ordinary revision first, then compare again.
	saveExternal := require(t, a.SaveFile(SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: note.ID, ExpectedRevision: doc.Revision, Text: "external\n", EditSeq: 3, OperationID: uuid.NewString(),
	}}))
	compared = require(t, a.CompareHistory(HistoryCompareRequest{SessionRef: ref, FileID: note.ID, EventID: origin.ID}))
	restored := require(t, a.RestoreHistory(HistoryRestoreRequest{SessionRef: ref, FileID: note.ID, EventID: origin.ID,
		ExpectedRevision: saveExternal.Revision, OperationID: uuid.NewString()}))
	if restored.Revision == saveExternal.Revision {
		t.Fatal("restore did not change revision")
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Note.md")); string(data) != "alphaorigin\n" {
		t.Fatalf("restored disk: %q", data)
	}
	after := require(t, a.ListHistory(FileRequest{SessionRef: ref, FileID: note.ID}))
	if len(after.Events) != 4 || after.Events[0].Source != "restore" {
		t.Fatalf("history after restore: %+v", after)
	}
	// Search index eventually reflects restored content.
	waitForSearch(t, a, ref, "alphaorigin")
	// Clear removes the history only.
	require(t, a.ClearHistory(ref))
	cleared := require(t, a.ListHistory(FileRequest{SessionRef: ref, FileID: note.ID}))
	if len(cleared.Events) != 0 {
		t.Fatalf("cleared history: %+v", cleared)
	}
	// Recreate history, close and forget the profile: snapshots are included
	// in the preview hash and removed with the profile, while vault files stay.
	doc = require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: note.ID}))
	require(t, a.SaveFile(SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: note.ID, ExpectedRevision: doc.Revision, Text: "kept\n", EditSeq: 4, OperationID: uuid.NewString(),
	}}))
	require(t, a.CloseVault(ref))
	preview := require(t, a.PreviewForget(RecentRequest{VaultID: session.VaultID}))
	if preview.HistoryEvents < 2 || preview.HistoryBytes <= 0 {
		t.Fatalf("forget preview history: %+v", preview)
	}
	require(t, a.ForgetVault(ForgetRequest{VaultID: session.VaultID, ConfirmationID: preview.ConfirmationID}))
	historyRoot := filepath.Join(home, "vaults", session.VaultID, "history")
	if _, err := os.Stat(historyRoot); !os.IsNotExist(err) {
		t.Fatalf("history remained after forget: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "Note.md")); err != nil || string(data) != "kept\n" {
		t.Fatalf("vault file changed by forget: %q %v", data, err)
	}
}

func contains(value, part string) bool {
	return len(part) == 0 || (len(value) >= len(part) && (func() bool {
		for i := 0; i+len(part) <= len(value); i++ {
			if value[i:i+len(part)] == part {
				return true
			}
		}
		return false
	})())
}

func waitForSearch(t *testing.T, a *App, ref SessionRef, query string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		page := require(t, a.Search(SearchRequest{SessionRef: ref, Query: query, RequestID: uuid.NewString(), Limit: 10}))
		if len(page.Items) > 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("search did not find %q", query)
}
