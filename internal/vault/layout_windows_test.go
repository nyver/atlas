package vault

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLivePreviewLayout(t *testing.T) {
	w, note := workspace(t, "# Note\n")
	filename := filepath.Join(w.DataDir, "layout.json")
	putFile(t, filename, `{"schemaVersion":1,"tabs":[{"path":"Запись.md","mode":"split","previewScroll":143,"editorScroll":76}],"activePath":"Запись.md","sidebarWidth":300}`)
	existing := w.ReadLayout()
	if existing.ActiveID != note.ID || !slices.Equal(existing.Tabs, []ViewTab{{note.ID, "split", 143, 76}}) {
		t.Fatalf("old layout: %+v", existing)
	}

	putFile(t, filepath.Join(w.RootPath, "Scheme.mmd"), "graph TD\n")
	scheme, err := w.lookup("Scheme.mmd")
	if err != nil {
		t.Fatal(err)
	}
	existing.Tabs[0].Mode = "live"
	existing.Tabs = append(existing.Tabs, ViewTab{FileID: scheme.ID, Mode: "live"})
	if err := w.WriteLayout(existing); err != nil {
		t.Fatal(err)
	}
	restored := w.ReadLayout()
	want := []ViewTab{{note.ID, "live", 143, 76}, {FileID: scheme.ID, Mode: "edit"}}
	if restored.ActiveID != note.ID || !slices.Equal(restored.Tabs, want) {
		t.Fatalf("restored layout: %+v", restored)
	}
	var legacy struct {
		Version int `json:"schemaVersion"`
		Tabs    []struct {
			Mode string `json:"mode"`
		} `json:"tabs"`
	}
	if err := ReadJSON(filename, &legacy); err != nil || legacy.Version != 1 || len(legacy.Tabs) != 2 || legacy.Tabs[0].Mode != "edit" {
		t.Fatalf("legacy read: %+v, %v", legacy, err)
	}

	notePath := filepath.Join(w.RootPath, note.Path)
	if err := os.Chmod(notePath, 0444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(notePath, 0644); err != nil {
			t.Error(err)
		}
	})
	if tabs := w.ReadLayout().Tabs; len(tabs) != 2 || tabs[0].Mode != "read" {
		t.Fatalf("read-only restoration: %+v", tabs)
	}
}
