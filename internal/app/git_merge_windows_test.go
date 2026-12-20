//go:build windows

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/gitversion"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func TestGitAutoCommitBatchBlocksPull(t *testing.T) {
	remote, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	testGit(t, remote, "init", "--bare", "--initial-branch=main")
	testGit(t, first, "init", "--initial-branch=main")
	gitIdentity(t, first)
	writeGitFixture(t, first, "note.md", "initial\n")
	testGit(t, first, "add", "--", "note.md")
	testGit(t, first, "commit", "-m", "base")
	testGit(t, first, "remote", "add", "origin", remote)
	testGit(t, first, "push", "-u", "origin", "main")
	testGit(t, second, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
	gitIdentity(t, second)

	// Remote moves ahead.
	writeGitFixture(t, first, "note.md", "remote update\n")
	testGit(t, first, "commit", "-am", "remote")
	testGit(t, first, "push", "origin", "main")

	b, sb, jb := openGit(t, second, false)
	ref := SessionRef{sb.SessionID}
	require(t, b.TrustRepository(GitTrustRequest{jb(), second, true}))
	require(t, b.SetGitRemote(GitRemoteRequest{jb(), true}))
	require(t, b.SetGitAutoCommit(GitAutoCommitRequest{jb(), true, false, "{file} - {date}"}))
	setAutoCommitWindow(t, b, 30*time.Second)

	prep := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "fetch"}))
	require(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: prep.ID}))

	doc := require(t, b.ReadFile(FileRequest{ref, sb.InitialFileID}))
	req := SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: doc.FileID, ExpectedRevision: doc.Revision, Text: "auto saved local\n",
		EditSeq: 1, OperationID: uuid.NewString(),
	}, Auto: true}
	receipt := require(t, b.SaveFile(req))
	if receipt.AutoCommit == nil || receipt.AutoCommit.Status != "pending" {
		t.Fatalf("expected pending batch: %+v", receipt)
	}
	batch := require(t, b.AutoCommitBatch(ref))
	if !batch.Pending || len(batch.Paths) != 1 || batch.Paths[0] != "note.md" {
		t.Fatalf("unexpected batch: %+v", batch)
	}
	// While the batch is pending, pull is blocked by dirty state and nothing is lost.
	expectCode(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "pull"}), "GIT_DIRTY")
	if got := require(t, b.RefreshFile(FileRequest{ref, doc.FileID})); got.Text != "auto saved local\n" {
		t.Fatalf("saved text lost while pull blocked: %q", got.Text)
	}
	flushed := require(t, b.FlushAutoCommitBatch(ref))
	if flushed.Pending || flushed.OperationID != req.OperationID {
		t.Fatalf("flush result: %+v", flushed)
	}
	committed := awaitAutoCommit(t, b, req)
	if committed.Status != "committed" || committed.OID == "" {
		t.Fatalf("batch auto-commit: %+v", committed)
	}
	// The local commit now diverges from upstream; the worktree is clean and pull is blocked by divergence.
	status := require(t, b.GitStatus(jb()))
	if len(status.Changes) != 0 || status.Ahead != 1 || status.Behind != 1 {
		t.Fatalf("unexpected status after batch: %+v", status)
	}
	expectCode(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "pull"}), "GIT_DIVERGED")
	plan := require(t, b.PrepareMerge(GitPrepareMergeRequest{JobRequest: jb()}))
	if plan.Blocked || len(plan.Files) != 1 || len(plan.Files[0].Blocks) != 1 {
		t.Fatalf("expected single conflict with batch commit: %+v", plan)
	}
	require(t, b.CancelMerge(GitPlanRequest{JobRequest: jb(), PlanID: plan.ID}))
}

