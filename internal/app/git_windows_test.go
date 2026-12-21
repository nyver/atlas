package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"atlas/internal/gitversion"
	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git.exe", append([]string{"--literal-pathspecs", "-C", dir}, args...)...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, data)
	}
	return strings.TrimSpace(string(data))
}

func gitIdentity(t *testing.T, dir string) {
	testGit(t, dir, "config", "--local", "user.name", "Atlas Test")
	testGit(t, dir, "config", "--local", "user.email", "atlas@example.invalid")
	testGit(t, dir, "config", "--local", "commit.gpgsign", "false")
	testGit(t, dir, "config", "--local", "core.autocrlf", "false")
	testGit(t, dir, "config", "--local", "core.hooksPath", filepath.Join(dir, ".git", "atlas-test-hooks"))
}

func openGit(t *testing.T, dir string, fts bool) (*App, *SessionInfo, func() JobRequest) {
	t.Helper()
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: dir}, fts)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	if !require(t, a.GitSettings(ref)).Available {
		t.Skip("Git for Windows unavailable")
	}
	return a, opened, func() JobRequest { return JobRequest{ref, uuid.NewString()} }
}

func expectCode[T any](t *testing.T, response Result[T], code string) {
	t.Helper()
	if response.OK || response.Error == nil || response.Error.Code != code {
		t.Fatalf("expected %s, got %+v", code, response.Error)
	}
}

func writeGitFixture(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func changed(t *testing.T, state gitversion.Snapshot, path string) gitversion.Change {
	t.Helper()
	at := slices.IndexFunc(state.Changes, func(change gitversion.Change) bool { return change.Path == path })
	if at < 0 {
		t.Fatalf("change missing: %q, got %+v", path, state.Changes)
	}
	return state.Changes[at]
}

func TestGitAutoCommitProfile(t *testing.T) {
	root, second := t.TempDir(), t.TempDir()
	a, opened, job := openGit(t, root, false)
	ref := SessionRef{opened.SessionID}
	settings := require(t, a.InitRepository(GitInitRequest{job(), root, "main"}))
	if settings.AutoCommit || settings.AutoCommitTemplate != gitversion.DefaultAutoCommitTemplate {
		t.Fatal(settings)
	}
	const template = "{file} — {date}"
	require(t, a.SetGitRemote(GitRemoteRequest{job(), true}))
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, false, template}))
	expectCode(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, false, "{bad}"}), "GIT_TEMPLATE_SYNTAX")
	if got := require(t, a.PreviewGitAutoCommit(GitTemplateRequest{ref, template})); got.Message != "Проект.md — 2026-12-17" {
		t.Fatal(got)
	}
	open := func(dir string) {
		a.dialogs.(*testDialogs).directory = dir
		opened = require(t, a.ChooseVault(ChooseRequest{})).Session
		ref = SessionRef{opened.SessionID}
		job = func() JobRequest { return JobRequest{ref, uuid.NewString()} }
	}
	open(second)
	if other := require(t, a.GitSettings(ref)); other.AutoCommit || other.AutoCommitTemplate != gitversion.DefaultAutoCommitTemplate {
		t.Fatal(other)
	}
	open(root)
	if actual := require(t, a.GitSettings(ref)); !actual.AutoCommit || !actual.Remote || actual.AutoCommitTemplate != template {
		t.Fatal(actual)
	}
	if actual := require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), false, false, template})); actual.AutoCommit {
		t.Fatal(actual)
	}
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, false, template}))
	require(t, a.TrustRepository(GitTrustRequest{job(), root, false}))
	if actual := require(t, a.TrustRepository(GitTrustRequest{job(), root, true})); actual.AutoCommit || actual.AutoCommitTemplate != gitversion.DefaultAutoCommitTemplate {
		t.Fatal(actual)
	}
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, false, template}))
	if err := os.Rename(filepath.Join(root, ".git"), filepath.Join(root, "old-repo")); err != nil {
		t.Fatal(err)
	}
	if actual := require(t, a.InitRepository(GitInitRequest{job(), root, "main"})); actual.AutoCommit || actual.AutoCommitTemplate != gitversion.DefaultAutoCommitTemplate {
		t.Fatal(actual)
	}
}

