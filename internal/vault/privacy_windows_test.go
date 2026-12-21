package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/testutil"
)

func privacyFixture(t *testing.T) (string, string, *Workspace) {
	t.Helper()
	root, profile := t.TempDir(), testutil.TempProfile(t)
	for _, dir := range []string{"Личное/Секреты", "Личноесть", "Публичное"} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, note := range []string{"Личное/Секреты/тайна.md", "Личное/заметка.md", "Личноесть/открытая.md", "Публичное/план.md"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(note)), []byte("# Заметка\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	w, err := Open(root, "vault-id", profile)
	if err != nil {
		t.Fatal(err)
	}
	return root, profile, w
}

func TestPrivacyEmptyProfileAndReopen(t *testing.T) {
	root, profile, w := privacyFixture(t)
	state, err := w.ReadPrivacy()
	if err != nil || state.Configured || state.Revision != "" || len(state.Folders) != 0 || state.NeedsReview {
		t.Fatalf("empty profile state: %+v, %v", state, err)
	}
	if _, err := os.Stat(filepath.Join(profile, "privacy.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading created privacy file: %v", err)
	}
	node, err := w.Lookup("Личное")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.AddPrivateFolder(node.ID, "wrong-revision"); !errors.Is(err, ErrPrivacyRevision) {
		t.Fatalf("wrong revision accepted: %v", err)
	}
	added, err := w.AddPrivateFolder(node.ID, "")
	if err != nil || !added.Configured || len(added.Folders) != 1 || added.Folders[0].Path != "Личное" || !added.Folders[0].Available {
		t.Fatalf("add folder: %+v, %v", added, err)
	}
	// Duplicate add is idempotent and keeps the revision.
	again, err := w.AddPrivateFolder(node.ID, added.Revision)
	if err != nil || again.Revision != added.Revision {
		t.Fatalf("idempotent add: %+v, %v", again, err)
	}
	// Reopen in a fresh workspace: the rule persists and matches subtrees only.
	reopened, err := Open(root, "vault-id", profile)
	if err != nil {
		t.Fatal(err)
	}
	read, err := reopened.ReadPrivacy()
	if err != nil || read.Revision != added.Revision || len(read.Folders) != 1 || !read.Covers("Личное/Секреты/тайна.md") ||
		!read.Covers("личное/заметка.md") || read.Covers("Личноесть/открытая.md") || !strings.EqualFold(read.Folders[0].Path, "Личное") {
		t.Fatalf("reopened privacy: %+v, %v", read, err)
	}
	// Another profile with the same folder names is independent.
	otherRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(otherRoot, "Личное"), 0700); err != nil {
		t.Fatal(err)
	}
	other, err := Open(otherRoot, "other-vault", testutil.TempProfile(t))
	if err != nil {
		t.Fatal(err)
	}
	otherState, err := other.ReadPrivacy()
	if err != nil || otherState.Configured || len(otherState.Folders) != 0 {
		t.Fatalf("second profile inherited rules: %+v, %v", otherState, err)
	}
	if otherState.Covers("Личное/Секреты/тайна.md") {
		t.Fatal("other profile unexpectedly excluded its folder")
	}
}

