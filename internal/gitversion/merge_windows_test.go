//go:build windows

package gitversion

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/platform"
	"atlas/internal/vault"
)

func gitCLI(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git.exe", append([]string{"-c", "core.autocrlf=false", "--literal-pathspecs", "-C", dir}, args...)...)
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			env = append(env, entry)
		}
	}
	env = append(env, "GIT_AUTHOR_NAME=Atlas Test", "GIT_AUTHOR_EMAIL=atlas@example.invalid",
		"GIT_COMMITTER_NAME=Atlas Test", "GIT_COMMITTER_EMAIL=atlas@example.invalid")
	cmd.Env = env
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, data)
	}
	return strings.TrimSpace(string(data))
}

func gitCLIError(t *testing.T, dir string, args ...string) error {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git.exe", append([]string{"--literal-pathspecs", "-C", dir}, args...)...)
	return cmd.Run()
}

func writeFile(t *testing.T, dir, name string, raw []byte) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitIdentityConfig(t *testing.T, dir string) {
	t.Helper()
	gitCLI(t, dir, "config", "--local", "user.name", "Atlas Test")
	gitCLI(t, dir, "config", "--local", "user.email", "atlas@example.invalid")
	gitCLI(t, dir, "config", "--local", "core.autocrlf", "false")
	gitCLI(t, dir, "config", "--local", "commit.gpgsign", "false")
}

func newTestRepository(t *testing.T, dir, home string) *Repository {
	t.Helper()
	info, err := platform.OpenDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	rootID := info.Info.ID
	info.Close()
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return New(&vault.Workspace{RootPath: dir, RootIdentity: rootID, DataDir: home}, nil)
}

func trustedRepo(t *testing.T, dir, home string) *Repository {
	t.Helper()
	repo := newTestRepository(t, dir, home)
	if _, err := repo.SetTrust(t.Context(), dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SetRemote(true); err != nil {
		t.Fatal(err)
	}
	return repo
}

func removeFile(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
		t.Fatal(err)
	}
}

