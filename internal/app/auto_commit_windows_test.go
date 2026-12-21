package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/assistant"
	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func autoCommitWorkspace(t *testing.T, root string) (*App, SessionRef, func(string, string, int) SaveRequest) {
	t.Helper()
	a, opened, job := openGit(t, root, false)
	ref := SessionRef{opened.SessionID}
	settings := require(t, a.InitRepository(GitInitRequest{job(), root, "main"}))
	gitIdentity(t, root)
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, false, "{file} — {date}"}))
	if !settings.Trusted {
		t.Fatal(settings)
	}
	return a, ref, func(name, text string, seq int) SaveRequest {
		t.Helper()
		page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: opened.RootID, Limit: 30}))
		for _, node := range page.Items {
			if node.Path == name {
				doc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: node.ID}))
				return SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
					FileID: node.ID, ExpectedRevision: doc.Revision, Text: text, OperationID: uuid.NewString(), EditSeq: seq,
				}}
			}
		}
		t.Fatalf("file missing: %s", name)
		return SaveRequest{}
	}
}

func awaitAutoCommit(t *testing.T, a *App, req SaveRequest) AutoCommitStatus {
	t.Helper()
	limit := time.Now().Add(20 * time.Second)
	for time.Now().Before(limit) {
		op := require(t, a.GetOperation(OperationRequest{SessionRef: req.SessionRef, OperationID: req.OperationID}))
		if op.Receipt == nil || op.Receipt.AutoCommit == nil {
			t.Fatalf("missing save or Git status: %+v", op)
		}
		if op.Receipt.AutoCommit.Status != "pending" {
			return *op.Receipt.AutoCommit
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("autocommit failed to settle")
	return AutoCommitStatus{}
}

func TestSaveAutoCommitReceipt(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	a, ref, request := autoCommitWorkspace(t, root)
	req := request("note.md", "saved\n", 1)
	receipt := require(t, a.SaveFile(req))
	if receipt.AutoCommit == nil || receipt.Revision == req.ExpectedRevision {
		t.Fatal(receipt)
	}
	committed := awaitAutoCommit(t, a, req)
	if committed.Status != "committed" || committed.OID != testGit(t, root, "rev-parse", "HEAD") {
		t.Fatal(committed)
	}
	if replay := require(t, a.SaveFile(req)); replay.AutoCommit == nil || replay.AutoCommit.OID != committed.OID {
		t.Fatal(replay)
	}
	conflict := req
	conflict.Text = "changed request\n"
	expectCode(t, a.SaveFile(conflict), "INVALID_OPERATION")
	conflict.OperationID = uuid.NewString()
	expectCode(t, a.SaveFile(conflict), "REVISION_CONFLICT")
	if got := require(t, a.SaveFile(request("note.md", "saved\n", 2))); got.AutoCommit != nil {
		t.Fatal(got)
	}
	if testGit(t, root, "rev-list", "--count", "HEAD") != "1" {
		t.Fatal("save retry produced a new commit")
	}
	require(t, a.CloseVault(ref))
	expectCode(t, a.GetOperation(OperationRequest{ref, req.OperationID}), "SESSION_CLOSED")
}

func setAutoCommitWindow(t *testing.T, a *App, window time.Duration) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current == nil {
		t.Fatal("session is closed")
	}
	a.current.autoCommitBatchWindow = window
}

func TestAutoCommitBatchesAutoSaves(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	writeGitFixture(t, root, "other.md", "other\n")
	a, ref, request := autoCommitWorkspace(t, root)
	setAutoCommitWindow(t, a, 2*time.Second)
	testGit(t, root, "add", "--", "note.md", "other.md")
	testGit(t, root, "commit", "-m", "initial")
	initial := testGit(t, root, "rev-parse", "HEAD")

	first := request("note.md", "auto one\n", 1)
	first.Auto = true
	firstReceipt := require(t, a.SaveFile(first))
	if firstReceipt.AutoCommit == nil || firstReceipt.AutoCommit.Status != "pending" {
		t.Fatalf("batched save receipt: %+v", firstReceipt)
	}
	second := request("note.md", "auto two\n", 2)
	second.Auto = true
	require(t, a.SaveFile(second))
	third := request("other.md", "other auto\n", 1)
	third.Auto = true
	require(t, a.SaveFile(third))

	if got := awaitAutoCommit(t, a, third); got.Status != "committed" || got.OID == initial {
		t.Fatalf("batch commit: %+v failure=%+v", got, got.Failure)
	}
	if count := testGit(t, root, "rev-list", "--count", "HEAD"); count != "2" {
		t.Fatalf("batch produced %s commits", count)
	}
	if got := testGit(t, root, "show", "HEAD:note.md"); got != "auto two" {
		t.Fatalf("note committed content: %q", got)
	}
	if got := testGit(t, root, "show", "HEAD:other.md"); got != "other auto" {
		t.Fatalf("other committed content: %q", got)
	}
	for _, req := range []SaveRequest{first, second, third} {
		op := require(t, a.GetOperation(OperationRequest{SessionRef: ref, OperationID: req.OperationID}))
		if op.Receipt == nil || op.Receipt.AutoCommit == nil || op.Receipt.AutoCommit.Status != "committed" ||
			op.Receipt.AutoCommit.OID != testGit(t, root, "rev-parse", "HEAD") {
			t.Fatalf("batched receipt did not settle: %+v", op)
		}
	}
}

func TestExplicitSaveFlushesAutoCommitBatch(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	writeGitFixture(t, root, "other.md", "other\n")
	a, ref, request := autoCommitWorkspace(t, root)
	setAutoCommitWindow(t, a, 5*time.Second)
	testGit(t, root, "add", "--", "note.md", "other.md")
	testGit(t, root, "commit", "-m", "initial")

	batched := request("other.md", "other batched\n", 1)
	batched.Auto = true
	require(t, a.SaveFile(batched))
	explicit := request("note.md", "explicit note\n", 1)
	started := time.Now()
	receipt := require(t, a.SaveFile(explicit))
	if receipt.AutoCommit == nil || receipt.AutoCommit.Status != "pending" {
		t.Fatalf("explicit receipt: %+v", receipt)
	}
	if got := awaitAutoCommit(t, a, explicit); got.Status != "committed" {
		t.Fatalf("explicit flush: %+v", got)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("explicit save waited for the batch window: %s", elapsed)
	}
	if count := testGit(t, root, "rev-list", "--count", "HEAD"); count != "2" {
		t.Fatalf("explicit flush produced %s commits", count)
	}
	if got := testGit(t, root, "show", "HEAD:note.md"); got != "explicit note" {
		t.Fatalf("explicit content: %q", got)
	}
	if got := testGit(t, root, "show", "HEAD:other.md"); got != "other batched" {
		t.Fatalf("batched content: %q", got)
	}
	op := require(t, a.GetOperation(OperationRequest{SessionRef: ref, OperationID: batched.OperationID}))
	if op.Receipt == nil || op.Receipt.AutoCommit == nil || op.Receipt.AutoCommit.Status != "committed" {
		t.Fatalf("old batch receipt: %+v", op)
	}
}

func TestAutoCommitBatchSkipsStagedOrStaleWithoutRetry(t *testing.T) {
	for _, scenario := range []string{"staged", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			writeGitFixture(t, root, "note.md", "initial\n")
			a, _, request := autoCommitWorkspace(t, root)
			setAutoCommitWindow(t, a, 300*time.Millisecond)
			testGit(t, root, "add", "--", "note.md")
			testGit(t, root, "commit", "-m", "initial")
			initial := testGit(t, root, "rev-parse", "HEAD")
			req := request("note.md", "saved before skip\n", 1)
			req.Auto = true
			require(t, a.SaveFile(req))
			if scenario == "staged" {
				writeGitFixture(t, root, "foreign.md", "foreign staged\n")
				testGit(t, root, "add", "--", "foreign.md")
			} else {
				writeGitFixture(t, root, "note.md", "external write during window\n")
			}
			got := awaitAutoCommit(t, a, req)
			if got.Status != "skipped" || got.Failure == nil {
				t.Fatalf("expected skipped batch: %+v", got)
			}
			if scenario == "staged" && got.Failure.Code != "GIT_STAGED" {
				t.Fatalf("staged failure: %+v", got.Failure)
			}
			if scenario == "stale" && got.Failure.Code != "GIT_PLAN_STALE" {
				t.Fatalf("stale failure: %+v", got.Failure)
			}
			if testGit(t, root, "rev-parse", "HEAD") != initial {
				t.Fatal("skipped batch created a commit")
			}
			if scenario == "staged" {
				if staged := testGit(t, root, "diff", "--cached", "--name-only"); staged != "foreign.md" {
					t.Fatalf("foreign staged entry changed: %q", staged)
				}
			} else if disk, err := os.ReadFile(filepath.Join(root, "note.md")); err != nil || string(disk) != "external write during window\n" {
				t.Fatalf("external write lost: %q, %v", disk, err)
			}
			time.Sleep(600 * time.Millisecond)
			if testGit(t, root, "rev-parse", "HEAD") != initial {
				t.Fatal("batch retried automatically")
			}
		})
	}
}

