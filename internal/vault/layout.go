package vault

import (
	"errors"
	"io/fs"
	"path/filepath"
)

type ViewTab struct {
	FileID        string `json:"fileId"`
	Mode          string `json:"mode"`
	PreviewScroll int    `json:"previewScroll"`
	EditorScroll  int    `json:"editorScroll"`
}

type Layout struct {
	Tabs           []ViewTab `json:"tabs"`
	ActiveID       string    `json:"activeId"`
	SidebarWidth   int       `json:"sidebarWidth"`
	AssistantWidth int       `json:"assistantWidth"`
	Missing        []string  `json:"missing"`
}

type savedTab struct {
	Path          string `json:"path"`
	Mode          string `json:"mode"`
	PreviewScroll int    `json:"previewScroll"`
	EditorScroll  int    `json:"editorScroll"`
	LivePreview   bool   `json:"livePreview,omitempty"`
}

type layoutFile struct {
	Version        int        `json:"schemaVersion"`
	Tabs           []savedTab `json:"tabs"`
	ActivePath     string     `json:"activePath"`
	SidebarWidth   int        `json:"sidebarWidth"`
	AssistantWidth int        `json:"assistantWidth,omitempty"`
}

func (w *Workspace) ReadLayout() Layout {
	result := Layout{Tabs: []ViewTab{}, Missing: []string{}, SidebarWidth: 280, AssistantWidth: 360}
	var persisted layoutFile
	filename := filepath.Join(w.DataDir, "layout.json")
	if ReadJSON(filename, &persisted) != nil || persisted.Version != 1 || len(persisted.Tabs) > 40 {
		return result
	}
	if persisted.SidebarWidth >= 210 && persisted.SidebarWidth <= 420 {
		result.SidebarWidth = persisted.SidebarWidth
	}
	if persisted.AssistantWidth >= 325 && persisted.AssistantWidth <= 450 {
		result.AssistantWidth = persisted.AssistantWidth
	}
	for _, tab := range persisted.Tabs {
		node, err := w.lookup(tab.Path)
		if err != nil || !textNode(node) {
			result.Missing = append(result.Missing, tab.Path)
			continue
		}
		if !validView(tab.Mode, tab.PreviewScroll, tab.EditorScroll) {
			continue
		}
		mode := tab.Mode
		if tab.LivePreview && mode == "edit" {
			mode = "live"
		}
		result.Tabs = append(result.Tabs, ViewTab{node.ID, layoutMode(node, mode), tab.PreviewScroll, tab.EditorScroll})
		if tab.Path == persisted.ActivePath {
			result.ActiveID = node.ID
		}
	}
	return result
}

func (w *Workspace) WriteLayout(layout Layout) error {
	if len(layout.Tabs) > 40 || layout.SidebarWidth < 210 || layout.SidebarWidth > 420 ||
		(layout.AssistantWidth != 0 && (layout.AssistantWidth < 325 || layout.AssistantWidth > 450)) {
		return ErrExceeded
	}
	filename := filepath.Join(w.DataDir, "layout.json")
	var existing layoutFile
	if err := ReadJSON(filename, &existing); !errors.Is(err, fs.ErrNotExist) && (err != nil || existing.Version != 1) {
		return ErrOperation
	}
	persisted := layoutFile{Version: 1, SidebarWidth: layout.SidebarWidth, AssistantWidth: layout.AssistantWidth, Tabs: []savedTab{}}
	for _, tab := range layout.Tabs {
		node, err := w.node(tab.FileID)
		if err != nil || !textNode(node) || !validView(tab.Mode, tab.PreviewScroll, tab.EditorScroll) {
			continue
		}
		saved := savedTab{Path: node.Path, Mode: layoutMode(node, tab.Mode), PreviewScroll: tab.PreviewScroll, EditorScroll: tab.EditorScroll}
		if saved.Mode == "live" {
			saved.Mode, saved.LivePreview = "edit", true
		}
		persisted.Tabs = append(persisted.Tabs, saved)
		if node.ID == layout.ActiveID {
			persisted.ActivePath = node.Path
		}
	}
	return WriteJSON(filename, persisted)
}

func textNode(node Node) bool {
	return node.Kind == "note" || node.Kind == "source"
}

func validView(mode string, scroll, editor int) bool {
	return (mode == "read" || mode == "edit" || mode == "split" || mode == "live") && scroll >= 0 && editor >= 0
}

func layoutMode(node Node, mode string) string {
	if mode == "live" {
		if node.ReadOnly {
			return "read"
		}
		if node.Kind != "note" {
			return "edit"
		}
	}
	return mode
}
