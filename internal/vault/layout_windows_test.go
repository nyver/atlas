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
	wantOld := []ViewTab{{FileID: note.ID, Mode: "split", PreviewScroll: 143, EditorScroll: 76}}
	if existing.ActiveID != note.ID || !slices.Equal(existing.Tabs, wantOld) ||
		existing.AssistantDraft != (AssistantDraft{Mode: "question"}) {
		t.Fatalf("old layout: %+v", existing)
	}

	putFile(t, filepath.Join(w.RootPath, "Scheme.mmd"), "graph TD\n")
	scheme, err := w.lookup("Scheme.mmd")
	if err != nil {
		t.Fatal(err)
	}
	existing.Tabs[0].Mode = "live"
	existing.Tabs[0].Cursor = 3
	existing.Tabs[0].SelectionAnchor = 1
	existing.Tabs = append(existing.Tabs, ViewTab{FileID: scheme.ID, Mode: "live"})
	existing.AssistantDraft = AssistantDraft{Question: "неотправленный вопрос", Mode: "review"}
	if err := w.WriteLayout(existing); err != nil {
		t.Fatal(err)
	}
	restored := w.ReadLayout()
	want := []ViewTab{
		{FileID: note.ID, Mode: "live", PreviewScroll: 143, EditorScroll: 76, Cursor: 3, SelectionAnchor: 1},
		{FileID: scheme.ID, Mode: "edit"},
	}
	if restored.ActiveID != note.ID || !slices.Equal(restored.Tabs, want) ||
		restored.AssistantDraft != (AssistantDraft{Question: "неотправленный вопрос", Mode: "review"}) {
		t.Fatalf("restored layout: %+v", restored)
	}
	var legacy struct {
		Version int `json:"schemaVersion"`
		Tabs    []struct {
			Mode string `json:"mode"`
		} `json:"tabs"`
	}
	if err := ReadJSON(filename, &legacy); err != nil || legacy.Version != 2 || len(legacy.Tabs) != 2 || legacy.Tabs[0].Mode != "edit" {
		t.Fatalf("v2 read: %+v, %v", legacy, err)
	}

	// A v1 file keeps working without cursor or assistant draft fields.
	putFile(t, filename, `{"schemaVersion":1,"tabs":[{"path":"Запись.md","mode":"edit","previewScroll":1,"editorScroll":2}],"activePath":"Запись.md","sidebarWidth":300}`)
	legacyRestored := w.ReadLayout()
	if len(legacyRestored.Tabs) != 1 || legacyRestored.Tabs[0].Cursor != 0 || legacyRestored.Tabs[0].SelectionAnchor != 0 ||
		legacyRestored.AssistantDraft != (AssistantDraft{Mode: "question"}) {
		t.Fatalf("v1 defaults: %+v", legacyRestored)
	}
	// A truncated layout is rejected as a whole.
	putFile(t, filename, `{"schemaVersion":2,"tabs":[{"path":"Запись.md"`)
	if broken := w.ReadLayout(); len(broken.Tabs) != 0 || broken.ActiveID != "" ||
		broken.AssistantDraft != (AssistantDraft{Mode: "question"}) {
		t.Fatalf("damaged layout accepted: %+v", broken)
	}
	// Cursor outside the allowed range skips the tab; write refuses to persist it.
	putFile(t, filename, `{"schemaVersion":2,"tabs":[{"path":"Запись.md","mode":"edit","cursor":5242881,"editorScroll":0,"previewScroll":0}],"sidebarWidth":300,"assistantDraft":{"question":"","mode":"question"}}`)
	if outOfRange := w.ReadLayout(); len(outOfRange.Tabs) != 0 {
		t.Fatalf("out-of-range cursor restored: %+v", outOfRange)
	}
	bad := Layout{SidebarWidth: 300, AssistantWidth: 360, Tabs: []ViewTab{{FileID: note.ID, Mode: "edit", Cursor: -1}}}
	if err := w.WriteLayout(bad); err != nil {
		t.Fatal(err)
	}
	if saved := w.ReadLayout(); len(saved.Tabs) != 0 {
		t.Fatalf("invalid cursor persisted: %+v", saved)
	}
	if err := w.WriteLayout(Layout{SidebarWidth: 300, AssistantWidth: 360, AssistantDraft: AssistantDraft{Mode: "unknown"}}); err != ErrOperation {
		t.Fatalf("invalid assistant mode: %v", err)
	}
	if err := w.WriteLayout(existing); err != nil {
		t.Fatal(err)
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
