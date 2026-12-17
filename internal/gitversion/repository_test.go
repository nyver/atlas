package gitversion

import (
	"errors"
	"testing"

	"atlas/internal/vault"
)

func TestMissingGitLeavesWorkspaceUnchanged(t *testing.T) {
	dir := t.TempDir()
	w, err := vault.Open(dir, "test", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &Repository{root: w.RootPath, rootID: w.RootIdentity, home: w.DataDir}
	settings, err := r.Settings()
	if err != nil || settings.Available || settings.Exists || settings.Trusted {
		t.Fatalf("Unexpected settings: %+v, %v", settings, err)
	}
	if _, err := r.Status(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := r.Init(t.Context(), w.RootPath, "main"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if settings, err := r.Settings(); err != nil || settings.Exists {
		t.Fatalf("Repository created without Git: %+v, %v", settings, err)
	}
}

func TestPorcelainConflictAndUnsafeFileMode(t *testing.T) {
	const entry = "# branch.oid (initial)\x00# branch.head main\x00# branch.ab +2 -1\x00" +
		"u UU N... 100644 100644 100644 100644 a b c конфликт.md\x00" +
		"1 .M N... 120000 120000 120000 a b ссылка.md\x00" +
		"? .env\x00? -файл [1].md\x00"
	got, err := parseStatus([]byte(entry))
	if err != nil || got.Head != "" || got.Branch != "main" || got.Ahead != 2 || got.Behind != 1 || len(got.Changes) != 4 {
		t.Fatalf("Unexpected status: %+v, %v", got, err)
	}
	if !got.Changes[0].Conflict || got.Changes[1].Allowed || got.Changes[2].Allowed || !got.Changes[3].Allowed {
		t.Fatalf("Unexpected changes: %+v", got.Changes)
	}
}