func TestAutoCommitBatchSkipsWhileGitBusy(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	writeGitFixture(t, root, "other.md", "other\n")
	a, opened, request := autoCommitWorkspace(t, root)
	setAutoCommitWindow(t, a, 300*time.Millisecond)
	testGit(t, root, "add", "--", "note.md", "other.md")
	testGit(t, root, "commit", "-m", "initial")
	initial := testGit(t, root, "rev-parse", "HEAD")
	hooks := filepath.Join(root, ".git", "atlas-test-hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, hooks, "pre-commit", "#!/bin/sh\n: > .git/hook-started\nwhile test ! -f .git/hook-release; do sleep 0.1; done\n")
	explicit := request("note.md", "explicit while hook\n", 1)
	require(t, a.SaveFile(explicit))
	limit := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, ".git", "hook-started")); err == nil {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("autocommit hook did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	batched := request("other.md", "auto while busy\n", 1)
	batched.Auto = true
	require(t, a.SaveFile(batched))
	got := awaitAutoCommit(t, a, batched)
	if got.Status != "skipped" || got.Failure == nil || got.Failure.Code != "GIT_BUSY" {
		t.Fatalf("busy batch: %+v", got)
	}
	writeGitFixture(t, root, filepath.Join(".git", "hook-release"), "")
	if committed := awaitAutoCommit(t, a, explicit); committed.Status != "committed" {
		t.Fatalf("explicit commit after busy batch: %+v", committed)
	}
	if testGit(t, root, "rev-list", "--count", "HEAD") != "2" {
		t.Fatal("busy batch was retried")
	}
	if head := testGit(t, root, "rev-parse", "HEAD"); head == initial {
		t.Fatal("explicit commit missing")
	}
	if status := testGit(t, root, "status", "--porcelain=v1"); !strings.Contains(status, "other.md") {
		// git show verifies whether other.md was committed; it must remain only on disk.
		t.Fatalf("unexpected status after busy batch: %q", status)
	}
	if got := testGit(t, root, "show", "HEAD:other.md"); got != "other" {
		t.Fatalf("busy batch committed after skip: %q", got)
	}
	_ = opened
}

func TestAutoCommitBatchDroppedOnClose(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	a, ref, request := autoCommitWorkspace(t, root)
	setAutoCommitWindow(t, a, 1*time.Second)
	testGit(t, root, "add", "--", "note.md")
	testGit(t, root, "commit", "-m", "initial")
	initial := testGit(t, root, "rev-parse", "HEAD")
	req := request("note.md", "saved before close\n", 1)
	req.Auto = true
	require(t, a.SaveFile(req))
	pending := require(t, a.AutoCommitBatch(ref))
	if !pending.Pending || len(pending.Paths) != 1 || pending.Paths[0] != "note.md" ||
		pending.OperationID != req.OperationID || pending.Path != "note.md" {
		t.Fatalf("pending batch: %+v", pending)
	}
	require(t, a.CloseVault(ref))
	expectCode(t, a.GetOperation(OperationRequest{ref, req.OperationID}), "SESSION_CLOSED")
	time.Sleep(1300 * time.Millisecond)
	if testGit(t, root, "rev-parse", "HEAD") != initial || testGit(t, root, "rev-list", "--count", "HEAD") != "1" {
		t.Fatal("closed session committed the pending batch")
	}
	if disk, err := os.ReadFile(filepath.Join(root, "note.md")); err != nil || string(disk) != "saved before close\n" {
		t.Fatalf("saved file after closure: %q, %v", disk, err)
	}
	reopened := require(t, a.OpenRecent(RecentRequest{firstVaultID(t, a)})).Session
	_ = reopened
}

func TestAutoCommitBatchFlush(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	a, ref, request := autoCommitWorkspace(t, root)
	setAutoCommitWindow(t, a, 5*time.Second)
	testGit(t, root, "add", "--", "note.md")
	testGit(t, root, "commit", "-m", "initial")
	req := request("note.md", "flushed batch\n", 1)
	req.Auto = true
	require(t, a.SaveFile(req))
	started := time.Now()
	flushed := require(t, a.FlushAutoCommitBatch(ref))
	if flushed.Pending || flushed.OperationID != req.OperationID || flushed.Path != "note.md" || len(flushed.Paths) != 1 {
		t.Fatalf("flush status: %+v", flushed)
	}
	if got := awaitAutoCommit(t, a, req); got.Status != "committed" {
		t.Fatalf("flushed commit: %+v", got)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("flush waited for the window: %s", elapsed)
	}
	if got := testGit(t, root, "show", "HEAD:note.md"); got != "flushed batch" {
		t.Fatalf("flushed content: %q", got)
	}
}

func firstVaultID(t *testing.T, a *App) string {
	t.Helper()
	recent := require(t, a.RecentProfiles())
	if len(recent) == 0 {
		t.Fatal("recent profile missing")
	}
	return recent[0].VaultID
}

func TestSaveAutoCommitConcurrency(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	writeGitFixture(t, root, "other.md", "other\n")
	a, ref, request := autoCommitWorkspace(t, root)
	hooks := filepath.Join(root, ".git", "atlas-test-hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, hooks, "pre-commit", "#!/bin/sh\n: > .git/hook-started\nwhile test ! -f .git/hook-release; do sleep 0.1; done\n")
	first := request("note.md", "saved\n", 1)
	baseline := require(t, a.SaveFile(first))
	limit := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, ".git", "hook-started")); err == nil {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("autocommit hook did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	second := request("note.md", "second\n", 2)
	saved := make(chan Result[SaveReceipt], 1)
	go func() { saved <- a.SaveFile(second) }()
	select {
	case answer := <-saved:
		t.Fatalf("same path published while Git was writing: %+v", answer)
	case <-time.After(100 * time.Millisecond):
	}
	other := require(t, a.SaveFile(request("other.md", "other saved\n", 1)))
	if other.AutoCommit == nil || other.AutoCommit.Failure == nil || other.AutoCommit.Failure.Code != "GIT_BUSY" {
		t.Fatal(other)
	}
	require(t, a.PutDraft(PutDraftRequest{SessionRef: ref, DraftInput: vault.DraftInput{
		FileID: first.FileID, BaseRevision: baseline.Revision, EditSeq: 3, Text: "newer draft\n",
	}}))
	writeGitFixture(t, root, ".git/hook-release", "")
	select {
	case answer := <-saved:
		require(t, answer)
	case <-time.After(8 * time.Second):
		t.Fatal("second save did not finish")
	}
	if got := awaitAutoCommit(t, a, second); got.Status != "committed" {
		t.Fatal(got)
	}
	if testGit(t, root, "show", "HEAD^:note.md") != "saved" || testGit(t, root, "show", "HEAD:note.md") != "second" {
		t.Fatal("committed revisions do not match saves")
	}
	drafts := require(t, a.ListDrafts(ref)).Drafts
	if len(drafts) != 1 || drafts[0].Draft.Text != "newer draft\n" {
		t.Fatal("newer draft was lost")
	}
}

func TestSaveAutoCommitTimeoutAndClose(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	a, ref, request := autoCommitWorkspace(t, root)
	hooks := filepath.Join(root, ".git", "atlas-test-hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, hooks, "pre-commit", "#!/bin/sh\nsleep 30\n")
	first := request("note.md", "saved\n", 1)
	require(t, a.SaveFile(first))
	if got := awaitAutoCommit(t, a, first); got.Status != "failed" || got.Failure == nil || got.Failure.Code != "GIT_TIMEOUT" || !got.Staged {
		t.Fatal(got)
	}
	// This fixture owns the interrupted Git process and can clear its lock.
	if err := os.Remove(filepath.Join(root, ".git", "index.lock")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	testGit(t, root, "rm", "--cached", "--", "note.md")
	second := request("note.md", "saved again\n", 2)
	require(t, a.SaveFile(second))
	require(t, a.CancelGit(JobRequest{ref, second.OperationID}))
	require(t, a.CloseVault(ref))
	if got, err := os.ReadFile(filepath.Join(root, "note.md")); err != nil || string(got) != "saved again\n" {
		t.Fatalf("saved file after closure: %q, %v", got, err)
	}
}

func openAllAutoCommit(t *testing.T, root string, fts bool, configure func(*App)) (*App, *SessionInfo, func() JobRequest, chan AutoCommitEvent) {
	t.Helper()
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, fts)
	t.Cleanup(func() { Shutdown(a) })
	if configure != nil {
		configure(a)
	}
	events := make(chan AutoCommitEvent, 64)
	SetAutoCommitPublisher(a, func(event AutoCommitEvent) { events <- event })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	if !require(t, a.GitSettings(ref)).Available {
		t.Skip("Git for Windows unavailable")
	}
	job := func() JobRequest { return JobRequest{SessionRef{opened.SessionID}, uuid.NewString()} }
	require(t, a.InitRepository(GitInitRequest{job(), root, "main"}))
	gitIdentity(t, root)
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), false, true, "{file} - {date}"}))
	return a, opened, job, events
}

