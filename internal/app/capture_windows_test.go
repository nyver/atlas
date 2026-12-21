package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func waitSearchPath(t *testing.T, a *App, ref SessionRef, query, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		response := a.Search(SearchRequest{SessionRef: ref, Query: query, Limit: 30, RequestID: uuid.NewString()})
		if response.OK && response.Value != nil {
			for _, item := range response.Value.Items {
				if item.Path == path {
					return
				}
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("search did not find %q in %s", query, path)
}

func waitOperationAutoCommit(t *testing.T, a *App, ref SessionRef, operationID string) *AutoCommitStatus {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		op := require(t, a.GetOperation(OperationRequest{SessionRef: ref, OperationID: operationID}))
		if op.Receipt != nil && op.Receipt.AutoCommit != nil && op.Receipt.AutoCommit.Status != "pending" {
			return op.Receipt.AutoCommit
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("capture autocommit did not settle")
	return nil
}

func TestCaptureIndexGitIntegrationAndReplay(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "base.md", "base\n")
	a, opened, job := openGit(t, root, true)
	ref := SessionRef{opened.SessionID}
	require(t, a.InitRepository(GitInitRequest{job(), root, "main"}))
	gitIdentity(t, root)
	testGit(t, root, "add", "--", "base.md")
	testGit(t, root, "commit", "-m", "initial")
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, false, "{file} — {date}"}))
	waitIndex(t, a, ref)

	// Inbox creation reaches the SQLite index.
	inboxOp := uuid.NewString()
	target := require(t, a.PrepareCapture(CapturePrepareRequest{
		SessionRef: ref, OperationID: inboxOp, Destination: vault.CaptureInbox,
	}))
	inbox := require(t, a.CaptureText(CaptureRequest{
		SessionRef: ref, OperationID: inboxOp, Destination: vault.CaptureInbox, Text: "инбоксУникальныйТермин",
	}))
	if !inbox.Created || inbox.Node.Path != target.Path {
		t.Fatalf("inbox capture: %+v, target %+v", inbox, target)
	}
	waitSearchPath(t, a, ref, "инбоксУникальныйТермин", inbox.Node.Path)

	// Template creation is indexed as well.
	templateOp := uuid.NewString()
	templateNote := require(t, a.CreateFromTemplate(TemplateCreateRequest{
		SessionRef: ref, OperationID: templateOp, TemplateID: "builtin:adr",
		ParentPath: "", Name: "ШаблоннаяЗаметка", Selection: "шаблонныйУникальныйТермин",
		YAMLValues: map[string]string{},
	}))
	waitSearchPath(t, a, ref, "шаблонныйУникальныйТермин", templateNote.Node.Path)

	// First daily capture creates the note and is searchable.
	dailyOp1 := uuid.NewString()
	require(t, a.PrepareCapture(CapturePrepareRequest{
		SessionRef: ref, OperationID: dailyOp1, Destination: vault.CaptureToday,
	}))
	daily1 := require(t, a.CaptureText(CaptureRequest{
		SessionRef: ref, OperationID: dailyOp1, Destination: vault.CaptureToday, Text: "дневнойПервыйТермин",
	}))
	if !daily1.Created {
		t.Fatalf("first daily capture: %+v", daily1)
	}
	dailyPath := daily1.Node.Path
	waitSearchPath(t, a, ref, "дневнойПервыйТермин", dailyPath)

	// Appending an existing daily note commits once through the explicit save path.
	dailyOp2 := uuid.NewString()
	require(t, a.PrepareCapture(CapturePrepareRequest{
		SessionRef: ref, OperationID: dailyOp2, Destination: vault.CaptureToday,
	}))
	dailyRequest := CaptureRequest{
		SessionRef: ref, OperationID: dailyOp2, Destination: vault.CaptureToday, Text: "дневнойВторойТермин",
	}
	daily2 := require(t, a.CaptureText(dailyRequest))
	if daily2.Created || daily2.Node.ID != daily1.Node.ID {
		t.Fatalf("second daily capture: %+v", daily2)
	}
	committed := waitOperationAutoCommit(t, a, ref, dailyOp2)
	if committed.Status != "committed" || committed.OID == "" {
		t.Fatalf("append autocommit: %+v", committed)
	}
	commitCount := testGit(t, root, "rev-list", "--count", "HEAD")
	if commitCount != "2" {
		t.Fatalf("append commit count = %s", commitCount)
	}
	waitSearchPath(t, a, ref, "дневнойВторойТермин", dailyPath)

	// Replaying the same operation creates no second paragraph, file or commit.
	replayed := require(t, a.CaptureText(dailyRequest))
	if replayed.Node.ID != daily2.Node.ID || replayed.Revision != daily2.Revision || replayed.Created {
		t.Fatalf("replayed append: %+v", replayed)
	}
	replayedStatus := waitOperationAutoCommit(t, a, ref, dailyOp2)
	if replayedStatus.Status != "committed" || replayedStatus.OID != committed.OID {
		t.Fatalf("replayed autocommit status changed: %+v", replayedStatus)
	}
	if count := testGit(t, root, "rev-list", "--count", "HEAD"); count != commitCount {
		t.Fatalf("replay created a commit: %s", count)
	}
	content, err := os.ReadFile(filepath.Join(root, dailyPath))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(content), "дневнойВторойТермин") != 1 {
		t.Fatalf("replay duplicated paragraph:\n%s", content)
	}

	// A failing Git hook does not undo or fail the confirmed note write.
	hooks := filepath.Join(root, ".git", "atlas-test-hooks")
	if err := os.MkdirAll(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, hooks, "pre-commit", "#!/bin/sh\nexit 1\n")
	dailyOp3 := uuid.NewString()
	require(t, a.PrepareCapture(CapturePrepareRequest{
		SessionRef: ref, OperationID: dailyOp3, Destination: vault.CaptureToday,
	}))
	daily3 := require(t, a.CaptureText(CaptureRequest{
		SessionRef: ref, OperationID: dailyOp3, Destination: vault.CaptureToday, Text: "сбойGitТермин",
	}))
	if daily3.Created || daily3.Revision == daily2.Revision {
		t.Fatalf("write failed with failing Git hook: %+v", daily3)
	}
	if !strings.Contains(string(mustReadFile(t, filepath.Join(root, dailyPath))), "сбойGitТермин") {
		t.Fatal("write result not present on disk")
	}
	failed := waitOperationAutoCommit(t, a, ref, dailyOp3)
	if failed.Status == "committed" || failed.Failure == nil || failed.Failure.Code != "GIT_REJECTED" {
		t.Fatalf("expected Git failure, got %+v", failed)
	}
	if count := testGit(t, root, "rev-list", "--count", "HEAD"); count != commitCount {
		t.Fatalf("failed Git hook changed commit count: %s", count)
	}
	if err := os.Remove(filepath.Join(hooks, "pre-commit")); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureDirectRequestsSubstitutionAndReconciliation(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	writeNotesFile(t, filepath.Join(root, "base.md"), "base\n")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	foreign := SessionRef{uuid.NewString()}

	op1 := uuid.NewString()
	expectCode(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: foreign, OperationID: op1, Destination: vault.CaptureInbox}), "SESSION_CLOSED")
	expectCode(t, a.CaptureText(CaptureRequest{SessionRef: foreign, OperationID: op1, Destination: vault.CaptureInbox, Text: "текст"}), "SESSION_CLOSED")
	expectCode(t, a.GetOperation(OperationRequest{SessionRef: foreign, OperationID: op1}), "SESSION_CLOSED")

	// Repeating prepare with the same snapshot is idempotent; changing destination is rejected.
	inboxTarget := require(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: ref, OperationID: op1, Destination: vault.CaptureInbox}))
	repeatTarget := require(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: ref, OperationID: op1, Destination: vault.CaptureInbox}))
	if repeatTarget != inboxTarget || inboxTarget.Exists {
		t.Fatalf("repeat prepare changed target: %+v vs %+v", repeatTarget, inboxTarget)
	}
	expectCode(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: ref, OperationID: op1, Destination: vault.CaptureToday}), "INVALID_OPERATION")
	expectCode(t, a.CaptureText(CaptureRequest{SessionRef: ref, OperationID: op1, Destination: vault.CaptureToday, Text: "текст"}), "INVALID_OPERATION")
	if status := require(t, a.GetOperation(OperationRequest{SessionRef: ref, OperationID: op1})); status.Status != "unknown" {
		t.Fatalf("rejected substitution recorded an operation: %+v", status)
	}

	// Changing settings between prepare and submit invalidates the snapshot.
	op2 := uuid.NewString()
	require(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: ref, OperationID: op2, Destination: vault.CaptureToday}))
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: "Changed/YYYY-MM-DD.md", CaptureDestination: vault.CaptureInbox,
	}))
	expectCode(t, a.CaptureText(CaptureRequest{SessionRef: ref, OperationID: op2, Destination: vault.CaptureToday, Text: "текст"}), "INVALID_OPERATION")
	if _, err := os.Stat(filepath.Join(root, "Daily")); !os.IsNotExist(err) {
		t.Fatalf("substituted snapshot wrote a file: %v", err)
	}
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
	}))

	// Lost response before the write: unknown operation, retry keeps the prepared plan.
	op3 := uuid.NewString()
	plan := require(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: ref, OperationID: op3, Destination: vault.CaptureInbox}))
	if status := require(t, a.GetOperation(OperationRequest{SessionRef: ref, OperationID: op3})); status.Status != "unknown" {
		t.Fatalf("operation before write: %+v", status)
	}
	planAgain := require(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: ref, OperationID: op3, Destination: vault.CaptureInbox}))
	if planAgain != plan {
		t.Fatalf("retry prepare before write changed target: %+v vs %+v", planAgain, plan)
	}
	first := require(t, a.CaptureText(CaptureRequest{SessionRef: ref, OperationID: op3, Destination: vault.CaptureInbox, Text: "{{date}}"}))
	if !first.Created || first.Node.Path != plan.Path {
		t.Fatalf("capture after lost prepare response: %+v", first)
	}

	// Lost response after the write is reconciled through GetOperation and replayed without duplicates.
	op4 := uuid.NewString()
	plan4 := require(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: ref, OperationID: op4, Destination: vault.CaptureInbox}))
	written := require(t, a.CaptureText(CaptureRequest{SessionRef: ref, OperationID: op4, Destination: vault.CaptureInbox, Text: "потерянный ответ"}))
	reconciled := require(t, a.GetOperation(OperationRequest{SessionRef: ref, OperationID: op4}))
	if reconciled.Status != "saved" || reconciled.Receipt == nil || reconciled.Receipt.Path != plan4.Path ||
		reconciled.Receipt.Revision != written.Revision || !reconciled.Receipt.Created ||
		reconciled.Receipt.FileID != written.Node.ID {
		t.Fatalf("reconciled inbox operation: %+v", reconciled)
	}
	replayed := require(t, a.CaptureText(CaptureRequest{SessionRef: ref, OperationID: op4, Destination: vault.CaptureInbox, Text: "потерянный ответ"}))
	if replayed.Node.ID != written.Node.ID || replayed.Revision != written.Revision || !replayed.Created {
		t.Fatalf("replayed inbox operation: %+v", replayed)
	}
	entries, err := os.ReadDir(filepath.Join(root, "Inbox"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("inbox retained duplicates: %v, %v", entries, err)
	}

	// Existing daily append also reconciles and replays once.
	op5 := uuid.NewString()
	createdDaily := require(t, a.OpenToday(OpenTodayRequest{SessionRef: ref, OperationID: op5}))
	op6 := uuid.NewString()
	dailyTarget := require(t, a.PrepareCapture(CapturePrepareRequest{SessionRef: ref, OperationID: op6, Destination: vault.CaptureToday}))
	if !dailyTarget.Exists || dailyTarget.Path != createdDaily.Node.Path {
		t.Fatalf("existing daily prepare: %+v", dailyTarget)
	}
	appendRequest := CaptureRequest{SessionRef: ref, OperationID: op6, Destination: vault.CaptureToday, Text: "один абзац"}
	appended := require(t, a.CaptureText(appendRequest))
	appendStatus := require(t, a.GetOperation(OperationRequest{SessionRef: ref, OperationID: op6}))
	if appendStatus.Status != "saved" || appendStatus.Receipt == nil ||
		appendStatus.Receipt.Path != createdDaily.Node.Path || appendStatus.Receipt.Revision != appended.Revision ||
		appendStatus.Receipt.Created {
		t.Fatalf("reconciled daily append: %+v", appendStatus)
	}
	appendReplay := require(t, a.CaptureText(appendRequest))
	if appendReplay.Revision != appended.Revision || appendReplay.Created {
		t.Fatalf("replayed daily append: %+v", appendReplay)
	}
	content := string(mustReadFile(t, filepath.Join(root, createdDaily.Node.Path)))
	if strings.Count(content, "один абзац") != 1 {
		t.Fatalf("append replay duplicated text: %q", content)
	}
}

func mustReadFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
