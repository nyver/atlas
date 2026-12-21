package vault

import (
	"encoding/json"
	"fmt"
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

func TestExtendedLayoutRoundTripAndCompatibility(t *testing.T) {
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
			{FileID: second.ID, Mode: "split", PreviewScroll: 20, EditorScroll: 10},
		},
		Areas: []LayoutArea{
			{ID: "left", ViewKeys: []string{"v1"}, ActiveKey: "v1", Size: 0.6},
			{ID: "right", ViewKeys: []string{"v2", "v3"}, ActiveKey: "v3", Size: 1.4},
		},
		Views: []LayoutView{
			{ID: "v1", FileID: note.ID, Mode: "edit", Cursor: 2, SelectionAnchor: 1, GroupID: "g1"},
			{ID: "v2", FileID: second.ID, Mode: "split", PreviewScroll: 20, EditorScroll: 10},
			{ID: "v3", FileID: second.ID, Mode: "read", GroupID: "g2"},
		},
		Groups: []LayoutGroup{
			{ID: "g1", AreaID: "left", Name: "Клиент"},
			{ID: "g2", AreaID: "right", Name: "Сервер", Collapsed: true},
		},
		Windows: []LayoutWindow{
			{ID: "w1", FileID: note.ID, X: 100, Y: 80, Width: 900, Height: 700},
		},
		FocusedAreaID: "right", ActiveViewID: "v3",
	}
	if err := w.WriteLayout(layout); err != nil {
		t.Fatal(err)
	}
	restored := w.ReadLayout()
	if restored.LimitedRestore || restored.FocusedAreaID != "right" || restored.ActiveViewID != "v3" {
		t.Fatalf("extended placement not restored: %+v", restored)
	}
	if len(restored.Areas) != 2 || !slices.Equal(restored.Areas[1].ViewKeys, []string{"v2", "v3"}) ||
		restored.Areas[1].Size != 1.4 || len(restored.Views) != 3 || restored.Views[0].GroupID != "g1" {
		t.Fatalf("areas/views not restored: %+v", restored)
	}
	if len(restored.Groups) != 2 || !restored.Groups[1].Collapsed || len(restored.Windows) != 1 ||
		restored.Windows[0].Width != 900 {
		t.Fatalf("groups/windows not restored: %+v", restored)
	}
	// The flat projection remains version 2 with one entry per unique document.
	var flat struct {
		Version int `json:"schemaVersion"`
		Tabs    []struct {
			Path string `json:"path"`
		} `json:"tabs"`
	}
	if err := ReadJSON(filepath.Join(w.DataDir, "layout.json"), &flat); err != nil || flat.Version != 2 || len(flat.Tabs) != 2 {
		t.Fatalf("flat projection: %+v, %v", flat, err)
	}
	var detail struct {
		Version    int    `json:"schemaVersion"`
		ProfileID  string `json:"profileId"`
		Projection string `json:"projection"`
	}
	if err := ReadJSON(filepath.Join(w.DataDir, "layout-detail.json"), &detail); err != nil ||
		detail.Version != 1 || detail.ProfileID != w.VaultID || detail.Projection == "" {
		t.Fatalf("detail header: %+v, %v", detail, err)
	}
	// A v1 flat file without extended data restores into one synthesized area.
	if err := os.Remove(filepath.Join(w.DataDir, "layout-detail.json")); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w.DataDir, "layout.json"), `{"schemaVersion":1,"tabs":[{"path":"Запись.md","mode":"edit","previewScroll":1,"editorScroll":2}],"activePath":"Запись.md","sidebarWidth":300}`)
	v1 := w.ReadLayout()
	if v1.LimitedRestore || len(v1.Tabs) != 1 || len(v1.Areas) != 1 || len(v1.Views) != 1 ||
		v1.FocusedAreaID != "main" || v1.ActiveViewID != v1.Views[0].ID || v1.Views[0].FileID != note.ID {
		t.Fatalf("v1 fallback projection: %+v", v1)
	}
	// A v2 flat file without detail is valid as well.
	putFile(t, filepath.Join(w.DataDir, "layout.json"), `{"schemaVersion":2,"tabs":[{"path":"Запись.md","mode":"edit","previewScroll":1,"editorScroll":2,"cursor":3}],"activePath":"Запись.md","sidebarWidth":300,"assistantDraft":{"question":"","mode":"question"}}`)
	v2 := w.ReadLayout()
	if v2.LimitedRestore || len(v2.Views) != 1 || v2.Views[0].Cursor != 3 {
		t.Fatalf("v2 fallback projection: %+v", v2)
	}
}