func TestGitMergeBackupRestoreProfileAndSessionIsolation(t *testing.T) {
	remote, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	testGit(t, remote, "init", "--bare", "--initial-branch=main")
	testGit(t, first, "init", "--initial-branch=main")
	gitIdentity(t, first)
	if err := os.MkdirAll(filepath.Join(first, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, filepath.Join(first, "sub"), "note.md", "base\n")
	testGit(t, first, "add", "--", "sub/note.md")
	testGit(t, first, "commit", "-m", "base")
	testGit(t, first, "remote", "add", "origin", remote)
	testGit(t, first, "push", "-u", "origin", "main")
	testGit(t, second, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
	gitIdentity(t, second)

	// Remote deletes the only file in sub/.
	testGit(t, first, "rm", "--", "sub/note.md")
	testGit(t, first, "commit", "-m", "remote delete")
	testGit(t, first, "push", "origin", "main")
	// Local modifies it.
	if err := os.MkdirAll(filepath.Join(second, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, filepath.Join(second, "sub"), "note.md", "local modified\n")
	testGit(t, second, "commit", "-am", "local modify")

	b, sb, jb := openGit(t, second, false)
	ref := SessionRef{sb.SessionID}
	require(t, b.TrustRepository(GitTrustRequest{jb(), second, true}))
	require(t, b.SetGitRemote(GitRemoteRequest{jb(), true}))
	fetch := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "fetch"}))
	fetched := require(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: fetch.ID}))
	if fetched.Relation != "diverged" {
		t.Fatalf("expected divergence: %+v", fetched)
	}
	plan := require(t, b.PrepareMerge(GitPrepareMergeRequest{JobRequest: jb()}))
	var file gitversion.MergeFile
	for _, candidate := range plan.Files {
		if candidate.Path == "sub/note.md" {
			file = candidate
		}
	}
	if file.ID == "" || len(file.Blocks) != 1 || file.Status != "modify-delete" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	plan = require(t, b.SelectMergeBlock(GitSelectMergeBlockRequest{jb(), plan.ID, file.ID, file.Blocks[0].ID, "remote"}))
	merged := require(t, b.ConfirmMerge(GitConfirmMergeRequest{JobRequest: jb(), PlanID: plan.ID, Generation: plan.Generation}))
	if merged.OID == "" {
		t.Fatalf("merge failed: %+v", merged)
	}
	if _, err := os.Stat(filepath.Join(second, "sub", "note.md")); !os.IsNotExist(err) {
		t.Fatalf("deleted result should remove file: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(second, "sub")); err != nil {
		t.Fatal(err)
	}

	backups := require(t, b.ListMergeBackups(ref))
	if len(backups) != 1 {
		t.Fatalf("backups: %+v", backups)
	}
	var localEntry gitversion.MergeBackupEntry
	for _, entry := range backups[0].Entries {
		if entry.Side == "local" && entry.Exists {
			localEntry = entry
		}
	}
	if localEntry.ID == "" || localEntry.Path != "sub/note.md" {
		t.Fatalf("local backup missing: %+v", backups[0].Entries)
	}
	// Original parent folder is gone: default restore fails without overwriting anything.
	expectCode(t, b.RestoreMergeBackup(GitRestoreMergeBackupRequest{JobRequest: jb(), OperationID: backups[0].OperationID, EntryID: localEntry.ID}), "FILE_MISSING")
	// Choosing an existing vault folder (root) restores the copy under a free name.
	restored := require(t, b.RestoreMergeBackup(GitRestoreMergeBackupRequest{
		JobRequest: jb(), OperationID: backups[0].OperationID, EntryID: localEntry.ID, DirID: sb.RootID,
	}))
	if restored.Name == "note.md" || strings.Contains(restored.Path, "/") {
		t.Fatalf("unexpected restored path: %+v", restored)
	}
	if doc := require(t, b.ReadFile(FileRequest{ref, restored.ID})); doc.Text != "local modified\n" {
		t.Fatalf("restored bytes mismatch: %+v", doc)
	}

	// A late request after closing the session is ignored.
	require(t, b.CloseVault(ref))
	expectCode(t, b.PrepareMerge(GitPrepareMergeRequest{JobRequest: jb()}), "SESSION_CLOSED")
	expectCode(t, b.MergeRecovery(jb()), "SESSION_CLOSED")
	expectCode(t, b.SelectMergeBlock(GitSelectMergeBlockRequest{jb(), plan.ID, file.ID, file.Blocks[0].ID, "local"}), "SESSION_CLOSED")

	// Profile cleanup preview warns about stored merge copies and cleanup removes them.
	recents := require(t, b.RecentProfiles())
	var vaultID, name string
	for _, recent := range recents {
		if recent.VaultID == sb.VaultID {
			vaultID, name = recent.VaultID, recent.Name
		}
	}
	if vaultID == "" {
		t.Fatalf("profile missing from recents: %+v", recents)
	}
	preview := require(t, b.PreviewForget(RecentRequest{VaultID: vaultID}))
	if preview.GitMergeCopies != 1 || preview.Unreadable != 0 || preview.Name != name {
		t.Fatalf("cleanup preview did not report merge copies: %+v", preview)
	}
	require(t, b.CancelForget(ForgetRequest{VaultID: vaultID, ConfirmationID: preview.ConfirmationID}))
	preview = require(t, b.PreviewForget(RecentRequest{VaultID: vaultID}))
	forgotten := require(t, b.ForgetVault(ForgetRequest{VaultID: vaultID, ConfirmationID: preview.ConfirmationID}))
	if !forgotten.Complete || len(forgotten.Remaining) != 0 {
		t.Fatalf("forget failed: %+v", forgotten)
	}
	after := require(t, b.RecentProfiles())
	for _, recent := range after {
		if recent.VaultID == vaultID {
			t.Fatalf("profile remains after forget: %+v", after)
		}
	}
}

