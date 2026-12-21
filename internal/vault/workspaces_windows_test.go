package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func namedLayout(note Node, fileID string) Layout {
	return Layout{
		SidebarWidth: 300, AssistantWidth: 360, ActiveID: fileID,
		Tabs:          []ViewTab{{FileID: fileID, Mode: "edit", Cursor: 2, SelectionAnchor: 1}},
		Areas:         []LayoutArea{{ID: "main", ViewKeys: []string{"v1"}, ActiveKey: "v1", Size: 1}},
		Views:         []LayoutView{{ID: "v1", FileID: fileID, AreaID: "main", Mode: "edit", Cursor: 2, SelectionAnchor: 1}},
		FocusedAreaID: "main", ActiveViewID: "v1",
	}
}

func TestNamedWorkspaceNamesAndRevisionConflicts(t *testing.T) {
	w, note := workspace(t, "# Note\n")
	base := namedLayout(note, note.ID)
	if _, err := w.NamedWorkspaceSave("   ", base, ""); !errors.Is(err, ErrWorkspaceName) {
		t.Fatalf("empty name accepted: %v", err)
	}
	saved, err := w.NamedWorkspaceSave("Проект", base, "")
	if err != nil || saved.Name != "Проект" || saved.Revision == "" || saved.Layout.ActiveID != note.ID {
		t.Fatalf("save failed: %+v %v", saved, err)
	}
	if _, err := w.NamedWorkspaceSave("проект", base, ""); !errors.Is(err, ErrWorkspaceTaken) {
		t.Fatalf("occupied name accepted: %v", err)
	}
	if _, err := w.NamedWorkspaceSave("Проект", base, "sha256:old"); !errors.Is(err, ErrWorkspaceStale) {
		t.Fatalf("stale update accepted: %v", err)
	}
	second, err := w.NamedWorkspaceSave("Второй", base, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.NamedWorkspaceRename("Второй", "ПРОЕКТ", second.Revision); !errors.Is(err, ErrWorkspaceTaken) {
		t.Fatalf("rename to occupied name accepted: %v", err)
	}
	renamed, err := w.NamedWorkspaceRename("Второй", "Работа", second.Revision)
	if err != nil || renamed.Name != "Работа" || renamed.Revision == second.Revision {
		t.Fatalf("rename failed: %+v %v", renamed, err)
	}
	if _, err := w.NamedWorkspaceRename("Работа", "Новое", second.Revision); !errors.Is(err, ErrWorkspaceStale) {
		t.Fatalf("rename with old revision accepted: %v", err)
	}
	if err := w.NamedWorkspaceDelete("Работа", second.Revision); !errors.Is(err, ErrWorkspaceStale) {
		t.Fatalf("delete with old revision accepted: %v", err)
	}
	if err := w.NamedWorkspaceDelete("Работа", renamed.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := w.NamedWorkspaceOpen("Работа"); !errors.Is(err, ErrWorkspaceAbsent) {
		t.Fatalf("deleted workspace still opens: %v", err)
	}
	list, err := w.NamedWorkspaceList()
	if err != nil || len(list) != 1 || list[0].Name != "Проект" {
		t.Fatalf("list failed: %+v %v", list, err)
	}
	// A second profile keeps its own independent list.
	_, otherNote := workspace(t, "# Other\n")
	other := &Workspace{VaultID: w.VaultID, DataDir: t.TempDir(), nodes: map[string]Node{otherNote.ID: otherNote},
		byPath: map[string]string{strings.ToLower(otherNote.Path): otherNote.ID}}
	if _, err := other.NamedWorkspaceSave("Проект", namedLayout(otherNote, otherNote.ID), ""); err != nil {
		t.Fatalf("profile isolation save: %v", err)
	}
	if list, err := other.NamedWorkspaceList(); err != nil || len(list) != 1 || list[0].Name != "Проект" {
		t.Fatalf("other profile list: %+v %v", list, err)
	}
}

func TestNamedWorkspaceParallelSaveKeepsOneRevision(t *testing.T) {
	w, note := workspace(t, "# Note\n")
	base := namedLayout(note, note.ID)
	saved, err := w.NamedWorkspaceSave("Общий", base, "")
	if err != nil {
		t.Fatal(err)
	}
	layouts := []Layout{base, base}
	layouts[0].SidebarWidth = 310
	layouts[1].SidebarWidth = 320
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i := range layouts {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, results[index] = w.NamedWorkspaceSave("Общий", layouts[index], saved.Revision)
		}(i)
	}
	wg.Wait()
	success := 0
	stale := 0
	for _, err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrWorkspaceStale) {
			stale++
		} else {
			t.Fatalf("unexpected parallel result: %v", err)
		}
	}
	if success != 1 || stale != 1 {
		t.Fatalf("parallel save results: %v", results)
	}
	list, err := w.NamedWorkspaceList()
	if err != nil || len(list) != 1 || (list[0].Layout.SidebarWidth != 310 && list[0].Layout.SidebarWidth != 320) {
		t.Fatalf("final workspace state: %+v %v", list, err)
	}
	raw, err := os.ReadFile(filepath.Join(w.DataDir, "workspaces.json"))
	if err != nil || !strings.Contains(string(raw), `"schemaVersion":1`) {
		t.Fatalf("stored named workspace file: %q %v", raw, err)
	}
}