func TestLayoutLimitCountsUniqueTabsBeforeWriting(t *testing.T) {
	w, note := workspace(t, "# Note\n")
	base := Layout{
		SidebarWidth: 300, AssistantWidth: 360, ActiveID: note.ID,
		Tabs: []ViewTab{{FileID: note.ID, Mode: "edit"}},
	}
	if err := w.WriteLayout(base); err != nil {
		t.Fatal(err)
	}
	flatPath := filepath.Join(w.DataDir, "layout.json")
	detailPath := filepath.Join(w.DataDir, "layout-detail.json")
	flatBefore, _ := os.ReadFile(flatPath)
	detailBefore, _ := os.ReadFile(detailPath)
	views := make([]LayoutView, 0, 41)
	tabs := make([]ViewTab, 0, 41)
	for i := 0; i < 41; i++ {
		name := fmt.Sprintf("Many-%02d.md", i)
		putFile(t, filepath.Join(w.RootPath, name), "# Many\n")
		node, err := w.lookup(name)
		if err != nil {
			t.Fatal(err)
		}
		views = append(views, LayoutView{ID: fmt.Sprintf("view-%02d", i), FileID: node.ID, Mode: "read"})
		tabs = append(tabs, ViewTab{FileID: node.ID, Mode: "read"})
	}
	tooMany := Layout{SidebarWidth: 300, AssistantWidth: 360, Tabs: tabs, Views: views}
	if err := w.WriteLayout(tooMany); err != ErrExceeded {
		t.Fatalf("expected ErrExceeded, got %v", err)
	}
	flatAfter, _ := os.ReadFile(flatPath)
	detailAfter, _ := os.ReadFile(detailPath)
	if string(flatAfter) != string(flatBefore) || string(detailAfter) != string(detailBefore) {
		t.Fatal("failed limit check changed layout files")
	}
	// Duplicate representations of the same document do not consume the limit.
	// Forty unique documents succeed even when one document has several views.
	putFile(t, filepath.Join(w.RootPath, "Dup.md"), "# Dup\n")
	dup, err := w.lookup("Dup.md")
	if err != nil {
		t.Fatal(err)
	}
	forty := Layout{SidebarWidth: 300, AssistantWidth: 360, Tabs: tabs[:40]}
	if err := w.WriteLayout(forty); err != nil {
		t.Fatalf("40 unique tabs rejected: %v", err)
	}
	duplicated := Layout{SidebarWidth: 300, AssistantWidth: 360, Tabs: []ViewTab{{FileID: dup.ID, Mode: "read"}},
		Views: []LayoutView{
			{ID: "a", FileID: dup.ID, Mode: "read"},
			{ID: "b", FileID: dup.ID, Mode: "read"},
		},
		Areas: []LayoutArea{{ID: "main", ViewKeys: []string{"a", "b"}, ActiveKey: "a", Size: 1}},
	}
	if err := w.WriteLayout(duplicated); err != nil {
		t.Fatalf("duplicate views of one tab rejected: %v", err)
	}
	if restored := w.ReadLayout(); len(restored.Views) != 2 || len(restored.Tabs) != 1 {
		t.Fatalf("duplicate views layout: %+v", restored)
	}
}

