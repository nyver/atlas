package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func waitAttachmentScan(t *testing.T, a *App, ref SessionRef, jobID string) AttachmentScanStatus {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		status := require(t, a.AttachmentScanStatus(JobRequest{SessionRef: ref, JobID: jobID}))
		if !status.Running {
			return status
		}
		if time.Now().After(deadline) {
			t.Fatal("attachment scan did not finish")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestAttachmentScanTaskPaginationRecoveryAndInvalidation(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	if err := os.MkdirAll(filepath.Join(root, "Вложения"), 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, root, "00 Главная.md", "# Главная\n\n[файл](Вложения/файл.pdf)\n[пропал](Вложения/пропал.pdf)\n")
	writeGitFixture(t, root, filepath.Join("Вложения", "файл.pdf"), "pdf")
	writeGitFixture(t, root, filepath.Join("Вложения", "буферный.zip"), "buffer")
	writeGitFixture(t, root, filepath.Join("Вложения", "лишний.bin"), "unused")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	events := make(chan AttachmentScanEvent, 128)
	SetAttachmentScanPublisher(a, func(event AttachmentScanEvent) { events <- event })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	require(t, a.SetAttachmentSettings(AttachmentSettingsRequest{SessionRef: ref, Folder: "Вложения", Template: "{date}-{id}"}))
	note := require(t, a.ReadFile(FileRequest{ref, session.InitialFileID}))

	invalidBuffer := a.StartAttachmentScan(AttachmentScanRequest{SessionRef: ref, Buffers: []vault.OpenNoteBuffer{{
		FileID: uuid.NewString(), Text: "чужой буфер",
	}}})
	expectCode(t, invalidBuffer, "INVALID_OPERATION")

	started := require(t, a.StartAttachmentScan(AttachmentScanRequest{SessionRef: ref, Buffers: []vault.OpenNoteBuffer{{
		TabID: "tab", FileID: note.FileID, BaseRevision: note.Revision, EditSeq: 2,
		Text: "# Главная\n\n[новый](Вложения/буферный.zip)\n",
	}}}))
	if !started.Running || started.JobID == "" || started.State != "running" {
		t.Fatalf("start status: %+v", started)
	}
	readyStatus := waitAttachmentScan(t, a, ref, started.JobID)
	if readyStatus.State != "ready" || !readyStatus.Available || readyStatus.Stale || readyStatus.Partial {
		t.Fatalf("ready status: %+v", readyStatus)
	}
	var sawProgress, sawReady bool
	for len(events) > 0 {
		event := <-events
		if event.SessionID != session.SessionID || event.JobID != started.JobID || event.Data.Seq == 0 {
			t.Fatalf("wrong event metadata: %+v", event)
		}
		switch event.Topic {
		case "attachments.progress":
			sawProgress = true
		case "attachments.ready":
			sawReady = true
		}
	}
	if !sawProgress || !sawReady {
		t.Fatalf("missing scan events: progress=%t ready=%t", sawProgress, sawReady)
	}

	first := require(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "files", Limit: 1}))
	if len(first.Items) != 1 || first.NextCursor == "" || len(first.Items[0].Usages) != 1 ||
		first.Items[0].Path != "Вложения/буферный.zip" || !first.Items[0].Usages[0].Unsaved {
		t.Fatalf("first file page: %+v", first)
	}
	second := require(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "files", Limit: 10, Cursor: first.NextCursor}))
	if len(second.Items) != 2 || second.NextCursor != "" {
		t.Fatalf("second file page: %+v", second)
	}
	unused := require(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "unused", Limit: 10}))
	if len(unused.Items) != 1 || unused.Items[0].Path != "Вложения/лишний.bin" || !unused.Items[0].Unused {
		t.Fatalf("unused page: %+v", unused)
	}
	missing := require(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "missing", Limit: 10}))
	// The frontend validates the JSON shape, including empty arrays.
	for _, page := range []AttachmentPage{first, second, unused, missing} {
		data, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]json.RawMessage
		if err := json.Unmarshal(data, &wire); err != nil {
			t.Fatal(err)
		}
		if string(wire["skipped"]) != "[]" {
			t.Errorf("%s: expected an empty skipped array", page.Kind)
		}
	}
	if len(missing.Items) != 1 || missing.Items[0].Type != "missing" || missing.Items[0].Path != "Вложения/пропал.pdf" ||
		missing.Items[0].ExpectedPath != "Вложения/пропал.pdf" || len(missing.Items[0].Usages) != 1 ||
		missing.Items[0].Usages[0].Line != 4 {
		t.Fatalf("missing page: %+v", missing)
	}
	expectCode(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "other", Limit: 10}), "INVALID_OPERATION")
	expectCode(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "files", Limit: 0}), "INVALID_OPERATION")

	// A file mutation invalidates the snapshot and its cursors.
	require(t, a.PutDraft(PutDraftRequest{ref, vault.DraftInput{FileID: note.FileID, BaseRevision: note.Revision, Text: "черновик", EditSeq: 1}}))
	doc := require(t, a.ReadFile(FileRequest{ref, note.FileID}))
	require(t, a.SaveFile(SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: note.FileID, ExpectedRevision: doc.Revision, Text: doc.Text + "\nновая строка\n",
		EditSeq: 2, OperationID: uuid.NewString(),
	}}))
	expectCode(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "files", Limit: 10, Cursor: first.NextCursor}), "CURSOR_STALE")
	stale := require(t, a.AttachmentScanStatus(JobRequest{SessionRef: ref, JobID: started.JobID}))
	if stale.Available || !stale.Stale || stale.State != "ready" {
		t.Fatalf("invalidated status: %+v", stale)
	}
	expectCode(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "files", Limit: 10}), "CURSOR_STALE")

	// Recovery after lost events uses the status request and starts a new scan.
	restarted := require(t, a.StartAttachmentScan(AttachmentScanRequest{SessionRef: ref})).JobID
	restartedStatus := waitAttachmentScan(t, a, ref, restarted)
	if !restartedStatus.Available || restartedStatus.Stale {
		t.Fatalf("restarted scan: %+v", restartedStatus)
	}
	fresh := require(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: restarted, Kind: "missing", Limit: 10}))
	if len(fresh.Items) != 1 || fresh.Items[0].Path != "Вложения/пропал.pdf" {
		t.Fatalf("restarted page: %+v", fresh)
	}

	// Closing the session discards the task and its results.
	require(t, a.CloseVault(ref))
	expectCode(t, a.AttachmentScanStatus(JobRequest{SessionRef: ref, JobID: restarted}), "SESSION_CLOSED")
	expectCode(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: restarted, Kind: "files", Limit: 10}), "SESSION_CLOSED")

	// A second vault cannot read the first vault's task or identifiers.
	otherRoot := filepath.Join(t.TempDir(), "other")
	if err := os.MkdirAll(otherRoot, 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, otherRoot, "Другая.md", "# Другая\n")
	dialogs := a.dialogs.(*testDialogs)
	dialogs.directory = otherRoot
	other := require(t, a.ChooseVault(ChooseRequest{})).Session
	expectCode(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: SessionRef{other.SessionID}, JobID: restarted, Kind: "files", Limit: 10}), "CURSOR_STALE")
}

