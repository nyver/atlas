package gitversion

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/vault"
)

func TestRangeDiffCompositionTrustAndReadOnly(t *testing.T) {
	r, git := autoCommitRepo(t)
	from, to := strings.Repeat("a", 40), strings.Repeat("b", 40)
	if _, err := r.RangeDiff(t.Context(), from, to); !errors.Is(err, ErrStale) {
		t.Fatalf("empty history: %v", err)
	}
	if _, err := r.RangeDiff(t.Context(), "short", to); !errors.Is(err, vault.ErrOperation) {
		t.Fatalf("invalid oid: %v", err)
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.md", "one\n")
	git("add", "--", "a.md")
	git("commit", "-m", "first")
	base := git("rev-parse", "HEAD")
	write("a.md", "two\n")
	write("b.md", "new\n")
	git("add", "--", "a.md", "b.md")
	git("commit", "-m", "second")
	head := git("rev-parse", "HEAD")
	read, err := r.RangeDiff(t.Context(), base, head)
	if err != nil || read.Total != 2 || len(read.Files) != 2 || read.Truncated {
		t.Fatalf("range: %+v %v", read, err)
	}
	byPath := map[string]FileDiff{}
	for _, file := range read.Files {
		byPath[file.Path] = file
	}
	if !strings.Contains(byPath["a.md"].Diff, "-one") || !strings.Contains(byPath["a.md"].Diff, "+two") ||
		!strings.Contains(byPath["b.md"].Diff, "+new") {
		t.Fatalf("range diffs: %+v", read.Files)
	}
	if status := git("status", "--porcelain"); status != "" {
		t.Fatalf("range analysis changed the worktree: %s", status)
	}
	again, err := r.RangeDiff(t.Context(), base, head)
	if err != nil || again.Total != read.Total || again.Files[0].Diff != read.Files[0].Diff {
		t.Fatalf("repeat analysis differs: %+v %v", again, err)
	}
	if _, err := r.SetTrust(t.Context(), r.root, false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RangeDiff(t.Context(), base, head); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("untrusted repository: %v", err)
	}
}

func TestRangeDiffKeepsRenameSide(t *testing.T) {
	r, git := autoCommitRepo(t)
	if err := os.WriteFile(filepath.Join(r.root, "old.md"), []byte("text\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "--", "old.md")
	git("commit", "-m", "first")
	base := git("rev-parse", "HEAD")
	git("mv", "old.md", "new.md")
	git("commit", "-m", "rename")
	head := git("rev-parse", "HEAD")
	read, err := r.RangeDiff(t.Context(), base, head)
	if err != nil || read.Total != 1 || len(read.Files) != 1 || read.Files[0].Path != "new.md" {
		t.Fatalf("rename range: %+v %v", read, err)
	}
}
