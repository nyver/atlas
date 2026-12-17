package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

func autoCommitWorkspace(t *testing.T, root string) (*App, SessionRef, func(string, string, int) SaveRequest) {
	t.Helper()
	a, opened, job := openGit(t, root, false)
	ref := SessionRef{opened.SessionID}
	settings := require(t, a.InitRepository(GitInitRequest{job(), root, "main"}))
	gitIdentity(t, root)
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, "{file} — {date}"}))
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