func awaitAutoCommitEvent(t *testing.T, events <-chan AutoCommitEvent) AutoCommitEvent {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(20 * time.Second):
		t.Fatal("auto-commit event did not arrive")
		return AutoCommitEvent{}
	}
}

func gitTreeHas(t *testing.T, root, path string) bool {
	t.Helper()
	for _, entry := range strings.Split(testGit(t, root, "ls-tree", "-r", "--name-only", "-z", "HEAD"), "\x00") {
		if entry == path {
			return true
		}
	}
	return false
}

func TestAutoCommitAllFileOperations(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Цель"), 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, root, "note.md", "initial\n")
	writeGitFixture(t, root, filepath.Join("Цель", "keep.md"), "keep\n")
	a, opened, _, events := openAllAutoCommit(t, root, false, nil)
	ref := SessionRef{opened.SessionID}
	testGit(t, root, "add", "--", "note.md", filepath.Join("Цель", "keep.md"))
	testGit(t, root, "commit", "-m", "initial")

	rootPage := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: opened.RootID, Limit: 50}))
	var note, folder vault.Node
	for _, node := range rootPage.Items {
		switch node.Path {
		case "note.md":
			note = node
		case "Цель":
			folder = node
		}
	}
	if note.ID == "" || folder.ID == "" {
		t.Fatalf("fixture nodes missing: %+v", rootPage.Items)
	}

	moved := require(t, a.MoveNode(MoveNodeRequest{ref, vault.MoveInput{NodeID: note.ID, TargetDirID: folder.ID, OperationID: uuid.NewString()}}))
	if moved.Node.Path != "Цель/note.md" {
		t.Fatalf("move result: %+v", moved.Node)
	}
	event := awaitAutoCommitEvent(t, events)
	if event.Outcome.Status != "committed" || event.Path != "Цель/note.md" {
		t.Fatalf("move auto-commit: %+v", event)
	}
	if !gitTreeHas(t, root, "Цель/note.md") || testGit(t, root, "show", "HEAD:Цель/note.md") != "initial" {
		t.Fatal("move was not committed")
	}

	created := require(t, a.CreateNote(CreateRequest{ref, vault.CreateInput{ParentID: opened.RootID, Name: "Создана", OperationID: uuid.NewString()}}))
	event = awaitAutoCommitEvent(t, events)
	if event.Outcome.Status != "committed" || event.Path != created.Path {
		t.Fatalf("create auto-commit: %+v", event)
	}
	if !gitTreeHas(t, root, created.Path) {
		t.Fatal("created note was not committed")
	}

	folderPage := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: folder.ID, Limit: 50}))
	var movedNote vault.Node
	for _, node := range folderPage.Items {
		if node.Path == "Цель/note.md" {
			movedNote = node
		}
	}
	if movedNote.ID == "" {
		t.Fatal("moved note missing from listing")
	}
	duplicated := require(t, a.DuplicateNode(DuplicateNodeRequest{ref, vault.DuplicateInput{NodeID: movedNote.ID, OperationID: uuid.NewString()}}))
	event = awaitAutoCommitEvent(t, events)
	if event.Outcome.Status != "committed" || event.Path != duplicated.Node.Path {
		t.Fatalf("duplicate auto-commit: %+v", event)
	}
	if !gitTreeHas(t, root, "Цель/note (копия).md") {
		t.Fatal("duplicate was not committed")
	}

	copied := require(t, a.CopyNode(CopyNodeRequest{ref, vault.CopyInput{NodeID: movedNote.ID, TargetDirID: opened.RootID, OperationID: uuid.NewString()}}))
	event = awaitAutoCommitEvent(t, events)
	if event.Outcome.Status != "committed" || event.Path != copied.Node.Path {
		t.Fatalf("copy auto-commit: %+v", event)
	}
	if !gitTreeHas(t, root, "note.md") || testGit(t, root, "show", "HEAD:note.md") != "initial" {
		t.Fatal("copy was not committed")
	}

	deletePreview := require(t, a.DeletePreview(NodeRequest{SessionRef: ref, NodeID: copied.Node.ID, Permanent: true}))
	require(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref, DeleteInput: vault.DeleteInput{NodeID: copied.Node.ID, OperationID: uuid.NewString(), Permanent: true}, PlanID: deletePreview.PlanID}))
	event = awaitAutoCommitEvent(t, events)
	if event.Outcome.Status != "committed" || event.Path != "note.md" {
		t.Fatalf("delete auto-commit: %+v", event)
	}
	if gitTreeHas(t, root, "note.md") {
		t.Fatal("delete was not committed")
	}

	renamed := require(t, a.RenameNode(RenameNodeRequest{ref, vault.RenameInput{NodeID: movedNote.ID, Name: "renamed.md", OperationID: uuid.NewString()}}))
	event = awaitAutoCommitEvent(t, events)
	if event.Outcome.Status != "committed" || event.Path != renamed.Node.Path {
		t.Fatalf("rename auto-commit: %+v", event)
	}
	if !gitTreeHas(t, root, "Цель/renamed.md") || gitTreeHas(t, root, "Цель/note.md") {
		t.Fatal("rename was not committed")
	}

	undone := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	event = awaitAutoCommitEvent(t, events)
	if event.Outcome.Status != "committed" || event.Path != undone.Path {
		t.Fatalf("undo auto-commit: %+v", event)
	}
	if !gitTreeHas(t, root, "Цель/note.md") || gitTreeHas(t, root, "Цель/renamed.md") {
		t.Fatal("undo was not committed")
	}
}

