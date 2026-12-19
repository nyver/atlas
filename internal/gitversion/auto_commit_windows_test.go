package gitversion

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"atlas/internal/vault"
)

func autoCommitRepo(t *testing.T) (*Repository, func(...string) string) {
	t.Helper()
	root := t.TempDir()
	w, err := vault.Open(root, "test", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := New(w, nil)
	if r.exe == "" {
		t.Skip("Git for Windows unavailable")
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), r.exe, append([]string{"--literal-pathspecs", "-C", root}, args...)...)
		cmd.Env = r.environment()
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, data)
		}
		return strings.TrimSpace(string(data))
	}
	if _, err := r.Init(t.Context(), w.RootPath, "main"); err != nil {
		t.Fatal(err)
	}
	git("config", "user.name", "Atlas Test")
	git("config", "user.email", "atlas@example.invalid")
	git("config", "commit.gpgsign", "false")
	git("config", "core.autocrlf", "false")
	git("config", "core.hooksPath", ".git/atlas-hooks")
	return r, git
}

func autoCommitFile(t *testing.T, r *Repository, name, content string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.root, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content)))
}

func TestAutoCommitSinglePath(t *testing.T) {
	r, git := autoCommitRepo(t)
	const file = "-заметка [1].md"
	autoCommitFile(t, r, ".gitignore", "ignored.md\n")
	autoCommitFile(t, r, "ignored.md", "ignored")
	autoCommitFile(t, r, "other.md", "other")
	autoCommitFile(t, r, "image.png", "attachment")
	saved := time.Date(2026, 12, 17, 14, 35, 9, 0, time.Local)
	commit := func(name, revision, template string, wantErr error) AutoCommitResult {
		t.Helper()
		got, err := r.AutoCommit(t.Context(), name, revision, template, saved)
		if !errors.Is(err, wantErr) {
			t.Fatalf("commit %q: %+v, %v; want %v", name, got, err, wantErr)
		}
		return got
	}
	first := commit(file, autoCommitFile(t, r, file, "first\n"), DefaultAutoCommitTemplate, nil)
	if first.OID != git("rev-parse", "HEAD") || git("ls-tree", "-z", "--name-only", "HEAD") != file+"\x00" ||
		git("log", "-1", "--format=%s") != "2026-12-17 14:35:09" {
		t.Fatal(first)
	}
	second := commit(file, autoCommitFile(t, r, file, "second\n"), "#{file}", nil)
	if second.OID == first.OID || git("log", "-1", "--format=%s") != "#"+file || git("show", "HEAD:"+file) != "second" {
		t.Fatal(second)
	}
	git("config", "core.autocrlf", "true")
	commit(file, autoCommitFile(t, r, file, "second\r\n"), DefaultAutoCommitTemplate, ErrAutoCommitNoChanges)
	commit("ignored.md", "", DefaultAutoCommitTemplate, ErrAutoCommitIgnored)
	if git("rev-parse", "HEAD") != second.OID || git("diff", "--cached", "--name-only") != "" {
		t.Fatal("unexpected commit or staged file")
	}
}