func TestGitDiagnosticsAndSafeErrors(t *testing.T) {
	remote, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	testGit(t, remote, "init", "--bare", "--initial-branch=main")
	testGit(t, first, "init", "--initial-branch=main")
	gitIdentity(t, first)
	writeGitFixture(t, first, "note.md", "base\n")
	testGit(t, first, "add", "--", "note.md")
	testGit(t, first, "commit", "-m", "base")
	testGit(t, first, "remote", "add", "origin", remote)
	testGit(t, first, "push", "-u", "origin", "main")
	testGit(t, second, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
	gitIdentity(t, second)

	a, sa, ja := openGit(t, first, false)
	ref := SessionRef{sa.SessionID}
	expectCode(t, a.DescribeSync(GitDescribeSyncRequest{JobRequest: ja(), Action: "fetch"}), "GIT_UNTRUSTED")
	require(t, a.TrustRepository(GitTrustRequest{ja(), first, true}))
	expectCode(t, a.DescribeSync(GitDescribeSyncRequest{JobRequest: ja(), Action: "fetch"}), "GIT_REMOTE_DISABLED")
	expectCode(t, a.DiagnoseSync(GitDiagnoseSyncRequest{JobRequest: ja(), Action: "fetch", Remote: "origin", Target: "refs/heads/main"}), "GIT_REMOTE_DISABLED")
	require(t, a.SetGitRemote(GitRemoteRequest{ja(), true}))
	dest := require(t, a.DescribeSync(GitDescribeSyncRequest{JobRequest: ja(), Action: "fetch"}))
	if dest.Remote != "origin" || dest.Target != "refs/heads/main" || dest.Transport != "local" || strings.Contains(dest.SafeRemote, first) {
		t.Fatalf("unexpected destination: %+v", dest)
	}
	expectCode(t, a.DiagnoseSync(GitDiagnoseSyncRequest{JobRequest: ja(), Action: "fetch", Remote: "origin", Target: "refs/heads/other"}), "GIT_PLAN_STALE")
	refsBefore := testGit(t, first, "show-ref")
	headBefore := testGit(t, first, "rev-parse", "HEAD")
	ok := require(t, a.DiagnoseSync(GitDiagnoseSyncRequest{JobRequest: ja(), Action: "fetch", Remote: dest.Remote, Target: dest.Target}))
	if !ok.Readable || ok.Category != "ok" || ok.Transport != "local" {
		t.Fatalf("unexpected diagnosis: %+v", ok)
	}
	if testGit(t, first, "show-ref") != refsBefore || testGit(t, first, "rev-parse", "HEAD") != headBefore {
		t.Fatal("diagnostics modified repository refs")
	}

	// Secret-bearing URL must never leak into DTOs.
	testGit(t, first, "remote", "set-url", "origin", "https://user:supersecret@127.0.0.1:1/private.git?token=leak")
	dest = require(t, a.DescribeSync(GitDescribeSyncRequest{JobRequest: ja(), Action: "fetch"}))
	encoded, _ := json.Marshal(dest)
	if strings.Contains(string(encoded), "supersecret") || strings.Contains(string(encoded), "token") || strings.Contains(string(encoded), "private") {
		t.Fatalf("credential leaked in destination: %s", encoded)
	}
	failed := require(t, a.DiagnoseSync(GitDiagnoseSyncRequest{JobRequest: ja(), Action: "fetch", Remote: dest.Remote, Target: dest.Target}))
	encoded, _ = json.Marshal(failed)
	if failed.Readable || failed.Category == "ok" || failed.Category == "unknown" ||
		strings.Contains(string(encoded), "supersecret") || strings.Contains(string(encoded), "token") || strings.Contains(string(encoded), "private") {
		t.Fatalf("unexpected/leaky failed diagnosis: %s", encoded)
	}
	require(t, a.SetGitRemote(GitRemoteRequest{ja(), false}))
	expectCode(t, a.DiagnoseSync(GitDiagnoseSyncRequest{JobRequest: ja(), Action: "fetch", Remote: dest.Remote, Target: dest.Target}), "GIT_REMOTE_DISABLED")

	// MergeRecovery returns none on a healthy repository; foreign operations are rejected.
	recovery := require(t, a.MergeRecovery(ja()))
	if recovery.State != "none" || recovery.Unsafe {
		t.Fatalf("unexpected recovery state: %+v", recovery)
	}
	expectCode(t, a.ResumeMerge(GitResumeMergeRequest{
		JobRequest: ja(), OperationID: uuid.NewString(), Action: "continue",
	}), "GIT_PLAN_STALE")
	expectCode(t, a.SelectMergeBlock(GitSelectMergeBlockRequest{
		JobRequest: ja(), PlanID: uuid.NewString(), FileID: "f1", BlockID: "b1", Side: "local",
	}), "GIT_PLAN_STALE")
	require(t, a.CloseVault(ref))
	expectCode(t, a.DescribeSync(GitDescribeSyncRequest{JobRequest: ja(), Action: "fetch"}), "SESSION_CLOSED")
}