func TestAutoCommitAllQueuesOperations(t *testing.T) {
	root := t.TempDir()
	a, opened, _, events := openAllAutoCommit(t, root, false, nil)
	ref := SessionRef{opened.SessionID}
	hooks := filepath.Join(root, ".git", "atlas-test-hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, hooks, "pre-commit", "#!/bin/sh\n: > .git/hook-started\nwhile test ! -f .git/hook-release; do sleep 0.1; done\n")
	require(t, a.CreateNote(CreateRequest{ref, vault.CreateInput{ParentID: opened.RootID, Name: "one", OperationID: uuid.NewString()}}))
	limit := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, ".git", "hook-started")); err == nil {
			break
		}
		if time.Now().After(limit) {
			t.Fatal("auto-commit hook did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	require(t, a.CreateNote(CreateRequest{ref, vault.CreateInput{ParentID: opened.RootID, Name: "two", OperationID: uuid.NewString()}}))
	writeGitFixture(t, root, filepath.Join(".git", "hook-release"), "")
	first, second := awaitAutoCommitEvent(t, events), awaitAutoCommitEvent(t, events)
	if first.Outcome.Status != "committed" || second.Outcome.Status != "committed" || first.Outcome.OID == second.Outcome.OID {
		t.Fatalf("queued commits: first=%+v second=%+v", first, second)
	}
	if !gitTreeHas(t, root, "one.md") || !gitTreeHas(t, root, "two.md") || testGit(t, root, "rev-list", "--count", "HEAD") != "2" {
		t.Fatal("queued operations were not committed separately")
	}
}

func TestSaveAutoCommitAllReceipt(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	a, opened, _, events := openAllAutoCommit(t, root, false, nil)
	ref := SessionRef{opened.SessionID}
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: opened.RootID, Limit: 20}))
	if len(page.Items) != 1 || page.Items[0].Path != "note.md" {
		t.Fatalf("fixture listing: %+v", page.Items)
	}
	doc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: page.Items[0].ID}))
	req := SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: page.Items[0].ID, ExpectedRevision: doc.Revision, Text: "saved\n", OperationID: uuid.NewString(), EditSeq: 1,
	}}
	receipt := require(t, a.SaveFile(req))
	if receipt.AutoCommit == nil || receipt.AutoCommit.Status != "pending" {
		t.Fatalf("save receipt: %+v", receipt)
	}
	committed := awaitAutoCommit(t, a, req)
	event := awaitAutoCommitEvent(t, events)
	if committed.Status != "committed" || event.Outcome.Status != "committed" || event.Outcome.OID != committed.OID {
		t.Fatalf("save auto-commit: %+v event=%+v", committed, event)
	}
	if testGit(t, root, "show", "HEAD:note.md") != "saved" {
		t.Fatal("saved content was not committed")
	}
}

