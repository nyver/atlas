package vault

import (
	"errors"
	"io/fs"
	"path/filepath"
)

const MaxAssistantDraft = 8192

type ViewTab struct {
	FileID          string `json:"fileId"`
	Mode            string `json:"mode"`
	PreviewScroll   int    `json:"previewScroll"`
	EditorScroll    int    `json:"editorScroll"`
	Cursor          int    `json:"cursor"`
	SelectionAnchor int    `json:"selectionAnchor"`
}

type AssistantDraft struct {
	Question string `json:"question"`
	Mode     string `json:"mode"`
}

type Layout struct {
	Tabs           []ViewTab      `json:"tabs"`
	ActiveID       string         `json:"activeId"`
	SidebarWidth   int            `json:"sidebarWidth"`
	AssistantWidth int            `json:"assistantWidth"`
	Missing        []string       `json:"missing"`
	AssistantDraft AssistantDraft `json:"assistantDraft"`
}

type savedTab struct {
	Path            string `json:"path"`
	Mode            string `json:"mode"`
	PreviewScroll   int    `json:"previewScroll"`
	EditorScroll    int    `json:"editorScroll"`
	LivePreview     bool   `json:"livePreview,omitempty"`
	Cursor          int    `json:"cursor,omitempty"`
	SelectionAnchor *int   `json:"selectionAnchor,omitempty"`
}

type layoutFile struct {
	Version        int            `json:"schemaVersion"`
	Tabs           []savedTab     `json:"tabs"`
	ActivePath     string         `json:"activePath"`
	SidebarWidth   int            `json:"sidebarWidth"`
	AssistantWidth int            `json:"assistantWidth,omitempty"`
	AssistantDraft AssistantDraft `json:"assistantDraft,omitempty"`
}

func validAssistantMode(mode string) bool {
	switch mode {
	case "", "question", "edit", "review", "generate", "diagram", "change-review":
		return true
	default:
		return false
	}
}

func validAssistantDraft(draft AssistantDraft) bool {
	return len(draft.Question) <= MaxAssistantDraft && validAssistantMode(draft.Mode)
}

func normalizeAssistantDraft(draft AssistantDraft) AssistantDraft {
	if draft.Mode == "" {
		draft.Mode = "question"
	}
	return draft
}

func (w *Workspace) ReadLayout() Layout {
	result := Layout{Tabs: []ViewTab{}, Missing: []string{}, SidebarWidth: 280, AssistantWidth: 360,
		AssistantDraft: AssistantDraft{Mode: "question"}}
	var persisted layoutFile
	filename := filepath.Join(w.DataDir, "layout.json")
	if ReadJSON(filename, &persisted) != nil || (persisted.Version != 1 && persisted.Version != 2) || len(persisted.Tabs) > 40 {
		return result
	}
	if persisted.SidebarWidth >= 210 && persisted.SidebarWidth <= 420 {
		result.SidebarWidth = persisted.SidebarWidth
	}
	if persisted.AssistantWidth >= 325 && persisted.AssistantWidth <= 450 {
		result.AssistantWidth = persisted.AssistantWidth
	}
	if persisted.Version == 2 && validAssistantDraft(persisted.AssistantDraft) {
		result.AssistantDraft = normalizeAssistantDraft(persisted.AssistantDraft)
	}
	for _, tab := range persisted.Tabs {
		node, err := w.lookup(tab.Path)
		if err != nil || !textNode(node) {
			result.Missing = append(result.Missing, tab.Path)
			continue
		}
		cursor, anchor := 0, 0
		if persisted.Version == 2 {
			cursor = tab.Cursor
			anchor = cursor
			if tab.SelectionAnchor != nil {
				anchor = *tab.SelectionAnchor
			}
			if !validCursor(cursor) || !validCursor(anchor) {
				continue
			}
		}
		if !validView(tab.Mode, tab.PreviewScroll, tab.EditorScroll) {
			continue
		}
		mode := tab.Mode
		if tab.LivePreview && mode == "edit" {
			mode = "live"
		}
		result.Tabs = append(result.Tabs, ViewTab{node.ID, layoutMode(node, mode), tab.PreviewScroll, tab.EditorScroll, cursor, anchor})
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
	if !validAssistantDraft(layout.AssistantDraft) {
		return ErrOperation
	}
	filename := filepath.Join(w.DataDir, "layout.json")
	var existing layoutFile
	if err := ReadJSON(filename, &existing); !errors.Is(err, fs.ErrNotExist) &&
		(err != nil || (existing.Version != 1 && existing.Version != 2)) {
		return ErrOperation
	}
	persisted := layoutFile{Version: 2, SidebarWidth: layout.SidebarWidth, AssistantWidth: layout.AssistantWidth,
		Tabs: []savedTab{}, AssistantDraft: normalizeAssistantDraft(layout.AssistantDraft)}
	for _, tab := range layout.Tabs {
		node, err := w.node(tab.FileID)
		if err != nil || !textNode(node) || !validView(tab.Mode, tab.PreviewScroll, tab.EditorScroll) ||
			!validCursor(tab.Cursor) || !validCursor(tab.SelectionAnchor) {
			continue
		}
		saved := savedTab{Path: node.Path, Mode: layoutMode(node, tab.Mode), PreviewScroll: tab.PreviewScroll,
			EditorScroll: tab.EditorScroll, Cursor: tab.Cursor}
		if tab.SelectionAnchor != tab.Cursor {
			anchor := tab.SelectionAnchor
			saved.SelectionAnchor = &anchor
		}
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

func validCursor(cursor int) bool {
	return cursor >= 0 && cursor <= MaxText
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