func TestPrivacyRemovedFolderAndReplacedFolderRequireReview(t *testing.T) {
	root, profile, w := privacyFixture(t)
	personal, _ := w.Lookup("Личное")
	added, err := w.AddPrivateFolder(personal.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// Removed folder: state needs explicit review; export blocker reports it.
	if err := os.RemoveAll(filepath.Join(root, "Личное")); err != nil {
		t.Fatal(err)
	}
	missing, err := w.ReadPrivacy()
	if err != nil || !missing.NeedsReview || len(missing.Folders) != 1 || missing.Folders[0].Available ||
		missing.Folders[0].Problem != "missing" {
		t.Fatalf("missing folder state: %+v, %v", missing, err)
	}
	if !errors.Is(PrivacyBlockingError(missing), ErrPrivacyReview) {
		t.Fatalf("missing folder did not block export: %v", PrivacyBlockingError(missing))
	}
	if _, err := w.RebindPrivateFolder("Личное", added.Revision); err == nil {
		t.Fatal("rebind accepted missing folder")
	}
	removed, err := w.RemovePrivateFolder("Личное", added.Revision)
	if err != nil || removed.NeedsReview || len(removed.Folders) != 0 || removed.Revision == added.Revision {
		t.Fatalf("remove missing rule: %+v, %v", removed, err)
	}
	if PrivacyBlockingError(removed) != nil {
		t.Fatal("removed rule still blocks export")
	}
	// Recreate and rebind: a new directory at the same path is a different
	// object and must not be silently treated as the old private folder.
	if err := os.MkdirAll(filepath.Join(root, "Личное"), 0700); err != nil {
		t.Fatal(err)
	}
	w2, err := Open(root, "vault-id", profile)
	if err != nil {
		t.Fatal(err)
	}
	personal2, err := w2.Lookup("Личное")
	if err != nil {
		t.Fatal(err)
	}
	added2, err := w2.AddPrivateFolder(personal2.ID, removed.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "Личное")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "Личное"), 0700); err != nil {
		t.Fatal(err)
	}
	replaced, err := w2.ReadPrivacy()
	if err != nil || !replaced.NeedsReview || replaced.Folders[0].Problem != "changed" {
		t.Fatalf("replaced folder state: %+v, %v", replaced, err)
	}
	// Reset the workspace cache for the recreated path so directory() checks
	// the real new identity through the fresh pinned path.
	w3, err := Open(root, "vault-id", profile)
	if err != nil {
		t.Fatal(err)
	}
	rebound, err := w3.RebindPrivateFolder("Личное", added2.Revision)
	if err != nil || rebound.NeedsReview || !rebound.Folders[0].Available || rebound.Revision == added2.Revision {
		t.Fatalf("rebind replaced folder: %+v, %v", rebound, err)
	}
}

func TestPrivacyDamagedSettingsAndExplicitReset(t *testing.T) {
	_, profile, w := privacyFixture(t)
	for name, raw := range map[string]string{
		"invalid json":   `{"schemaVersion":1,"revision":"r","folders":[`,
		"newer version":  `{"schemaVersion":2,"revision":"r","folders":[]}`,
		"duplicate rule": `{"schemaVersion":1,"revision":"r","folders":[{"path":"Личное","identity":"a"},{"path":"личное","identity":"b"}]}`,
		"bad path":       `{"schemaVersion":1,"revision":"r","folders":[{"path":"../escape","identity":"a"}]}`,
		"missing id":     `{"schemaVersion":1,"revision":"r","folders":[{"path":"Личное","identity":""}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(profile, "privacy.json"), []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := w.ReadPrivacy(); !errors.Is(err, ErrPrivacy) {
				t.Fatalf("damaged settings accepted: %v", err)
			}
			if _, err := w.AddPrivateFolder(w.RootID, ""); !errors.Is(err, ErrPrivacy) {
				t.Fatalf("damaged settings overwritten by add: %v", err)
			}
			if _, err := w.ResetPrivacy(false); !errors.Is(err, ErrOperation) {
				t.Fatalf("reset without confirmation: %v", err)
			}
			entries, err := os.ReadDir(profile)
			if err != nil {
				t.Fatal(err)
			}
			backups := 0
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "privacy.json.damaged-") {
					backups++
				}
			}
			reset, err := w.ResetPrivacy(true)
			if err != nil || reset.Folders == nil || len(reset.Folders) != 0 || reset.NeedsReview || !reset.Configured {
				t.Fatalf("explicit reset: %+v, %v", reset, err)
			}
			entries, _ = os.ReadDir(profile)
			after := 0
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), "privacy.json.damaged-") {
					after++
				}
			}
			if after != backups+1 {
				t.Fatalf("damaged file was not preserved: before=%d after=%d", backups, after)
			}
			fresh, err := w.ReadPrivacy()
			if err != nil || fresh.Revision != reset.Revision || len(fresh.Folders) != 0 {
				t.Fatalf("read after reset: %+v, %v", fresh, err)
			}
		})
	}
}