func TestAutoCommitRechecksState(t *testing.T) {
	r, git := autoCommitRepo(t)
	const file = "note.md"
	autoCommitFile(t, r, file, "first\n")
	git("add", "--", file)
	git("commit", "-m", "initial")
	initial := git("rev-parse", "HEAD")
	revision := autoCommitFile(t, r, file, "second\n")
	autoCommitFile(t, r, "other.md", "other")
	commit := func(want error) AutoCommitResult {
		t.Helper()
		got, err := r.AutoCommit(t.Context(), file, revision, DefaultAutoCommitTemplate, time.Now())
		if !errors.Is(err, want) {
			t.Fatalf("got %+v, %v; want %v", got, err, want)
		}
		return got
	}
	git("add", "--", "other.md")
	commit(ErrStaged)
	if git("diff", "--cached", "--name-only") != "other.md" {
		t.Fatal("staged file changed")
	}
	git("restore", "--staged", "--", "other.md")
	git("switch", "--detach", "HEAD")
	commit(ErrDetached)
	git("switch", "main")
	mergeHead := filepath.Join(r.root, ".git", "MERGE_HEAD")
	autoCommitFile(t, r, ".git/MERGE_HEAD", initial+"\n")
	commit(ErrDirty)
	if err := os.Remove(mergeHead); err != nil {
		t.Fatal(err)
	}
	blob := git("rev-parse", "HEAD:"+file)
	conflict := exec.CommandContext(t.Context(), r.exe, "-C", r.root, "update-index", "--index-info")
	conflict.Env = r.environment()
	conflict.Stdin = strings.NewReader("0 " + strings.Repeat("0", len(blob)) + "\t" + file + "\n" +
		"100644 " + blob + " 1\t" + file + "\n100644 " + blob + " 2\t" + file + "\n")
	if output, err := conflict.CombinedOutput(); err != nil {
		t.Fatalf("set conflicting index entries: %v\n%s", err, output)
	}
	commit(ErrDirty)
	git("restore", "--staged", "--", file)
	state, err := r.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := r.PrepareCommit(t.Context(), state.ID, []string{state.Changes[0].ID}, "manual", func([]string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	commit(ErrBusy)
	if _, err := r.CancelCommit(t.Context(), plan.ID, "unstage"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(r.root, ".git", "atlas-hooks"), 0700); err != nil {
		t.Fatal(err)
	}
	autoCommitFile(t, r, ".git/atlas-hooks/pre-commit", "#!/bin/sh\nexit 1\n")
	if !commit(ErrRejected).Staged || git("rev-parse", "HEAD") != initial || git("show", ":"+file) != "second" {
		t.Fatal("hook rejection was not reconciled")
	}
	if err := os.Remove(filepath.Join(r.root, ".git/atlas-hooks/pre-commit")); err != nil {
		t.Fatal(err)
	}
	git("restore", "--staged", "--", file)
	autoCommitFile(t, r, file, "external\n")
	commit(ErrStale)
	if git("rev-parse", "HEAD") != initial || git("diff", "--cached", "--name-only") != "" {
		t.Fatal("stale attempt changed Git state")
	}
}

func TestAutoCommitConcurrentExternalIndex(t *testing.T) {
	r, git := autoCommitRepo(t)
	const file = "note.md"
	autoCommitFile(t, r, file, "first\n")
	git("add", "--", file)
	git("commit", "-m", "initial")
	ctx := t.Context()
	prepare := func(content string) *commitPlan {
		t.Helper()
		revision := autoCommitFile(t, r, file, content)
		p := &commitPlan{CommitReview: CommitReview{Branch: "main", Head: git("rev-parse", "HEAD"), Paths: []string{file}, Message: "auto"},
			fingerprint: map[string]string{file: strings.TrimPrefix(revision, "sha256:")}}
		var err error
		p.tree, err = r.stageAutoCommit(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	plan := prepare("second\n")
	autoCommitFile(t, r, "other.md", "other")
	git("add", "--", "other.md")
	autoCommitFile(t, r, file, "external edit after verification\n")
	result, err := r.writeAutoCommit(ctx, plan)
	if err != nil || result.OID == "" || git("show", "--format=", "--name-only", "HEAD") != file || git("diff", "--cached", "--name-only") != "other.md" {
		t.Fatalf("path isolation: %+v, %v", result, err)
	}
	if git("show", "HEAD:"+file) != "second" || git("diff", "--", file) == "" {
		t.Fatal("commit did not preserve the verified tree and external edit")
	}
	git("restore", "--staged", "--", "other.md")
	plan = prepare("third\n")
	git("commit", "--only", "--allow-empty", "-m", "external")
	if _, err := r.commitAutoPath(ctx, plan); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	// An external commit after the last preflight changes the parent of the
	// path-only commit. Verification must report the mismatch and pause auto-commit.
	if _, err := r.writeAutoCommit(ctx, plan); !errors.Is(err, ErrUncertain) {
		t.Fatal(err)
	}
	head := git("rev-parse", "HEAD")
	if _, err := r.AutoCommit(context.Background(), file, autoCommitFile(t, r, file, "fourth\n"), DefaultAutoCommitTemplate, time.Now()); !errors.Is(err, ErrAutoCommitCheckState) {
		t.Fatal(err)
	}
	if git("rev-parse", "HEAD") != head {
		t.Fatal("unexpected retry")
	}
}

func TestAutoCommitChangesMultiPaths(t *testing.T) {
	r, git := autoCommitRepo(t)
	if err := os.Mkdir(filepath.Join(r.root, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	autoCommitFile(t, r, "folder/a.md", "a\n")
	autoCommitFile(t, r, "folder/b.md", "b\n")
	autoCommitFile(t, r, "other.md", "other\n")
	git("add", "--", "folder/a.md", "folder/b.md", "other.md")
	git("commit", "-m", "initial")
	initial := git("rev-parse", "HEAD")
	saved := time.Date(2026, 12, 17, 14, 35, 9, 0, time.Local)

	// An unrelated external edit and an untracked file must stay outside the commit.
	autoCommitFile(t, r, "other.md", "external\n")
	autoCommitFile(t, r, "outside.md", "outside\n")
	if err := os.Mkdir(filepath.Join(r.root, "moved"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.md", "b.md"} {
		if err := os.Rename(filepath.Join(r.root, "folder", name), filepath.Join(r.root, "moved", name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(r.root, "folder")); err != nil {
		t.Fatal(err)
	}
	result, err := r.AutoCommitChanges(t.Context(), []string{"folder", "moved"}, "moved", "#{file} {path}", saved)
	if err != nil || result.OID == "" || result.OID == initial || result.OID != git("rev-parse", "HEAD") {
		t.Fatalf("multi-path commit: %+v, %v", result, err)
	}
	if message := git("log", "-1", "--format=%s"); message != "#moved moved" {
		t.Fatalf("message = %q", message)
	}
	tree := git("ls-tree", "-r", "--name-only", "HEAD")
	for _, want := range []string{"moved/a.md", "moved/b.md", "other.md"} {
		if !strings.Contains(tree, want) {
			t.Fatalf("tree missing %s: %q", want, tree)
		}
	}
	if strings.Contains(tree, "folder/") {
		t.Fatalf("old folder path remained in tree: %q", tree)
	}
	if git("show", "HEAD:other.md") != "other" {
		t.Fatal("unrelated external edit was committed")
	}
	if git("diff", "--cached", "--name-only") != "" {
		t.Fatal("staged changes remained after commit")
	}
	state, err := r.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(state.Changes))
	for _, change := range state.Changes {
		paths = append(paths, change.Path)
	}
	if !slices.Contains(paths, "other.md") || !slices.Contains(paths, "outside.md") {
		t.Fatalf("unrelated working changes disappeared: %+v", state.Changes)
	}

	// Deletion is committed for an explicit path root.
	if err := os.Remove(filepath.Join(r.root, "moved", "a.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AutoCommitChanges(t.Context(), []string{"moved/a.md"}, "moved/a.md", "{file}", saved); err != nil {
		t.Fatalf("delete commit: %v", err)
	}
	if strings.Contains(git("ls-tree", "-r", "--name-only", "HEAD"), "moved/a.md") {
		t.Fatal("deleted file remained in HEAD")
	}
	if message := git("log", "-1", "--format=%s"); message != "a.md" {
		t.Fatalf("delete message = %q", message)
	}

	// A pre-existing staged file blocks the any-change commit.
	head := git("rev-parse", "HEAD")
	autoCommitFile(t, r, "other.md", "staged external\n")
	git("add", "--", "other.md")
	if _, err := r.AutoCommitChanges(t.Context(), []string{"moved"}, "moved", DefaultAutoCommitTemplate, saved); !errors.Is(err, ErrStaged) {
		t.Fatalf("staged file accepted: %v", err)
	}
	if git("rev-parse", "HEAD") != head || git("diff", "--cached", "--name-only") != "other.md" {
		t.Fatal("staged refusal changed Git state")
	}
	if _, err := r.AutoCommitChanges(t.Context(), []string{"missing.md"}, "missing.md", DefaultAutoCommitTemplate, saved); !errors.Is(err, ErrStaged) {
		t.Fatalf("missing root with staged index: %v", err)
	}
}
