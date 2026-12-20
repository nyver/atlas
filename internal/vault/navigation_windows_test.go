package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNavigationProfileStorageAndMutations(t *testing.T) {
	w, note := workspace(t, "# Запись\n")
	nav, err := w.ReadNavigation()
	if err != nil || nav.Revision != "" || len(nav.Searches) != 0 || len(nav.Favorites) != 0 {
		t.Fatalf("missing navigation: %+v, %v", nav, err)
	}
	if _, err := os.Stat(filepath.Join(w.DataDir, "navigation.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading created navigation.json: %v", err)
	}
	// Legacy layout stays readable and independent from navigation writes.
	putFile(t, filepath.Join(w.DataDir, "layout.json"),
		`{"schemaVersion":1,"tabs":[{"path":"Запись.md","mode":"read","previewScroll":0,"editorScroll":0}],"activePath":"Запись.md","sidebarWidth":300}`)
	if legacy := w.ReadLayout(); legacy.ActiveID != note.ID || len(legacy.Tabs) != 1 {
		t.Fatalf("legacy layout: %+v", legacy)
	}
	folder, err := w.Create(t.Context(), CreateInput{
		ParentID: w.RootID, Name: "Папка", OperationID: uuid.NewString(),
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := w.SaveSearch(SavedSearchInput{
		Name: " План работ ", Query: `"план работ" path:Команда status:готов`,
		ExactTag: "go", ScopeID: folder.ID,
	}, nav.Revision)
	if err != nil || len(saved.Searches) != 1 || saved.Searches[0].Name != "План работ" ||
		saved.Searches[0].ScopePath != "Папка" || saved.Searches[0].Query != `"план работ" path:Команда status:готов` {
		t.Fatalf("saved search: %+v, %v", saved, err)
	}
	id := saved.Searches[0].ID
	if _, err := uuid.Parse(id); err != nil {
		t.Fatalf("saved search id: %v", id)
	}
	if _, err := w.SaveSearch(SavedSearchInput{
		Name: "план РАБОТ", Query: "x", ScopeID: w.RootID,
	}, saved.Revision); !errors.Is(err, ErrNavigationTaken) {
		t.Fatalf("duplicate normalized name: %v", err)
	}
	if _, err := w.SaveSearch(SavedSearchInput{
		Name: "Пусто", Query: `"незакрытая`, ScopeID: w.RootID,
	}, saved.Revision); err == nil {
		t.Fatal("invalid query accepted")
	}
	if _, err := w.SaveSearch(SavedSearchInput{
		Name: "   ", Query: "x", ScopeID: w.RootID,
	}, saved.Revision); !errors.Is(err, ErrNavigationName) {
		t.Fatalf("empty name accepted: %v", err)
	}
	if _, err := w.SaveSearch(SavedSearchInput{
		Name: "Чужая", Query: "x", ScopeID: uuid.NewString(),
	}, saved.Revision); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("foreign scope accepted: %v", err)
	}
	if _, err := w.SaveSearch(SavedSearchInput{
		Name: "Чужая запись", ID: uuid.NewString(), Query: "x", ScopeID: w.RootID,
	}, saved.Revision); !errors.Is(err, ErrNavigationMissing) {
		t.Fatalf("foreign search id accepted: %v", err)
	}
	renamed, err := w.SaveSearch(SavedSearchInput{
		ID: id, Name: "Новое имя", Query: `"план работ" `, ScopeID: folder.ID,
	}, saved.Revision)
	if err != nil || len(renamed.Searches) != 1 || renamed.Searches[0].Name != "Новое имя" ||
		renamed.Searches[0].Query != `"план работ" ` || renamed.Searches[0].ScopePath != "Папка" {
		t.Fatalf("rename: %+v, %v", renamed, err)
	}
	if _, err := w.DeleteSearch(id, saved.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	deleted, err := w.DeleteSearch(id, renamed.Revision)
	if err != nil || len(deleted.Searches) != 0 {
		t.Fatalf("delete: %+v, %v", deleted, err)
	}

	// Favorites use file IDs and keep the literal path; repeated marks are idempotent.
	withFavorite, err := w.SetFavorite(note.ID, "", true, deleted.Revision)
	if err != nil || len(withFavorite.Favorites) != 1 || withFavorite.Favorites[0] != note.Path {
		t.Fatalf("favorite: %+v, %v", withFavorite, err)
	}
	again, err := w.SetFavorite(note.ID, "", true, withFavorite.Revision)
	if err != nil || len(again.Favorites) != 1 || again.Revision != withFavorite.Revision {
		t.Fatalf("repeat favorite: %+v, %v", again, err)
	}
	if _, err := w.SetFavorite("", note.Path, true, again.Revision); !errors.Is(err, ErrOperation) {
		t.Fatalf("favorite by path accepted: %v", err)
	}
	if _, err := w.SetFavorite(uuid.NewString(), "", true, again.Revision); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("foreign file id accepted: %v", err)
	}
	notePath := filepath.Join(w.RootPath, note.Path)
	if err := os.Remove(notePath); err != nil {
		t.Fatal(err)
	}
	removed, err := w.SetFavorite("", note.Path, false, again.Revision)
	if err != nil || len(removed.Favorites) != 0 {
		t.Fatalf("remove unavailable favorite: %+v, %v", removed, err)
	}
	putFile(t, notePath, "# Запись\n")

	// A search with an unavailable folder keeps its literal scope unless explicitly fixed.
	scoped, err := w.SaveSearch(SavedSearchInput{
		Name: "В папке", Query: "x", ScopeID: folder.ID,
	}, removed.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(w.RootPath, folder.Path)); err != nil {
		t.Fatal(err)
	}
	kept, err := w.SaveSearch(SavedSearchInput{
		ID: scoped.Searches[0].ID, Name: "В папке 2", Query: "x", ScopePath: "Папка",
	}, scoped.Revision)
	if err != nil || kept.Searches[0].ScopePath != "Папка" {
		t.Fatalf("preserved unavailable scope: %+v, %v", kept, err)
	}
	if _, err := w.SaveSearch(SavedSearchInput{
		ID: scoped.Searches[0].ID, Name: "В папке 2", Query: "x", ScopePath: "Другая",
	}, kept.Revision); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("unavailable scope changed silently: %v", err)
	}
	fixed, err := w.SaveSearch(SavedSearchInput{
		ID: scoped.Searches[0].ID, Name: "В папке 2", Query: "x", ScopeID: w.RootID,
	}, kept.Revision)
	if err != nil || fixed.Searches[0].ScopePath != "" {
		t.Fatalf("fix scope to root: %+v, %v", fixed, err)
	}

	// A damaged navigation file is rejected and never overwritten.
	filename := filepath.Join(w.DataDir, "navigation.json")
	putFile(t, filename, `{"schemaVersion":99,"revision":"x"}`)
	before, _ := os.ReadFile(filename)
	if _, err := w.ReadNavigation(); !errors.Is(err, ErrNavigation) {
		t.Fatalf("unknown version accepted: %v", err)
	}
	if _, err := w.SaveSearch(SavedSearchInput{
		Name: "Новый", Query: "x", ScopeID: w.RootID,
	}, fixed.Revision); !errors.Is(err, ErrNavigation) {
		t.Fatalf("damaged navigation overwritten: %v", err)
	}
	if after, _ := os.ReadFile(filename); string(after) != string(before) {
		t.Fatal("damaged navigation file changed")
	}
	putFile(t, filename, `{"schemaVersion":1,"revision":"r","searches":[{"id":"bad"}],"favorites":[]}`)
	if _, err := w.ReadNavigation(); !errors.Is(err, ErrNavigation) {
		t.Fatalf("malformed navigation accepted: %v", err)
	}

	// Write failure leaves the previous file intact.
	putFile(t, filename, `{"schemaVersion":1,"revision":"r","searches":[],"favorites":[]}`)
	if _, err := w.SaveSearch(SavedSearchInput{
		Name: "Успешная", Query: "x", ScopeID: w.RootID,
	}, "r"); err != nil {
		t.Fatalf("valid navigation write: %v", err)
	}
	valid, _ := os.ReadFile(filename)
	if err := os.Chmod(filename, 0444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filename, 0644) })
	_, readErr := w.ReadNavigation()
	if readErr != nil {
		// The permission model can also make reading fail; in that case the
		// storage rejects the update without losing the original bytes.
		if _, err := w.SaveSearch(SavedSearchInput{
			Name: "После сбоя", Query: "x", ScopeID: w.RootID,
		}, "r"); err == nil {
			t.Fatal("write to unreadable navigation succeeded")
		}
	} else {
		currentRevision, _ := w.ReadNavigation()
		if _, err := w.SaveSearch(SavedSearchInput{
			Name: "После сбоя", Query: "x", ScopeID: w.RootID,
		}, currentRevision.Revision); err == nil {
			t.Fatal("write to read-only navigation succeeded")
		}
	}
	afterFailure, _ := os.ReadFile(filename)
	if string(afterFailure) != string(valid) && !strings.Contains(string(afterFailure), `"revision":"r"`) {
		t.Fatalf("failed write damaged navigation: %s", afterFailure)
	}
}