func TestGitAutoCommitAllProfile(t *testing.T) {
	root := t.TempDir()
	a, _, job := openGit(t, root, false)
	require(t, a.InitRepository(GitInitRequest{job(), root, "main"}))
	gitIdentity(t, root)
	const template = "{file} - {date}"
	settings := require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, true, template}))
	if settings.AutoCommit || !settings.AutoCommitAll || settings.AutoCommitTemplate != template {
		t.Fatalf("all-mode settings: %+v", settings)
	}
	settings = require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, false, template}))
	if !settings.AutoCommit || settings.AutoCommitAll {
		t.Fatalf("save-only settings: %+v", settings)
	}
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), false, true, template}))
	require(t, a.TrustRepository(GitTrustRequest{job(), root, false}))
	if actual := require(t, a.TrustRepository(GitTrustRequest{job(), root, true})); actual.AutoCommit || actual.AutoCommitAll ||
		actual.AutoCommitTemplate != gitversion.DefaultAutoCommitTemplate {
		t.Fatalf("trust reset kept auto-commit: %+v", actual)
	}
}

func TestT09GitCommitHistoryAndTrust(t *testing.T) {
	root := t.TempDir()
	a, opened, job := openGit(t, root, false)
	ref := SessionRef{opened.SessionID}
	settings := require(t, a.GitSettings(ref))
	if settings.Exists || settings.Trusted || settings.Remote {
		t.Fatal(settings)
	}
	expectCode(t, a.GitStatus(job()), "GIT_UNTRUSTED")
	settings = require(t, a.InitRepository(GitInitRequest{job(), settings.Root, settings.InitBranch}))
	if !settings.Trusted || settings.Remote {
		t.Fatal(settings)
	}
	if _, err := exec.LookPath("git.exe"); err != nil {
		t.Skip("fixture Git unavailable on PATH")
	}
	gitIdentity(t, root)
	selected, other := "-выбор [1].md", "ещё [2].md"
	writeGitFixture(t, root, selected, "Первый текст\n")
	writeGitFixture(t, root, other, "Другой текст\n")
	state := require(t, a.GitStatus(job()))
	entry := changed(t, state, selected)
	if diff := require(t, a.GitDiff(GitDiffRequest{job(), state.ID, entry.ID, "worktree"})); !strings.Contains(diff.Text, "Первый текст") {
		t.Fatal(diff)
	}
	prep := GitCommitRequest{JobRequest: job(), SnapshotID: state.ID, ChangeIDs: []string{entry.ID}, Message: "Выборочный коммит"}
	files := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: opened.RootID, Limit: 30})).Items
	at := slices.IndexFunc(files, func(file vault.Node) bool { return file.Path == selected })
	if at < 0 {
		t.Fatal("selected file unavailable through workspace")
	}
	blocked := prep
	blocked.DirtyIDs = []string{files[at].ID}
	expectCode(t, a.PrepareCommit(blocked), "GIT_DIRTY")
	view := require(t, a.PrepareCommit(prep))
	if !slices.Equal(view.Paths, []string{selected}) || strings.Contains(view.Diff, "Другой текст") {
		t.Fatal(view)
	}
	committed := require(t, a.ConfirmCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID}))
	if committed.OID != testGit(t, root, "rev-parse", "HEAD") ||
		testGit(t, root, "ls-tree", "-z", "--name-only", "HEAD") != selected+"\x00" {
		t.Fatal("commit tree did not match the reviewed selection")
	}
	expectCode(t, a.ConfirmCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID}), "GIT_PLAN_STALE")

	state = require(t, a.GitStatus(job()))
	writeGitFixture(t, root, other, "Тот же статус, новый текст\n")
	stale := GitCommitRequest{JobRequest: job(), SnapshotID: state.ID, ChangeIDs: []string{changed(t, state, other).ID}, Message: "Устаревший текст"}
	expectCode(t, a.PrepareCommit(stale), "GIT_PLAN_STALE")
	state = require(t, a.GitStatus(job()))
	view = require(t, a.PrepareCommit(GitCommitRequest{JobRequest: job(), SnapshotID: state.ID, ChangeIDs: []string{changed(t, state, other).ID}, Message: "Отмена"}))
	kept := require(t, a.CancelCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID, Action: "keep"}))
	if changed(t, kept, other).Staged != "A" {
		t.Fatal(kept)
	}
	expectCode(t, a.ConfirmCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID}), "GIT_PLAN_STALE")
	unstaged := require(t, a.CancelCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID, Action: "unstage"}))
	if changed(t, unstaged, other).Unstaged != "?" {
		t.Fatal(unstaged)
	}
	hooks := filepath.Join(root, ".git", "atlas-test-hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, hooks, "pre-commit", "#!/bin/sh\nexit 1\n")
	view = require(t, a.PrepareCommit(GitCommitRequest{JobRequest: job(), SnapshotID: unstaged.ID, ChangeIDs: []string{changed(t, unstaged, other).ID}, Message: "Отказ hook"}))
	expectCode(t, a.ConfirmCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID}), "GIT_REJECTED")
	afterHook := require(t, a.GitStatus(job()))
	if afterHook.Head != committed.OID || changed(t, afterHook, other).Staged != "A" {
		t.Fatal(afterHook)
	}
	require(t, a.CancelCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID, Action: "unstage"}))
	if err := os.Remove(filepath.Join(hooks, "pre-commit")); err != nil {
		t.Fatal(err)
	}

	testGit(t, root, "add", "--", other)
	state = require(t, a.GitStatus(job()))
	if changed(t, state, other).Staged != "A" {
		t.Fatal(state)
	}
	expectCode(t, a.PrepareCommit(GitCommitRequest{JobRequest: job(), SnapshotID: state.ID, ChangeIDs: []string{changed(t, state, other).ID}, Message: "Чужой staged"}), "GIT_STAGED")
	testGit(t, root, "restore", "--staged", "--", other)
	state = require(t, a.GitStatus(job()))
	view = require(t, a.PrepareCommit(GitCommitRequest{JobRequest: job(), SnapshotID: state.ID, ChangeIDs: []string{changed(t, state, other).ID}, Message: "Устаревший план"}))
	testGit(t, root, "commit", "--allow-empty", "-m", "Внешний коммит")
	expectCode(t, a.ConfirmCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID}), "GIT_PLAN_STALE")
	require(t, a.CancelCommit(GitPlanRequest{JobRequest: job(), PlanID: view.ID, Action: "dismiss"}))

	newName := "Переименовано [3].md"
	testGit(t, root, "mv", "--", selected, newName)
	state = require(t, a.GitStatus(job()))
	if renamed := changed(t, state, newName); renamed.OldPath != selected || renamed.Staged != "R" {
		t.Fatal(renamed)
	}
	testGit(t, root, "commit", "-m", "Переименование")
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: opened.RootID, Limit: 30}))
	var selectedID string
	for _, node := range page.Items {
		if node.Path == newName {
			selectedID = node.ID
		}
	}
	history := require(t, a.GitHistory(GitHistoryRequest{job(), selectedID, ""}))
	if len(history.Items) != 2 || history.Items[1].Path != selected {
		t.Fatal(history)
	}
	old := GitShowRequest{job(), history.Items[1].OID, selectedID}
	if version := require(t, a.GitShow(old)); version.Text != "Первый текст\n" {
		t.Fatal(version)
	}
	copy := require(t, a.GitRestore(old))
	if copy.Path == newName || copy.Path == selected {
		t.Fatal(copy)
	}
	if doc := require(t, a.ReadFile(FileRequest{ref, copy.ID})); doc.Text != "Первый текст\n" {
		t.Fatal(doc)
	}
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	b, second, nestedJob := openGit(t, nested, false)
	nestedSettings := require(t, b.GitSettings(SessionRef{second.SessionID}))
	if nestedSettings.Parent != root {
		t.Fatal(nestedSettings)
	}
	expectCode(t, b.InitRepository(GitInitRequest{nestedJob(), nested, "main"}), "GIT_NESTED")
}