func fetchIn(t *testing.T, repo *Repository) SyncResult {
	t.Helper()
	review, err := repo.PrepareSync(t.Context(), "fetch", nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := repo.ConfirmSync(t.Context(), review.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestMergePlanThreeWayAndBackups(t *testing.T) {
	remote, localDir, remoteDir := t.TempDir(), t.TempDir(), t.TempDir()
	homeLocal := t.TempDir()
	gitCLI(t, remote, "init", "--bare", "--initial-branch=main")
	gitCLI(t, localDir, "init", "--initial-branch=main")
	gitIdentityConfig(t, localDir)
	baseDoc := "# Doc\n\npara one base\n\nseparator\nanchor\n\npara two base\n\ntail\n"
	bomDoc := "\xef\xbb\xbfa\r\nb\r\nc\r\n"
	binaryBase := []byte{0x00, 0x01, 0x02, 0x03}
	initial := map[string][]byte{
		"doc.md":         []byte(baseDoc),
		"remote-only.md": []byte("base remote\n"),
		"same.md":        []byte("same base\n"),
		"delete-me.md":   []byte("delete base\n"),
		"keep-delete.md": []byte("keep base\n"),
		"binary.bin":     binaryBase,
		"bom.md":         []byte(bomDoc),
	}
	for name, raw := range initial {
		writeFile(t, localDir, name, raw)
	}
	gitCLI(t, localDir, "add", "-A")
	gitCLI(t, localDir, "commit", "-m", "base")
	gitCLI(t, localDir, "remote", "add", "origin", remote)
	gitCLI(t, localDir, "push", "-u", "origin", "main")
	gitCLI(t, remoteDir, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
	gitIdentityConfig(t, remoteDir)

	// Remote changes: push from remote clone.
	writeFile(t, remoteDir, "doc.md", []byte("# Doc\n\npara one remote\n\nseparator\nanchor\n\npara two remote\n\ntail\n"))
	writeFile(t, remoteDir, "remote-only.md", []byte("remote update\n"))
	writeFile(t, remoteDir, "same.md", []byte("same both\n"))
	writeFile(t, remoteDir, "add-add.md", []byte("remote version\n"))
	removeFile(t, remoteDir, "delete-me.md")
	writeFile(t, remoteDir, "keep-delete.md", []byte("remote modified\n"))
	writeFile(t, remoteDir, "binary.bin", []byte{0x00, 0xAA, 0xBB, 0xCC})
	writeFile(t, remoteDir, "bom.md", []byte("\xef\xbb\xbfa\r\nb\r\nc remote\r\n"))
	gitCLI(t, remoteDir, "add", "-A")
	gitCLI(t, remoteDir, "commit", "-m", "remote changes")
	gitCLI(t, remoteDir, "push", "origin", "main")

	// Local changes.
	writeFile(t, localDir, "doc.md", []byte("# Doc\n\npara one local\n\nseparator\nanchor\nlocal insert\n\npara two local\n\ntail\n"))
	writeFile(t, localDir, "same.md", []byte("same both\n"))
	writeFile(t, localDir, "add-add.md", []byte("local version\n"))
	writeFile(t, localDir, "delete-me.md", []byte("local modified\n"))
	removeFile(t, localDir, "keep-delete.md")
	writeFile(t, localDir, "binary.bin", []byte{0x00, 0x11, 0x22, 0x33})
	writeFile(t, localDir, "bom.md", []byte("\xef\xbb\xbfa local\r\nb\r\nc\r\n"))
	gitCLI(t, localDir, "add", "-A")
	gitCLI(t, localDir, "commit", "-m", "local changes")

	repo := trustedRepo(t, localDir, homeLocal)
	result := fetchIn(t, repo)
	if result.Relation != "diverged" || result.NextAction != "merge" {
		t.Fatalf("fetch relation=%q next=%q", result.Relation, result.NextAction)
	}
	plan, err := repo.PrepareMerge(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Blocked || plan.Truncated || plan.Unresolved == 0 || len(plan.Files) != 8 {
		t.Fatalf("unexpected plan: blocked=%v truncated=%v unresolved=%d files=%d reason=%q",
			plan.Blocked, plan.Truncated, plan.Unresolved, len(plan.Files), plan.BlockReason)
	}
	if plan.BaseOID == "" || plan.LocalOID != testHEAD(t, localDir) || plan.RemoteOID == "" {
		t.Fatalf("plan revisions missing: base=%q local=%q head=%q remote=%q",
			plan.BaseOID, plan.LocalOID, testHEAD(t, localDir), plan.RemoteOID)
	}
	// Worktree, index and HEAD are untouched by viewing/selecting.
	headBefore := gitCLI(t, localDir, "rev-parse", "HEAD")
	treeBefore := gitCLI(t, localDir, "write-tree")
	docBefore := readWork(t, localDir, "doc.md")

	byPath := map[string]MergeFile{}
	for _, file := range plan.Files {
		byPath[file.Path] = file
	}
	doc := byPath["doc.md"]
	if len(doc.Blocks) != 2 {
		t.Fatalf("expected two conflict blocks in doc.md, got %+v", doc)
	}
	for _, block := range doc.Blocks {
		plan, err = repo.SelectMergeBlock(t.Context(), plan.ID, doc.ID, block.ID, "local")
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range plan.Files {
		if file.Path == "doc.md" {
			doc = file
		}
	}
	// Change the second decision to remote: generation increments.
	second := doc.Blocks[1]
	beforeGen := plan.Generation
	plan, err = repo.SelectMergeBlock(t.Context(), plan.ID, doc.ID, second.ID, "remote")
	if err != nil || plan.Generation <= beforeGen {
		t.Fatalf("generation did not change: %v %d", err, plan.Generation)
	}
	// Resolve the rest.
	for _, file := range plan.Files {
		for _, block := range file.Blocks {
			if block.Choice == "" {
				choice := "local"
				if file.Path == "binary.bin" || file.Path == "keep-delete.md" {
					choice = "remote"
				}
				plan, err = repo.SelectMergeBlock(t.Context(), plan.ID, file.ID, block.ID, choice)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if plan.Unresolved != 0 {
		t.Fatalf("unresolved=%d", plan.Unresolved)
	}
	if gitCLI(t, localDir, "rev-parse", "HEAD") != headBefore || gitCLI(t, localDir, "write-tree") != treeBefore ||
		readWork(t, localDir, "doc.md") != docBefore {
		t.Fatal("viewing or selecting changed repository state")
	}
	localBefore := readWork(t, localDir, "doc.md")
	remoteBefore := gitCLI(t, remoteDir, "show", "origin/main:doc.md")

	// Wrong generation is rejected.
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation-1, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("expected stale generation, got %v", err)
	}
	confirmed, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.OID == "" || confirmed.OID != testHEAD(t, localDir) {
		t.Fatalf("merge result OID mismatch: %+v", confirmed)
	}
	info := strings.Fields(gitCLI(t, localDir, "show", "-s", "--format=%H %T %P", "HEAD"))
	if len(info) != 4 || info[0] != confirmed.OID || info[2] != headBefore || info[3] != plan.RemoteOID {
		t.Fatalf("unexpected merge commit metadata: %v", info)
	}
	expectedDoc := "# Doc\n\npara one local\n\nseparator\nanchor\nlocal insert\n\npara two remote\n\ntail\n"
	if got := readWork(t, localDir, "doc.md"); got != expectedDoc {
		t.Fatalf("doc.md = %q", got)
	}
	expectedBom := "\xef\xbb\xbfa local\r\nb\r\nc remote\r\n"
	if got := readWork(t, localDir, "bom.md"); got != expectedBom {
		t.Fatalf("bom.md = %q", got)
	}
	if got := readWork(t, localDir, "remote-only.md"); got != "remote update\n" {
		t.Fatalf("remote-only.md = %q", got)
	}
	if got := readWork(t, localDir, "same.md"); got != "same both\n" {
		t.Fatalf("same.md = %q", got)
	}
	if got := readWork(t, localDir, "add-add.md"); got != "local version\n" {
		t.Fatalf("add-add.md = %q", got)
	}
	if got := readWork(t, localDir, "delete-me.md"); got != "local modified\n" {
		t.Fatalf("delete-me.md = %q", got)
	}
	if got := readWork(t, localDir, "keep-delete.md"); got != "remote modified\n" {
		t.Fatalf("keep-delete.md = %q", got)
	}
	if got := readWork(t, localDir, "binary.bin"); !bytes.Equal([]byte(got), []byte{0x00, 0xAA, 0xBB, 0xCC}) {
		t.Fatalf("binary.bin = %x", got)
	}
	if status := gitCLI(t, localDir, "status", "--porcelain=v2"); status != "" {
		t.Fatalf("worktree is dirty after merge: %q", status)
	}
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("repeat confirm should be stale, got %v", err)
	}

	// Backups survive a restart and preserve both sides' bytes.
	restarted := trustedRepo(t, localDir, homeLocal)
	backups, err := restarted.ListMergeBackups(t.Context())
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups: %v %+v", err, backups)
	}
	op := backups[0]
	if op.OperationID != confirmed.OperationID {
		t.Fatalf("operation mismatch: %+v", op)
	}
	foundDocLocal, foundDocRemote := false, false
	foundDeleted := false
	for _, entry := range op.Entries {
		if entry.Path == "doc.md" && entry.Side == "local" {
			_, got, raw, err := restarted.ReadMergeBackup(t.Context(), op.OperationID, entry.ID)
			if err != nil || got.Path != "doc.md" || string(raw) != localBefore {
				t.Fatalf("local doc backup mismatch: %v %q", err, raw)
			}
			foundDocLocal = true
		}
		if entry.Path == "doc.md" && entry.Side == "remote" {
			_, _, raw, err := restarted.ReadMergeBackup(t.Context(), op.OperationID, entry.ID)
			if err != nil || string(raw) != remoteBefore+"\n" {
				t.Fatalf("remote doc backup mismatch: %v %q", err, raw)
			}
			foundDocRemote = true
		}
		if entry.Path == "keep-delete.md" && entry.Side == "local" && !entry.Exists {
			foundDeleted = true
		}
		if entry.Exists && (entry.Path == "delete-me.md" && entry.Side == "local" || entry.Path == "keep-delete.md" && entry.Side == "remote") {
			t.Fatalf("result-equal sides must not be backed up: %+v", entry)
		}
		if entry.Path == "same.md" {
			t.Fatal("identical result must not create a backup entry")
		}
	}
	if !foundDocLocal || !foundDocRemote || !foundDeleted {
		t.Fatalf("expected backup entries missing: local=%v remote=%v deleted=%v", foundDocLocal, foundDocRemote, foundDeleted)
	}
	if ops, unreadable := CountMergeBackups(homeLocal); ops != 1 || unreadable != 0 {
		t.Fatalf("CountMergeBackups = %d %d", ops, unreadable)
	}
}

func readWork(t *testing.T, dir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func testHEAD(t *testing.T, dir string) string {
	t.Helper()
	return gitCLI(t, dir, "rev-parse", "HEAD")
}

func TestMergeBlockedAndTruncatedPlans(t *testing.T) {
	setup := func(t *testing.T, configureLocal, configureRemote func(dir string)) (*Repository, string, string) {
		t.Helper()
		remote, localDir, remoteDir := t.TempDir(), t.TempDir(), t.TempDir()
		gitCLI(t, remote, "init", "--bare", "--initial-branch=main")
		gitCLI(t, localDir, "init", "--initial-branch=main")
		gitIdentityConfig(t, localDir)
		writeFile(t, localDir, "base.md", []byte("base\n"))
		writeFile(t, localDir, "rename.md", []byte("rename content\n"))
		writeFile(t, localDir, "attr.md", []byte("attr base\n"))
		gitCLI(t, localDir, "add", "-A")
		gitCLI(t, localDir, "commit", "-m", "base")
		gitCLI(t, localDir, "remote", "add", "origin", remote)
		gitCLI(t, localDir, "push", "-u", "origin", "main")
		gitCLI(t, remoteDir, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
		gitIdentityConfig(t, remoteDir)
		configureRemote(remoteDir)
		gitCLI(t, remoteDir, "add", "-A")
		gitCLI(t, remoteDir, "commit", "-m", "remote")
		gitCLI(t, remoteDir, "push", "origin", "main")
		configureLocal(localDir)
		gitCLI(t, localDir, "add", "-A")
		gitCLI(t, localDir, "commit", "-m", "local")
		repo := trustedRepo(t, localDir, t.TempDir())
		fetchIn(t, repo)
		return repo, localDir, remoteDir
	}
	t.Run("case collision", func(t *testing.T) {
		repo, _, _ := setup(t, func(dir string) {
			writeFile(t, dir, "Case.md", []byte("local\n"))
		}, func(dir string) {
			writeFile(t, dir, "case.md", []byte("remote\n"))
		})
		plan, err := repo.PrepareMerge(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !plan.Blocked || !strings.Contains(plan.BlockReason, "регистра") {
			t.Fatalf("expected blocked case collision, got %+v", plan)
		}
		base := map[string]treeEntry{"dir/A.md": {mode: "100644", typ: "blob", oid: strings.Repeat("1", 40), path: "dir/A.md"}}
		local := map[string]treeEntry{"dir/a.md": {mode: "100644", typ: "blob", oid: strings.Repeat("2", 40), path: "dir/a.md"}}
		remote := map[string]treeEntry{"dir/A.md": {mode: "100644", typ: "blob", oid: strings.Repeat("3", 40), path: "dir/A.md"}}
		if reason := pathProblems([]string{"dir/A.md", "dir/a.md"}, base, local, remote); !strings.Contains(reason, "регистра") {
			t.Fatalf("expected case collision, got %q", reason)
		}
	})
	t.Run("rename ambiguity", func(t *testing.T) {
		repo, _, _ := setup(t, func(dir string) {
			gitCLI(t, dir, "mv", "rename.md", "renamed.md")
		}, func(dir string) {
			writeFile(t, dir, "rename.md", []byte("remote modifies old name\n"))
		})
		plan, err := repo.PrepareMerge(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !plan.Blocked || !strings.Contains(plan.BlockReason, "переименован") {
			t.Fatalf("expected blocked rename plan, got %+v", plan)
		}
		if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, ErrMergeBlocked) {
			t.Fatalf("expected blocked confirm, got %v", err)
		}
	})
	t.Run("unsupported attributes", func(t *testing.T) {
		repo, _, _ := setup(t, func(dir string) {
			writeFile(t, dir, ".gitattributes", []byte("attr.md filter=custom\n"))
			writeFile(t, dir, "attr.md", []byte("local attr\n"))
		}, func(dir string) {
			writeFile(t, dir, "attr.md", []byte("remote attr\n"))
		})
		plan, err := repo.PrepareMerge(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !plan.Blocked || !strings.Contains(plan.BlockReason, "атрибут") {
			t.Fatalf("expected blocked attributes plan, got %+v", plan)
		}
	})
	t.Run("symlink and submodule blocked", func(t *testing.T) {
		base := map[string]treeEntry{"link.md": {mode: "120000", typ: "blob", oid: strings.Repeat("1", 40), path: "link.md"}}
		local := map[string]treeEntry{"link.md": {mode: "120000", typ: "blob", oid: strings.Repeat("2", 40), path: "link.md"}}
		remote := map[string]treeEntry{"link.md": {mode: "100644", typ: "blob", oid: strings.Repeat("3", 40), path: "link.md"}}
		if reason := pathProblems([]string{"link.md"}, base, local, remote); !strings.Contains(reason, "режим") {
			t.Fatalf("expected symlink block, got %q", reason)
		}
		submodule := map[string]treeEntry{"sub": {mode: "160000", typ: "commit", oid: strings.Repeat("4", 40), path: "sub"}}
		if reason := pathProblems([]string{"sub"}, base, submodule, remote); !strings.Contains(reason, "режим") {
			t.Fatalf("expected submodule block, got %q", reason)
		}
	})
	t.Run("truncated large file", func(t *testing.T) {
		remote, localDir, remoteDir := t.TempDir(), t.TempDir(), t.TempDir()
		gitCLI(t, remote, "init", "--bare", "--initial-branch=main")
		gitCLI(t, localDir, "init", "--initial-branch=main")
		gitIdentityConfig(t, localDir)
		writeFile(t, localDir, "small.md", []byte("base\n"))
		gitCLI(t, localDir, "add", "-A")
		gitCLI(t, localDir, "commit", "-m", "base")
		gitCLI(t, localDir, "remote", "add", "origin", remote)
		gitCLI(t, localDir, "push", "-u", "origin", "main")
		gitCLI(t, remoteDir, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
		gitIdentityConfig(t, remoteDir)
		large := bytes.Repeat([]byte("large line\n"), 250000)
		writeFile(t, remoteDir, "large.txt", large)
		gitCLI(t, remoteDir, "add", "-A")
		gitCLI(t, remoteDir, "commit", "-m", "remote large")
		gitCLI(t, remoteDir, "push", "origin", "main")
		writeFile(t, localDir, "large.txt", append(bytes.Repeat([]byte("local line\n"), 10), 'x'))
		gitCLI(t, localDir, "add", "-A")
		gitCLI(t, localDir, "commit", "-m", "local large")
		r := trustedRepo(t, localDir, t.TempDir())
		fetchIn(t, r)
		plan, err := r.PrepareMerge(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if !plan.Truncated || !plan.Blocked {
			t.Fatalf("large file plan should be truncated/blocked: %+v", plan)
		}
	})
}

func TestMergeBackupDirectorySubstitution(t *testing.T) {
	remote, localDir, remoteDir := t.TempDir(), t.TempDir(), t.TempDir()
	home := t.TempDir()
	gitCLI(t, remote, "init", "--bare", "--initial-branch=main")
	gitCLI(t, localDir, "init", "--initial-branch=main")
	gitIdentityConfig(t, localDir)
	writeFile(t, localDir, "doc.md", []byte("base\n"))
	gitCLI(t, localDir, "add", "-A")
	gitCLI(t, localDir, "commit", "-m", "base")
	gitCLI(t, localDir, "remote", "add", "origin", remote)
	gitCLI(t, localDir, "push", "-u", "origin", "main")
	gitCLI(t, remoteDir, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
	gitIdentityConfig(t, remoteDir)
	writeFile(t, remoteDir, "doc.md", []byte("remote\n"))
	gitCLI(t, remoteDir, "commit", "-am", "remote")
	gitCLI(t, remoteDir, "push", "origin", "main")
	writeFile(t, localDir, "doc.md", []byte("local\n"))
	gitCLI(t, localDir, "commit", "-am", "local")
	repo := trustedRepo(t, localDir, home)
	fetchIn(t, repo)
	plan, err := repo.PrepareMerge(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range plan.Files {
		for _, block := range file.Blocks {
			plan, err = repo.SelectMergeBlock(t.Context(), plan.ID, file.ID, block.ID, "local")
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	// Replace the backup directory with a file: writes must fail before any worktree change.
	if err := os.WriteFile(filepath.Join(home, mergeDirName), []byte("occupied"), 0o644); err != nil {
		t.Fatal(err)
	}
	headBefore := testHEAD(t, localDir)
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, ErrBackup) {
		t.Fatalf("expected backup failure, got %v", err)
	}
	if readWork(t, localDir, "doc.md") != "local\n" || testHEAD(t, localDir) != headBefore {
		t.Fatal("worktree changed despite backup failure")
	}
	if status := gitCLI(t, localDir, "status", "--porcelain=v2"); status != "" {
		t.Fatalf("dirty after failed backup: %q", status)
	}
}

func TestMergeRecoveryAndHooks(t *testing.T) {
	setup := func(t *testing.T) (*Repository, string, string, string) {
		remote, localDir, remoteDir := t.TempDir(), t.TempDir(), t.TempDir()
		home := t.TempDir()
		gitCLI(t, remote, "init", "--bare", "--initial-branch=main")
		gitCLI(t, localDir, "init", "--initial-branch=main")
		gitIdentityConfig(t, localDir)
		writeFile(t, localDir, "doc.md", []byte("base one\nbase two\n"))
		gitCLI(t, localDir, "add", "-A")
		gitCLI(t, localDir, "commit", "-m", "base")
		gitCLI(t, localDir, "remote", "add", "origin", remote)
		gitCLI(t, localDir, "push", "-u", "origin", "main")
		gitCLI(t, remoteDir, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
		gitIdentityConfig(t, remoteDir)
		writeFile(t, remoteDir, "doc.md", []byte("base one remote\nbase two\n"))
		gitCLI(t, remoteDir, "commit", "-am", "remote")
		gitCLI(t, remoteDir, "push", "origin", "main")
		writeFile(t, localDir, "doc.md", []byte("base one local\nbase two\n"))
		gitCLI(t, localDir, "commit", "-am", "local")
		repo := trustedRepo(t, localDir, home)
		fetchIn(t, repo)
		return repo, localDir, remoteDir, home
	}
	resolveLocal := func(t *testing.T, repo *Repository) MergePlan {
		t.Helper()
		plan, err := repo.PrepareMerge(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range plan.Files {
			for _, block := range file.Blocks {
				plan, err = repo.SelectMergeBlock(t.Context(), plan.ID, file.ID, block.ID, "local")
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		return plan
	}

	t.Run("external edit during application survives", func(t *testing.T) {
		repo, localDir, _, _ := setup(t)
		plan := resolveLocal(t, repo)
		repo.mergeHook = func(phase string) error {
			if phase == journalApplying {
				writeFile(t, localDir, "doc.md", []byte("external work\n"))
			}
			return nil
		}
		got, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil)
		if !errors.Is(err, ErrMergeUnsafe) || got.OID != "" || readWork(t, localDir, "doc.md") != "external work\n" {
			t.Fatalf("concurrent edit not protected: %+v %v", got, err)
		}
		if err := repo.removeWorktreeFile(t.Context(), "doc.md", backupDigest([]byte("other"))); !errors.Is(err, ErrMergeUnsafe) {
			t.Fatalf("stale removal: %v", err)
		}
		if readWork(t, localDir, "doc.md") != "external work\n" {
			t.Fatal("external work lost during deletion")
		}
	})

	for _, interrupt := range []string{journalMergeStart, journalApplying} {
		t.Run("continue after "+interrupt, func(t *testing.T) {
			repo, localDir, _, home := setup(t)
			plan := resolveLocal(t, repo)
			repo.mergeHook = func(phase string) error {
				if phase == interrupt {
					return errMergeCrash
				}
				return nil
			}
			if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, errMergeCrash) {
				t.Fatalf("expected hook interruption, got %v", err)
			}
			repo.mergeHook = nil
			restarted := trustedRepo(t, localDir, home)
			recovery, err := restarted.CheckMergeRecovery(t.Context())
			if err != nil || recovery.State != "interrupted" || !recovery.CanContinue || !recovery.CanCancel {
				t.Fatalf("recovery=%+v err=%v", recovery, err)
			}
			resumed, err := restarted.ResumeMerge(t.Context(), recovery.OperationID, "continue", nil)
			if err != nil {
				t.Fatal(err)
			}
			if resumed.OID == "" || readWork(t, localDir, "doc.md") != "base one local\nbase two\n" {
				t.Fatalf("resume result mismatch: %+v %q", resumed, readWork(t, localDir, "doc.md"))
			}
			after, _ := restarted.CheckMergeRecovery(t.Context())
			if after.State != "none" {
				t.Fatalf("journal should be gone after resume: %+v", after)
			}
			parents := strings.Fields(gitCLI(t, localDir, "rev-list", "--parents", "-n", "1", "HEAD"))
			if len(parents) != 3 {
				t.Fatalf("expected one merge commit, got %v", parents)
			}
		})
	}

	t.Run("interrupt before commit then cancel keeps backups", func(t *testing.T) {
		repo, localDir, _, home := setup(t)
		plan := resolveLocal(t, repo)
		repo.mergeHook = func(phase string) error {
			if phase == journalCommitting {
				return errMergeCrash
			}
			return nil
		}
		if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, errMergeCrash) {
			t.Fatalf("expected commit interruption, got %v", err)
		}
		repo.mergeHook = nil
		restarted := trustedRepo(t, localDir, home)
		recovery, err := restarted.CheckMergeRecovery(t.Context())
		if err != nil || recovery.State != "interrupted" || !recovery.CanCancel {
			t.Fatalf("recovery=%+v err=%v", recovery, err)
		}
		if _, err := restarted.ResumeMerge(t.Context(), recovery.OperationID, "cancel", nil); err != nil {
			t.Fatal(err)
		}
		if readWork(t, localDir, "doc.md") != "base one local\nbase two\n" {
			t.Fatalf("cancel did not restore local file: %q", readWork(t, localDir, "doc.md"))
		}
		if status := gitCLI(t, localDir, "status", "--porcelain=v2"); status != "" {
			t.Fatalf("not clean after cancel: %q", status)
		}
		if _, err := os.Stat(filepath.Join(localDir, ".git", "MERGE_HEAD")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("MERGE_HEAD remains: %v", err)
		}
		backups, err := restarted.ListMergeBackups(t.Context())
		if err != nil || len(backups) != 1 || len(backups[0].Entries) == 0 {
			t.Fatalf("backups missing after cancel: %v %+v", err, backups)
		}
	})

	t.Run("interrupt after commit reports completed once", func(t *testing.T) {
		repo, localDir, _, home := setup(t)
		plan := resolveLocal(t, repo)
		repo.mergeHook = func(phase string) error {
			if phase == journalCommitted {
				return errMergeCrash
			}
			return nil
		}
		if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, errMergeCrash) {
			t.Fatalf("expected post-commit interruption, got %v", err)
		}
		repo.mergeHook = nil
		restarted := trustedRepo(t, localDir, home)
		recovery, err := restarted.CheckMergeRecovery(t.Context())
		if err != nil || recovery.State != "completed" || recovery.ResultOID == "" {
			t.Fatalf("recovery=%+v err=%v", recovery, err)
		}
		again, err := restarted.CheckMergeRecovery(t.Context())
		if err != nil || again.State != "none" {
			t.Fatalf("completed result must be shown once: %+v %v", again, err)
		}
	})

	t.Run("hook rejection leaves reconciled interruption and retry works", func(t *testing.T) {
		repo, localDir, _, home := setup(t)
		plan := resolveLocal(t, repo)
		hooks := filepath.Join(localDir, ".git", "atlas-hooks")
		if err := os.MkdirAll(hooks, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, hooks, "pre-commit", []byte("#!/bin/sh\nexit 1\n"))
		gitCLI(t, localDir, "config", "--local", "core.hooksPath", hooks)
		if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); err == nil {
			t.Fatal("expected hook rejection")
		}
		restarted := trustedRepo(t, localDir, home)
		recovery, err := restarted.CheckMergeRecovery(t.Context())
		if err != nil || recovery.State != "interrupted" || !recovery.CanContinue || !recovery.CanCancel {
			t.Fatalf("recovery=%+v err=%v", recovery, err)
		}
		if err := os.Remove(filepath.Join(hooks, "pre-commit")); err != nil {
			t.Fatal(err)
		}
		if _, err := restarted.ResumeMerge(t.Context(), recovery.OperationID, "continue", nil); err != nil {
			t.Fatal(err)
		}
		parents := strings.Fields(gitCLI(t, localDir, "rev-list", "--parents", "-n", "1", "HEAD"))
		if len(parents) != 3 {
			t.Fatalf("expected exactly one merge commit after retry, got %v", parents)
		}
		// Already merged now; a fresh merge requires another divergence.
		if after, _ := restarted.CheckMergeRecovery(t.Context()); after.State != "none" {
			t.Fatalf("journal remains: %+v", after)
		}
	})

	t.Run("foreign change blocks recovery", func(t *testing.T) {
		repo, localDir, _, home := setup(t)
		plan := resolveLocal(t, repo)
		repo.mergeHook = func(phase string) error {
			if phase == journalApplying {
				return errMergeCrash
			}
			return nil
		}
		if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, errMergeCrash) {
			t.Fatalf("expected hook interruption, got %v", err)
		}
		repo.mergeHook = nil
		writeFile(t, localDir, "foreign.md", []byte("foreign\n"))
		restarted := trustedRepo(t, localDir, home)
		recovery, err := restarted.CheckMergeRecovery(t.Context())
		if err != nil || recovery.State != "unsafe" || !recovery.Unsafe || recovery.CanContinue || recovery.CanCancel {
			t.Fatalf("expected unsafe recovery, got %+v err=%v", recovery, err)
		}
		if _, err := restarted.ResumeMerge(t.Context(), recovery.OperationID, "continue", nil); !errors.Is(err, ErrMergeUnsafe) && !errors.Is(err, ErrStale) {
			t.Fatalf("unsafe recovery must block resume: %v", err)
		}
	})
}

func TestMergeConfirmStaleChecks(t *testing.T) {
	remote, localDir, remoteDir := t.TempDir(), t.TempDir(), t.TempDir()
	home := t.TempDir()
	gitCLI(t, remote, "init", "--bare", "--initial-branch=main")
	gitCLI(t, localDir, "init", "--initial-branch=main")
	gitIdentityConfig(t, localDir)
	writeFile(t, localDir, "doc.md", []byte("base\n"))
	gitCLI(t, localDir, "add", "-A")
	gitCLI(t, localDir, "commit", "-m", "base")
	gitCLI(t, localDir, "remote", "add", "origin", remote)
	gitCLI(t, localDir, "push", "-u", "origin", "main")
	gitCLI(t, remoteDir, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
	gitIdentityConfig(t, remoteDir)
	writeFile(t, remoteDir, "doc.md", []byte("remote\n"))
	gitCLI(t, remoteDir, "commit", "-am", "remote")
	gitCLI(t, remoteDir, "push", "origin", "main")
	writeFile(t, localDir, "doc.md", []byte("local\n"))
	gitCLI(t, localDir, "commit", "-am", "local")
	repo := trustedRepo(t, localDir, home)
	fetchIn(t, repo)
	plan, err := repo.PrepareMerge(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := plan.Files[0]
	plan, err = repo.SelectMergeBlock(t.Context(), plan.ID, doc.ID, doc.Blocks[0].ID, "local")
	if err != nil {
		t.Fatal(err)
	}
	// A draft check blocks confirmation without touching files.
	dirty := func([]string) error { return ErrDirty }
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, dirty); !errors.Is(err, ErrDirty) {
		t.Fatalf("expected draft check rejection, got %v", err)
	}
	// A staged index change invalidates the indexed tree recorded in the plan.
	stagedName := "new-staged.md"
	writeFile(t, localDir, stagedName, []byte("staged\n"))
	gitCLI(t, localDir, "add", "--", stagedName)
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, ErrDirty) && !errors.Is(err, ErrStale) {
		t.Fatalf("expected staged rejection, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(localDir, stagedName)); err != nil {
		t.Fatal("staged index change was altered")
	}
	gitCLI(t, localDir, "reset", "-q", "--", stagedName)
	if err := os.Remove(filepath.Join(localDir, stagedName)); err != nil {
		t.Fatal(err)
	}
	// Changing the upstream URL after the plan invalidates the destination.
	originalURL := gitCLI(t, localDir, "remote", "get-url", "origin")
	gitCLI(t, localDir, "remote", "set-url", "origin", remote+t.TempDir())
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("expected destination stale rejection, got %v", err)
	}
	gitCLI(t, localDir, "remote", "set-url", "origin", originalURL)
	// A changed worktree file recorded in the plan also invalidates confirmation.
	originalDoc := readWork(t, localDir, "doc.md")
	writeFile(t, localDir, "doc.md", []byte("changed while reviewing\n"))
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); err == nil {
		t.Fatal("expected worktree stale rejection")
	}
	if got := readWork(t, localDir, "doc.md"); got != "changed while reviewing\n" {
		t.Fatalf("external change overwritten: %q", got)
	}
	writeFile(t, localDir, "doc.md", []byte(originalDoc))
	// Untrusted repository is rejected.
	if _, err := repo.SetTrust(t.Context(), localDir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("expected untrusted rejection, got %v", err)
	}
	// Remote disabled is rejected.
	repo = trustedRepo(t, localDir, home)
	plan, err = repo.PrepareMerge(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	doc = plan.Files[0]
	plan, err = repo.SelectMergeBlock(t.Context(), plan.ID, doc.ID, doc.Blocks[0].ID, "local")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SetRemote(false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); !errors.Is(err, ErrRemote) {
		t.Fatalf("expected remote disabled rejection, got %v", err)
	}
	// Worktree file changed after the plan invalidates it.
	if _, err := repo.SetRemote(true); err != nil {
		t.Fatal(err)
	}
	repo2 := trustedRepo(t, localDir, home)
	plan, err = repo2.PrepareMerge(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	doc = plan.Files[0]
	plan, err = repo2.SelectMergeBlock(t.Context(), plan.ID, doc.ID, doc.Blocks[0].ID, "local")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, localDir, "doc.md", []byte("changed while reviewing\n"))
	if _, err := repo2.ConfirmMerge(t.Context(), plan.ID, plan.Generation, nil); err == nil {
		t.Fatal("expected stale plan error after worktree edit")
	}
	if got := readWork(t, localDir, "doc.md"); got != "changed while reviewing\n" {
		t.Fatalf("external edit was overwritten: %q", got)
	}
}

func TestDiagnoseClassificationAndReadOnly(t *testing.T) {
	cases := []struct {
		stderr, transport string
		timedOut          bool
		want              string
	}{
		{"fatal: unable to access 'https://example/repo/': SSL certificate problem: self signed certificate", "https", false, "tls_certificate"},
		{"SSL: no alternative certificate subject name matches target host name 'example.invalid'", "https", false, "tls_hostname"},
		{"Host key verification failed.\nfatal: Could not read from remote repository.", "ssh", false, "ssh_host_key"},
		{"git@github.com: Permission denied (publickey).\nfatal: Could not read from remote repository.", "ssh", false, "credentials"},
		{"fatal: Authentication failed for 'https://example/repo/'", "https", false, "credentials"},
		{"remote: HTTP Basic: Access denied\nfatal: Authentication failed", "https", false, "credentials"},
		{"fatal: unable to access 'https://example/repo/': The requested URL returned error: 403", "https", false, "access"},
		{"fatal: '/secret/path' does not appear to be a git repository\nfatal: Could not read from remote repository.", "local", false, "access"},
		{"fatal: unable to access 'https://example/repo/': Could not resolve host: example", "https", false, "network"},
		{"ssh: connect to host example port 22: Connection refused", "ssh", false, "network"},
		{"", "https", true, "timeout"},
		{"fatal: something unusual happened", "https", false, "unknown"},
	}
	for _, tc := range cases {
		got, _ := classifyGitError(tc.stderr, tc.transport, tc.timedOut)
		if got != tc.want {
			t.Errorf("classify(%q, %s) = %q, want %q", tc.stderr, tc.transport, got, tc.want)
		}
	}
	if transport, safe := sanitizeRemote("https://user:secret@example.com/org/repo.git?token=abc"); transport != "https" || safe != "https://example.com" {
		t.Fatalf("https sanitize = %q %q", transport, safe)
	}
	if transport, safe := sanitizeRemote("ssh://git@example.com:2222/org/repo.git"); transport != "ssh" || safe != "ssh://example.com:2222" {
		t.Fatalf("ssh sanitize = %q %q", transport, safe)
	}
	if transport, safe := sanitizeRemote("git@github.com:org/repo.git"); transport != "ssh" || safe != "ssh://github.com" {
		t.Fatalf("scp sanitize = %q %q", transport, safe)
	}

	remote, localDir, remoteDir := t.TempDir(), t.TempDir(), t.TempDir()
	home := t.TempDir()
	gitCLI(t, remote, "init", "--bare", "--initial-branch=main")
	gitCLI(t, localDir, "init", "--initial-branch=main")
	gitIdentityConfig(t, localDir)
	writeFile(t, localDir, "doc.md", []byte("base\n"))
	gitCLI(t, localDir, "add", "-A")
	gitCLI(t, localDir, "commit", "-m", "base")
	gitCLI(t, localDir, "remote", "add", "origin", remote)
	gitCLI(t, localDir, "push", "-u", "origin", "main")
	gitCLI(t, remoteDir, "clone", "--config", "core.autocrlf=false", "--", remote, ".")
	gitIdentityConfig(t, remoteDir)
	writeFile(t, remoteDir, "doc.md", []byte("remote\n"))
	gitCLI(t, remoteDir, "commit", "-am", "remote")
	gitCLI(t, remoteDir, "push", "origin", "main")
	writeFile(t, localDir, "doc.md", []byte("local\n"))
	gitCLI(t, localDir, "commit", "-am", "local")
	repo := trustedRepo(t, localDir, home)
	fetchIn(t, repo)
	refsBefore := gitCLI(t, localDir, "show-ref")
	headBefore := testHEAD(t, localDir)

	// Confirmation of a different destination is rejected.
	dest, err := repo.DescribeSync(t.Context(), "pull")
	if err != nil {
		t.Fatal(err)
	}
	if dest.Remote != "origin" || dest.Target != "refs/heads/main" || dest.Transport != "local" || strings.Contains(dest.SafeRemote, localDir) {
		t.Fatalf("unexpected destination: %+v", dest)
	}
	if _, err := repo.DiagnoseSync(t.Context(), "fetch", "wrong", dest.Target); !errors.Is(err, ErrStale) {
		t.Fatalf("expected stale destination rejection, got %v", err)
	}
	diagnosis, err := repo.DiagnoseSync(t.Context(), "fetch", dest.Remote, dest.Target)
	if err != nil {
		t.Fatal(err)
	}
	if !diagnosis.Readable || diagnosis.Category != "ok" || diagnosis.Transport != "local" {
		t.Fatalf("unexpected diagnosis: %+v", diagnosis)
	}
	if gitCLI(t, localDir, "show-ref") != refsBefore || testHEAD(t, localDir) != headBefore {
		t.Fatal("diagnostics changed refs or HEAD")
	}
	// A missing remote reports a safe category without leaking the path/URL.
	gitCLI(t, localDir, "remote", "set-url", "origin", "https://user:supersecret@127.0.0.1:1/private.git?token=leak")
	dest, err = repo.DescribeSync(t.Context(), "fetch")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(dest.SafeRemote, "supersecret") || strings.Contains(dest.SafeRemote, "token") || strings.Contains(dest.SafeRemote, "private") {
		t.Fatalf("secret leaked in destination: %+v", dest)
	}
	diagnosis, err = repo.DiagnoseSync(t.Context(), "fetch", dest.Remote, dest.Target)
	if err != nil {
		t.Fatal(err)
	}
	if diagnosis.Readable || diagnosis.Category == "ok" || diagnosis.Category == "unknown" ||
		strings.Contains(diagnosis.Hint, "supersecret") || strings.Contains(diagnosis.SafeRemote, "supersecret") {
		t.Fatalf("unexpected failure diagnosis: %+v", diagnosis)
	}
	// Untrusted and disabled remote checks do not touch the network.
	if _, err := repo.SetTrust(t.Context(), localDir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.DescribeSync(t.Context(), "fetch"); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("expected untrusted rejection, got %v", err)
	}
	_ = home
}