func TestLayoutWriteFailureBetweenFilesFallsBackToFlat(t *testing.T) {
	w, note := workspace(t, "# Note\n")
	putFile(t, filepath.Join(w.RootPath, "Second.md"), "# Second\n")
	second, _ := w.lookup("Second.md")
	first := Layout{
		SidebarWidth: 300, AssistantWidth: 360, ActiveID: note.ID,
		Tabs:  []ViewTab{{FileID: note.ID, Mode: "edit"}},
		Areas: []LayoutArea{{ID: "main", ViewKeys: []string{"v1"}, ActiveKey: "v1", Size: 1}},
		Views: []LayoutView{{ID: "v1", FileID: note.ID, Mode: "edit"}},
	}
	if err := w.WriteLayout(first); err != nil {
		t.Fatal(err)
	}
	detailPath := filepath.Join(w.DataDir, "layout-detail.json")
	detailBefore, _ := os.ReadFile(detailPath)
	original := w.writeLayoutFile
	w.writeLayoutFile = func(filename string, value any) error {
		if filepath.Base(filename) == "layout-detail.json" {
			return os.ErrPermission
		}
		return WriteJSON(filename, value)
	}
	secondLayout := Layout{
		SidebarWidth: 310, AssistantWidth: 360, ActiveID: second.ID,
		Tabs: []ViewTab{{FileID: second.ID, Mode: "split", PreviewScroll: 5, EditorScroll: 7}},
	}
	err := w.WriteLayout(secondLayout)
	w.writeLayoutFile = original
	if err == nil {
		t.Fatal("detail write failure was not reported")
	}
	restored := w.ReadLayout()
	if !restored.LimitedRestore || len(restored.Tabs) != 1 || restored.Tabs[0].FileID != second.ID ||
		len(restored.Areas) != 1 || restored.Areas[0].ID != "main" || len(restored.Views) != 1 {
		t.Fatalf("expected verified flat fallback, got %+v", restored)
	}
	detailAfter, _ := os.ReadFile(detailPath)
	if string(detailAfter) != string(detailBefore) {
		t.Fatal("damaged detail was overwritten during read")
	}
	// Failure of the flat write leaves both the old flat and detail intact.
	w.writeLayoutFile = func(filename string, value any) error {
		if filepath.Base(filename) == "layout.json" {
			return os.ErrPermission
		}
		return WriteJSON(filename, value)
	}
	if err := w.WriteLayout(first); err == nil {
		t.Fatal("flat write failure was not reported")
	}
	w.writeLayoutFile = original
	afterFlatFailure := w.ReadLayout()
	if len(afterFlatFailure.Tabs) != 1 || afterFlatFailure.Tabs[0].FileID != second.ID {
		t.Fatalf("flat write failure changed the saved layout: %+v", afterFlatFailure)
	}
}

func TestLayoutRejectsForeignAndDamagedDetail(t *testing.T) {
	w, note := workspace(t, "# Note\n")
	layout := Layout{
		SidebarWidth: 300, AssistantWidth: 360, ActiveID: note.ID,
		Tabs: []ViewTab{{FileID: note.ID, Mode: "edit"}},
	}
	if err := w.WriteLayout(layout); err != nil {
		t.Fatal(err)
	}
	detailPath := filepath.Join(w.DataDir, "layout-detail.json")
	var detail map[string]any
	if err := ReadJSON(detailPath, &detail); err != nil {
		t.Fatal(err)
	}
	foreign := cloneJSONMap(detail)
	foreign["profileId"] = "another-profile"
	if err := WriteJSON(detailPath, foreign); err != nil {
		t.Fatal(err)
	}
	foreignData, _ := os.ReadFile(detailPath)
	restored := w.ReadLayout()
	if !restored.LimitedRestore || len(restored.Tabs) != 1 || len(restored.Areas) != 1 || restored.Areas[0].ID != "main" {
		t.Fatalf("foreign detail accepted: %+v", restored)
	}
	if after, _ := os.ReadFile(detailPath); string(after) != string(foreignData) {
		t.Fatal("foreign detail was overwritten by read")
	}
	putFile(t, detailPath, `{"schemaVersion":1,"profileId":"`+w.VaultID+`","projection":"bad"`)
	damaged, _ := os.ReadFile(detailPath)
	damagedRestored := w.ReadLayout()
	if !damagedRestored.LimitedRestore || len(damagedRestored.Tabs) != 1 || len(damagedRestored.Areas) != 1 {
		t.Fatalf("damaged detail accepted: %+v", damagedRestored)
	}
	if after, _ := os.ReadFile(detailPath); string(after) != string(damaged) {
		t.Fatal("damaged detail was overwritten by read")
	}
}

func cloneJSONMap(source map[string]any) map[string]any {
	data, _ := json.Marshal(source)
	var result map[string]any
	_ = json.Unmarshal(data, &result)
	return result
}