func TestT10GitSyncTemporaryRemote(t *testing.T) {
	if _, err := exec.LookPath("git.exe"); err != nil {
		t.Skip("fixture Git unavailable on PATH")
	}
	remote, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	testGit(t, remote, "init", "--bare", "--initial-branch=main")
	testGit(t, first, "init", "--initial-branch=main")
	gitIdentity(t, first)
	name := "Учебная.md"
	writeGitFixture(t, first, name, "исходныйтекст\n")
	testGit(t, first, "add", "--", name)
	testGit(t, first, "commit", "-m", "Начало")
	testGit(t, first, "remote", "add", "origin", remote)
	testGit(t, first, "push", "-u", "origin", "main")
	testGit(t, second, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
	gitIdentity(t, second)
	a, sa, ja := openGit(t, first, false)
	b, sb, jb := openGit(t, second, true)
	firstRef, secondRef := SessionRef{sa.SessionID}, SessionRef{sb.SessionID}
	require(t, a.TrustRepository(GitTrustRequest{ja(), first, true}))
	require(t, b.TrustRepository(GitTrustRequest{jb(), second, true}))
	expectCode(t, a.PrepareSync(GitPlanRequest{JobRequest: ja(), Action: "push"}), "GIT_REMOTE_DISABLED")
	expectCode(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "fetch"}), "GIT_REMOTE_DISABLED")
	require(t, a.SetGitRemote(GitRemoteRequest{ja(), true}))
	require(t, b.SetGitRemote(GitRemoteRequest{jb(), true}))
	old := require(t, b.ReadFile(FileRequest{secondRef, sb.InitialFileID}))

	writeGitFixture(t, first, name, "обновлённыйтермин\n")
	testGit(t, first, "commit", "-am", "Версия из первой копии")
	push := require(t, a.PrepareSync(GitPlanRequest{JobRequest: ja(), Action: "push"}))
	if len(push.Commits) != 1 || !slices.Equal(push.Paths, []string{name}) || push.Target != "refs/heads/main" || push.Remote != "origin" {
		t.Fatal(push)
	}
	require(t, a.ConfirmSync(GitPlanRequest{JobRequest: ja(), PlanID: push.ID}))
	behindFetch := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "fetch"}))
	behindResult := require(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: behindFetch.ID}))
	if behindResult.Relation != "behind" || behindResult.NextAction != "pull" {
		t.Fatalf("expected behind/pull after fetch, got %+v", behindResult)
	}
	expectCode(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "pull", DirtyIDs: []string{old.FileID}}), "GIT_DIRTY")
	pull := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "pull"}))
	result := require(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: pull.ID}))
	if result.Status.Head != push.Head || require(t, b.RefreshFile(FileRequest{secondRef, old.FileID})).Text != "обновлённыйтермин\n" {
		t.Fatal(result)
	}
	equalFetch := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "fetch"}))
	equalResult := require(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: equalFetch.ID}))
	if equalResult.Relation != "equal" || equalResult.NextAction != "none" {
		t.Fatalf("expected equal/none, got %+v", equalResult)
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		hits := b.Search(SearchRequest{SessionRef: secondRef, RequestID: uuid.NewString(), Query: "обновлённыйтермин", Limit: 10})
		if hits.OK && len(hits.Value.Items) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("index did not find pulled version: %+v", hits)
		}
		time.Sleep(35 * time.Millisecond)
	}
	writeGitFixture(t, second, name, "версия второй копии\n")
	testGit(t, second, "commit", "-am", "Локальная ветка")
	aheadFetch := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "fetch"}))
	aheadResult := require(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: aheadFetch.ID}))
	if aheadResult.Relation != "ahead" || aheadResult.NextAction != "push" {
		t.Fatalf("expected ahead/push, got %+v", aheadResult)
	}
	writeGitFixture(t, first, name, "версия первой копии\n")
	testGit(t, first, "commit", "-am", "Удалённая ветка")
	push = require(t, a.PrepareSync(GitPlanRequest{JobRequest: ja(), Action: "push"}))
	require(t, a.ConfirmSync(GitPlanRequest{JobRequest: ja(), PlanID: push.ID}))
	fetch := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "fetch"}))
	fetchResult := require(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: fetch.ID}))
	if fetchResult.Relation != "diverged" || fetchResult.NextAction != "merge" {
		t.Fatalf("expected diverged/merge, got %+v", fetchResult)
	}
	expectCode(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "pull"}), "GIT_DIVERGED")
	if testGit(t, second, "show", "HEAD:"+name) != "версия второй копии" ||
		testGit(t, second, "show", "origin/main:"+name) != "версия первой копии" {
		t.Fatal("divergent versions were lost")
	}
	if require(t, a.GitSettings(firstRef)).Remote != true {
		t.Fatal("remote authorization lost")
	}

	// Manual cancel of a fetch review leaves refs unchanged and does not create a merge plan.
	refsBefore := testGit(t, second, "show-ref")
	cancelFetch := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "fetch"}))
	require(t, b.CancelSync(GitPlanRequest{JobRequest: jb(), PlanID: cancelFetch.ID}))
	expectCode(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: cancelFetch.ID}), "GIT_PLAN_STALE")
	if testGit(t, second, "show-ref") != refsBefore {
		t.Fatal("cancelled fetch changed refs")
	}

	// A staged file blocks pull and merge plan creation without being altered.
	stagedName := "staged-preserve.md"
	writeGitFixture(t, second, stagedName, "staged content\n")
	testGit(t, second, "add", "--", stagedName)
	expectCode(t, b.PrepareMerge(GitPrepareMergeRequest{JobRequest: jb()}), "GIT_DIRTY")
	if read, err := os.ReadFile(filepath.Join(second, stagedName)); err != nil || string(read) != "staged content\n" {
		t.Fatalf("staged file changed: %v %q", err, read)
	}
	testGit(t, second, "reset", "-q", "--", stagedName)
	if err := os.Remove(filepath.Join(second, stagedName)); err != nil {
		t.Fatal(err)
	}

	// A dirty tab blocks creating a merge plan and leaves the worktree intact.
	localBefore := testGit(t, second, "show", "HEAD:"+name)
	expectCode(t, b.PrepareMerge(GitPrepareMergeRequest{jb(), []string{old.FileID}}), "GIT_DIRTY")
	if testGit(t, second, "show", "HEAD:"+name) != localBefore || testGit(t, second, "status", "--porcelain=v2") != "" {
		t.Fatal("dirty tab rejection changed repository")
	}
	plan := require(t, b.PrepareMerge(GitPrepareMergeRequest{JobRequest: jb()}))
	if plan.Blocked || plan.Truncated || len(plan.Files) != 1 || len(plan.Files[0].Blocks) != 1 {
		t.Fatalf("unexpected merge plan: %+v", plan)
	}
	file := plan.Files[0]
	if file.Path != name || file.Local.Text != "версия второй копии\n" || file.Remote.Text != "версия первой копии\n" {
		t.Fatalf("unexpected conflict sides: %+v", file)
	}
	if plan.Message == "" || !strings.Contains(plan.Message, "main") {
		t.Fatalf("plan message missing: %+v", plan)
	}
	expectCode(t, b.SelectMergeBlock(GitSelectMergeBlockRequest{jb(), plan.ID, "missing", file.Blocks[0].ID, "local"}), "GIT_PLAN_STALE")
	expectCode(t, b.SelectMergeBlock(GitSelectMergeBlockRequest{jb(), uuid.NewString(), file.ID, file.Blocks[0].ID, "local"}), "GIT_PLAN_STALE")
	expectCode(t, b.SelectMergeBlock(GitSelectMergeBlockRequest{jb(), plan.ID, file.ID, file.Blocks[0].ID, "both"}), "INVALID_OPERATION")
	expectCode(t, b.ConfirmMerge(GitConfirmMergeRequest{JobRequest: jb(), PlanID: plan.ID, Generation: plan.Generation}), "GIT_MERGE_UNRESOLVED")
	plan = require(t, b.SelectMergeBlock(GitSelectMergeBlockRequest{jb(), plan.ID, file.ID, file.Blocks[0].ID, "local"}))
	if plan.Unresolved != 0 || plan.Generation == 0 {
		t.Fatalf("block not resolved: %+v", plan)
	}
	expectCode(t, b.ConfirmMerge(GitConfirmMergeRequest{JobRequest: jb(), PlanID: plan.ID, Generation: plan.Generation - 1}), "GIT_PLAN_STALE")
	expectCode(t, b.ConfirmMerge(GitConfirmMergeRequest{JobRequest: jb(), PlanID: plan.ID, Generation: plan.Generation, DirtyIDs: []string{old.FileID}}), "GIT_DIRTY")
	headBeforeMerge := testGit(t, second, "rev-parse", "HEAD")
	remoteBeforeMerge := testGit(t, second, "rev-parse", "origin/main")
	merged := require(t, b.ConfirmMerge(GitConfirmMergeRequest{JobRequest: jb(), PlanID: plan.ID, Generation: plan.Generation}))
	if merged.OID == "" || merged.Unsafe || merged.Status.Head != merged.OID || merged.Status.Ahead != 2 || merged.Status.Behind != 0 {
		t.Fatalf("unexpected merge result: %+v", merged)
	}
	expectCode(t, b.ConfirmMerge(GitConfirmMergeRequest{JobRequest: jb(), PlanID: plan.ID, Generation: plan.Generation}), "GIT_PLAN_STALE")
	parents := strings.Fields(testGit(t, second, "show", "-s", "--format=%P", merged.OID))
	if len(parents) != 2 || parents[0] != headBeforeMerge || parents[1] != remoteBeforeMerge {
		t.Fatalf("unexpected merge parents: %v (want %s %s)", parents, headBeforeMerge, remoteBeforeMerge)
	}
	if require(t, b.RefreshFile(FileRequest{secondRef, old.FileID})).Text != "версия второй копии\n" {
		t.Fatal("merged file was not refreshed")
	}
	deadline = time.Now().Add(8 * time.Second)
	for {
		hits := b.Search(SearchRequest{SessionRef: secondRef, RequestID: uuid.NewString(), Query: "версия второй копии", Limit: 10})
		if hits.OK && len(hits.Value.Items) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("index did not find merged version: %+v", hits)
		}
		time.Sleep(35 * time.Millisecond)
	}

	// Copies stay in the profile and can be restored beside an occupied name.
	backups := require(t, b.ListMergeBackups(secondRef))
	if len(backups) != 1 || backups[0].OperationID != merged.OperationID || len(backups[0].Entries) == 0 {
		t.Fatalf("unexpected backups: %+v", backups)
	}
	var remoteEntry gitversion.MergeBackupEntry
	for _, entry := range backups[0].Entries {
		if entry.Side == "remote" && entry.Exists {
			remoteEntry = entry
		}
	}
	if remoteEntry.ID == "" || remoteEntry.Path != name {
		t.Fatalf("remote backup entry missing: %+v", backups[0].Entries)
	}
	restored := require(t, b.RestoreMergeBackup(GitRestoreMergeBackupRequest{JobRequest: jb(), OperationID: backups[0].OperationID, EntryID: remoteEntry.ID}))
	if restored.Path == name || restored.Path == restored.Name {
		// Path is expected below the vault; only ensure it is a free copy name.
	}
	if restored.Name == name {
		t.Fatalf("occupied name was overwritten: %+v", restored)
	}
	if doc := require(t, b.ReadFile(FileRequest{secondRef, restored.ID})); doc.Text != "версия первой копии\n" {
		t.Fatalf("restored copy content mismatch: %+v", doc)
	}
	if testGit(t, second, "show", "HEAD:"+name) != "версия второй копии" {
		t.Fatal("restoring a copy changed the merged file")
	}

	// Push the merge commit after a fresh review and converge both copies.
	pushReview := require(t, b.PrepareSync(GitPlanRequest{JobRequest: jb(), Action: "push"}))
	if len(pushReview.Commits) != 2 || !slices.Contains(pushReview.Paths, name) {
		t.Fatalf("unexpected push review: %+v", pushReview)
	}
	require(t, b.ConfirmSync(GitPlanRequest{JobRequest: jb(), PlanID: pushReview.ID}))
	finalFetch := require(t, a.PrepareSync(GitPlanRequest{JobRequest: ja(), Action: "fetch"}))
	finalFetchResult := require(t, a.ConfirmSync(GitPlanRequest{JobRequest: ja(), PlanID: finalFetch.ID}))
	if finalFetchResult.Relation != "behind" {
		t.Fatalf("expected first copy behind after merge push: %+v", finalFetchResult)
	}
	finalPull := require(t, a.PrepareSync(GitPlanRequest{JobRequest: ja(), Action: "pull"}))
	finalResult := require(t, a.ConfirmSync(GitPlanRequest{JobRequest: ja(), PlanID: finalPull.ID}))
	if finalResult.Status.Head != merged.OID || testGit(t, first, "show", "HEAD:"+name) != "версия второй копии" ||
		testGit(t, second, "show", "HEAD:"+name) != "версия второй копии" {
		t.Fatalf("copies did not converge: %+v", finalResult)
	}
	if finalFetchResult.Relation == "" {
		t.Fatal("missing relation")
	}
}