func TestAttachmentScanCancelAndSessionSwitch(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	if err := os.MkdirAll(filepath.Join(root, "Notes", "Part"), 0700); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 800; index++ {
		writeGitFixture(t, root, filepath.Join("Notes", "Part", strings.Repeat("a", 1)+"-"+uuid.NewString()+".md"), "# Заметка\n\n[файл](Вложения/файл.pdf)\n")
	}
	if err := os.MkdirAll(filepath.Join(root, "Вложения"), 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, root, filepath.Join("Вложения", "файл.pdf"), "pdf")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	started := require(t, a.StartAttachmentScan(AttachmentScanRequest{SessionRef: ref}))
	require(t, a.CancelAttachmentScan(JobRequest{SessionRef: ref, JobID: started.JobID}))
	status := waitAttachmentScan(t, a, ref, started.JobID)
	if status.State != "cancelled" || status.Running || status.Available || status.Code != "CANCELLED" {
		t.Fatalf("cancel status: %+v", status)
	}
	expectCode(t, a.AttachmentPage(AttachmentPageRequest{SessionRef: ref, JobID: started.JobID, Kind: "files", Limit: 10}), "CURSOR_STALE")

	// Switching the vault while a task is running stops and waits for it.
	secondRoot, secondHome := t.TempDir(), testutil.TempProfile(t)
	if err := os.MkdirAll(secondRoot, 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, secondRoot, "00.md", "# Вторая\n")
	a.dialogs.(*testDialogs).directory = secondRoot
	started = require(t, a.StartAttachmentScan(AttachmentScanRequest{SessionRef: ref}))
	second := require(t, a.ChooseVault(ChooseRequest{})).Session
	expectCode(t, a.AttachmentScanStatus(JobRequest{SessionRef: ref, JobID: started.JobID}), "SESSION_CLOSED")
	status2 := require(t, a.AttachmentScanStatus(JobRequest{SessionRef: SessionRef{second.SessionID}}))
	if status2.State != "idle" {
		t.Fatalf("new session inherited scan: %+v", status2)
	}
	_ = secondHome
}