func TestNamedWorkspaceMissingPathsAndDraftIsolation(t *testing.T) {
	w, note := workspace(t, "# Note\n")
	putFile(t, filepath.Join(w.RootPath, "Second.md"), "# Second\n")
	second, err := w.lookup("Second.md")
	if err != nil {
		t.Fatal(err)
	}
	layout := Layout{
		SidebarWidth: 300, AssistantWidth: 360, ActiveID: second.ID,
		Tabs: []ViewTab{
			{FileID: note.ID, Mode: "edit", Cursor: 2, SelectionAnchor: 1},
			{FileID: second.ID, Mode: "split", PreviewScroll: 5, EditorScroll: 7},
		},
		Areas: []LayoutArea{
			{ID: "left", ViewKeys: []string{"v1"}, ActiveKey: "v1", Size: 0.5},
			{ID: "right", ViewKeys: []string{"v2"}, ActiveKey: "v2", Size: 1.5},
		},
		Views: []LayoutView{
			{ID: "v1", FileID: note.ID, AreaID: "left", Mode: "edit", Cursor: 2, SelectionAnchor: 1, GroupID: "g1"},
			{ID: "v2", FileID: second.ID, AreaID: "right", Mode: "split", PreviewScroll: 5, EditorScroll: 7},
		},
		Groups:        []LayoutGroup{{ID: "g1", AreaID: "left", Name: "Клиент"}},
		Windows:       []LayoutWindow{{ID: "w1", FileID: second.ID, X: 20, Y: 30, Width: 900, Height: 700}},
		FocusedAreaID: "right", ActiveViewID: "v2",
		AssistantDraft: AssistantDraft{Question: "SECRET-ASSISTANT-QUESTION", Mode: "review"},
	}
	doc, err := w.Read(note.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PutDraft(DraftInput{FileID: note.ID, BaseRevision: doc.Revision,
		Text: "SECRET-DRAFT-TEXT", EditSeq: 1}); err != nil {
		t.Fatal(err)
	}
	saved, err := w.NamedWorkspaceSave("Работа", layout, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(w.DataDir, "workspaces.json"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, secret := range []string{"SECRET-DRAFT-TEXT", "SECRET-ASSISTANT-QUESTION", "# Note", "# Second"} {
		if strings.Contains(text, secret) {
			t.Fatalf("named workspace leaked %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, `"path":"Second.md"`) || strings.Contains(text, second.ID) {
		t.Fatalf("named workspace must store relative paths, not node IDs: %s", text)
	}
	if err := os.Remove(filepath.Join(w.RootPath, "Second.md")); err != nil {
		t.Fatal(err)
	}
	opened, err := w.NamedWorkspaceOpen("Работа")
	if err != nil {
		t.Fatal(err)
	}
	if len(opened.Layout.Missing) != 1 || opened.Layout.Missing[0] != "Second.md" ||
		len(opened.Layout.Tabs) != 1 || opened.Layout.Tabs[0].FileID != note.ID ||
		len(opened.Layout.Views) != 1 || len(opened.Layout.Areas) != 1 || len(opened.Layout.Windows) != 0 {
		t.Fatalf("partially available workspace: %+v", opened.Layout)
	}
	if opened.Layout.ActiveID != note.ID || opened.Layout.ActiveViewID != "v1" || opened.Layout.FocusedAreaID != "left" {
		t.Fatalf("active fallback incorrect: %+v", opened.Layout)
	}
	putFile(t, filepath.Join(w.RootPath, "Second.md"), "# Second restored\n")
	full, err := w.NamedWorkspaceOpen("Работа")
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Layout.Missing) != 0 || len(full.Layout.Views) != 2 || len(full.Layout.Areas) != 2 ||
		len(full.Layout.Windows) != 1 || full.Layout.ActiveViewID != "v2" || full.Layout.FocusedAreaID != "right" ||
		full.Layout.Views[1].FileID == second.ID {
		t.Fatalf("full workspace was not restored after the file returned: %+v", full.Layout)
	}
	if saved.Revision == "" || full.Revision != saved.Revision {
		t.Fatalf("revision changed on read: %q != %q", full.Revision, saved.Revision)
	}
}