func TestAutoCommitAllAssistantGenerate(t *testing.T) {
	root := fixture(t)
	var calls atomic.Int32
	a, opened, _, events := openAllAutoCommit(t, root, true, func(a *App) {
		editTransport(a, "# ADR-test\n\nРешение.", &calls)
	})
	ref := SessionRef{opened.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	plan := require(t, a.PrepareQuestion(QuestionRequest{
		SessionRef: ref, Question: "pfin-events", Scope: "vault", Mode: assistant.ModeGenerate, DocType: "adr",
	}))
	started := require(t, a.Send(planRequest(ref, plan)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Draft == nil || answer.Draft.Document == nil {
		t.Fatalf("generate draft: %+v", answer)
	}
	created := require(t, a.ConfirmGenerate(GenerateConfirmRequest{
		SessionRef: ref, RequestID: started.RequestID, ParentID: opened.RootID, Name: "ADR-test",
	}))
	event := awaitAutoCommitEvent(t, events)
	if event.Outcome.Status != "committed" || event.Path != created.Node.Path {
		t.Fatalf("generate auto-commit: %+v", event)
	}
	tree := testGit(t, root, "ls-tree", "-r", "--name-only", "HEAD")
	if tree != created.Node.Path {
		t.Fatalf("generated commit included unrelated files: %q", tree)
	}
	if got := testGit(t, root, "show", "HEAD:"+created.Node.Path); got != answer.Draft.Document.Text {
		t.Fatalf("generated content mismatch: %q", got)
	}
	if !strings.HasPrefix(testGit(t, root, "log", "-1", "--format=%s"), created.Node.Path+" - ") {
		t.Fatal("generated commit message mismatch")
	}
}
