package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	MaxAssistantDraft = 8192
	maxLayoutTabs     = 40
	maxLayoutAreas    = 16
	maxLayoutViews    = 160
	maxLayoutGroups   = 80
	maxLayoutWindows  = 40
	layoutDetailName  = "layout-detail.json"
)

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

type LayoutArea struct {
	ID        string   `json:"id"`
	ViewKeys  []string `json:"viewKeys"`
	ActiveKey string   `json:"activeKey"`
	Size      float64  `json:"size"`
}

type LayoutView struct {
	ID              string `json:"id"`
	FileID          string `json:"fileId"`
	AreaID          string `json:"areaId,omitempty"`
	Mode            string `json:"mode"`
	PreviewScroll   int    `json:"previewScroll"`
	EditorScroll    int    `json:"editorScroll"`
	Cursor          int    `json:"cursor"`
	SelectionAnchor int    `json:"selectionAnchor"`
	GroupID         string `json:"groupId,omitempty"`
}

type LayoutGroup struct {
	ID        string `json:"id"`
	AreaID    string `json:"areaId"`
	Name      string `json:"name"`
	Collapsed bool   `json:"collapsed"`
}

type LayoutWindow struct {
	ID        string `json:"id"`
	FileID    string `json:"fileId"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Maximized bool   `json:"maximized,omitempty"`
}

type Layout struct {
	Tabs           []ViewTab      `json:"tabs"`
	ActiveID       string         `json:"activeId"`
	SidebarWidth   int            `json:"sidebarWidth"`
	AssistantWidth int            `json:"assistantWidth"`
	Missing        []string       `json:"missing"`
	AssistantDraft AssistantDraft `json:"assistantDraft"`

	Areas          []LayoutArea   `json:"areas,omitempty"`
	Views          []LayoutView   `json:"views,omitempty"`
	Groups         []LayoutGroup  `json:"groups,omitempty"`
	Windows        []LayoutWindow `json:"windows,omitempty"`
	FocusedAreaID  string         `json:"focusedAreaId,omitempty"`
	ActiveViewID   string         `json:"activeViewId,omitempty"`
	LimitedRestore bool           `json:"limitedRestore,omitempty"`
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

type layoutDetail struct {
	Version       int            `json:"schemaVersion"`
	ProfileID     string         `json:"profileId"`
	Projection    string         `json:"projection"`
	FocusedAreaID string         `json:"focusedAreaId,omitempty"`
	ActiveViewID  string         `json:"activeViewId,omitempty"`
	Areas         []LayoutArea   `json:"areas"`
	Views         []LayoutView   `json:"views"`
	Groups        []LayoutGroup  `json:"groups,omitempty"`
	Windows       []LayoutWindow `json:"windows,omitempty"`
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

func layoutFingerprint(flat layoutFile) string {
	data, err := json.Marshal(flat)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validWindowGeometry(window LayoutWindow) bool {
	if window.Width < 320 || window.Width > 16384 || window.Height < 200 || window.Height > 16384 {
		return false
	}
	if window.X < -32768 || window.X > 32768 || window.Y < -32768 || window.Y > 32768 {
		return false
	}
	return true
}

func validAreaSize(size float64) bool {
	return !math.IsNaN(size) && !math.IsInf(size, 0) && size >= 0.25 && size <= 4
}

func (w *Workspace) writeLayoutJSON(filename string, value any) error {
	if w.writeLayoutFile != nil {
		return w.writeLayoutFile(filename, value)
	}
	return WriteJSON(filename, value)
}

func (w *Workspace) ReadLayout() Layout {
	result := Layout{Tabs: []ViewTab{}, Missing: []string{}, SidebarWidth: 280, AssistantWidth: 360,
		AssistantDraft: AssistantDraft{Mode: "question"}}
	var persisted layoutFile
	filename := filepath.Join(w.DataDir, "layout.json")
	limited := false
	flatErr := ReadJSON(filename, &persisted)
	flatValid := flatErr == nil && (persisted.Version == 1 || persisted.Version == 2) && len(persisted.Tabs) <= maxLayoutTabs
	if !flatValid {
		if flatErr != nil && !errors.Is(flatErr, fs.ErrNotExist) {
			limited = true
		}
		result.LimitedRestore = limited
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

	var detail layoutDetail
	detailErr := ReadJSON(filepath.Join(w.DataDir, layoutDetailName), &detail)
	if detailErr == nil {
		if !w.validLayoutDetail(detail, persisted) {
			limited = true
		} else {
			w.applyLayoutDetail(&result, detail)
			result.LimitedRestore = false
			return result
		}
	} else if !errors.Is(detailErr, fs.ErrNotExist) {
		limited = true
	}
	// Missing or damaged extended placement falls back to the verified flat
	// projection in one area; the damaged files stay untouched for recovery.
	synthesizeLayout(&result)
	result.LimitedRestore = limited
	return result
}

func synthesizeLayout(layout *Layout) {
	layout.Areas = nil
	layout.Views = nil
	layout.Groups = nil
	layout.Windows = nil
	layout.FocusedAreaID = ""
	layout.ActiveViewID = ""
	if len(layout.Tabs) == 0 {
		return
	}
	area := LayoutArea{ID: "main", ViewKeys: make([]string, 0, len(layout.Tabs)), Size: 1}
	for index, tab := range layout.Tabs {
		id := "view-" + strconv.Itoa(index+1)
		view := LayoutView{
			ID: id, FileID: tab.FileID, AreaID: area.ID, Mode: tab.Mode,
			PreviewScroll: tab.PreviewScroll, EditorScroll: tab.EditorScroll,
			Cursor: tab.Cursor, SelectionAnchor: tab.SelectionAnchor,
		}
		layout.Views = append(layout.Views, view)
		area.ViewKeys = append(area.ViewKeys, id)
		if tab.FileID == layout.ActiveID {
			area.ActiveKey = id
			layout.ActiveViewID = id
		}
	}
	if area.ActiveKey == "" {
		area.ActiveKey = area.ViewKeys[0]
		layout.ActiveViewID = area.ActiveKey
	}
	layout.Areas = []LayoutArea{area}
	layout.FocusedAreaID = area.ID
}

func (w *Workspace) validLayoutDetail(detail layoutDetail, flat layoutFile) bool {
	if detail.Version != 1 || detail.ProfileID == "" || detail.ProfileID != w.VaultID ||
		detail.Projection == "" || detail.Projection != layoutFingerprint(flat) {
		return false
	}
	if len(detail.Areas) > maxLayoutAreas || len(detail.Views) > maxLayoutViews ||
		len(detail.Groups) > maxLayoutGroups || len(detail.Windows) > maxLayoutWindows {
		return false
	}
	if (len(detail.Views) == 0) != (len(detail.Areas) == 0) {
		return false
	}
	views := make(map[string]LayoutView, len(detail.Views))
	for _, view := range detail.Views {
		if strings.TrimSpace(view.ID) == "" || views[view.ID].ID != "" {
			return false
		}
		node, err := w.node(view.FileID)
		if err != nil || !textNode(node) || !validView(view.Mode, view.PreviewScroll, view.EditorScroll) ||
			!validCursor(view.Cursor) || !validCursor(view.SelectionAnchor) {
			return false
		}
		views[view.ID] = view
	}
	// The limit is counted by unique documents, not by representation count.
	uniqueFiles := map[string]bool{}
	for _, view := range detail.Views {
		uniqueFiles[view.FileID] = true
	}
	if len(uniqueFiles) > maxLayoutTabs {
		return false
	}
	areas := make(map[string]bool, len(detail.Areas))
	assigned := make(map[string]bool, len(detail.Views))
	for _, area := range detail.Areas {
		if strings.TrimSpace(area.ID) == "" || areas[area.ID] || !validAreaSize(area.Size) {
			return false
		}
		areas[area.ID] = true
		for _, key := range area.ViewKeys {
			view, ok := views[key]
			if !ok || assigned[key] || view.AreaID != area.ID {
				return false
			}
			assigned[key] = true
		}
		if len(area.ViewKeys) > 0 && !containsString(area.ViewKeys, area.ActiveKey) {
			return false
		}
		if len(area.ViewKeys) == 0 && area.ActiveKey != "" {
			return false
		}
	}
	if len(assigned) != len(views) {
		return false
	}
	groups := make(map[string]LayoutGroup, len(detail.Groups))
	for _, group := range detail.Groups {
		if strings.TrimSpace(group.ID) == "" || groups[group.ID].ID != "" || !areas[group.AreaID] {
			return false
		}
		name := strings.TrimSpace(group.Name)
		if name == "" || len([]rune(name)) > 80 {
			return false
		}
		groups[group.ID] = group
	}
	for _, view := range detail.Views {
		if view.GroupID != "" {
			group, ok := groups[view.GroupID]
			if !ok || group.AreaID != view.AreaID {
				return false
			}
		}
	}
	if detail.FocusedAreaID != "" && !areas[detail.FocusedAreaID] {
		return false
	}
	if detail.ActiveViewID != "" {
		if _, ok := views[detail.ActiveViewID]; !ok {
			return false
		}
	}
	windows := map[string]bool{}
	for _, window := range detail.Windows {
		if strings.TrimSpace(window.ID) == "" || windows[window.ID] || !validWindowGeometry(window) {
			return false
		}
		node, err := w.node(window.FileID)
		if err != nil || !textNode(node) {
			return false
		}
		windows[window.ID] = true
	}
	return true
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func (w *Workspace) applyLayoutDetail(result *Layout, detail layoutDetail) {
	result.Areas = make([]LayoutArea, 0, len(detail.Areas))
	for _, area := range detail.Areas {
		copied := area
		copied.ViewKeys = append([]string(nil), area.ViewKeys...)
		result.Areas = append(result.Areas, copied)
	}
	result.Views = make([]LayoutView, 0, len(detail.Views))
	for _, view := range detail.Views {
		node, err := w.node(view.FileID)
		if err != nil {
			continue
		}
		view.Mode = layoutMode(node, view.Mode)
		result.Views = append(result.Views, view)
	}
	result.Groups = append([]LayoutGroup(nil), detail.Groups...)
	result.Windows = append([]LayoutWindow(nil), detail.Windows...)
	result.FocusedAreaID = detail.FocusedAreaID
	result.ActiveViewID = detail.ActiveViewID
	if result.FocusedAreaID == "" && len(result.Areas) > 0 {
		result.FocusedAreaID = result.Areas[0].ID
	}
	if result.ActiveViewID == "" && result.FocusedAreaID != "" {
		for _, area := range result.Areas {
			if area.ID == result.FocusedAreaID {
				result.ActiveViewID = area.ActiveKey
				break
			}
		}
	}
}

func (w *Workspace) WriteLayout(layout Layout) error {
	if layout.SidebarWidth < 210 || layout.SidebarWidth > 420 ||
		(layout.AssistantWidth != 0 && (layout.AssistantWidth < 325 || layout.AssistantWidth > 450)) {
		return ErrExceeded
	}
	if !validAssistantDraft(layout.AssistantDraft) {
		return ErrOperation
	}
	if len(layout.Areas) > maxLayoutAreas || len(layout.Views) > maxLayoutViews ||
		len(layout.Groups) > maxLayoutGroups || len(layout.Windows) > maxLayoutWindows {
		return ErrExceeded
	}
	uniqueFiles := map[string]bool{}
	for _, tab := range layout.Tabs {
		if strings.TrimSpace(tab.FileID) != "" {
			uniqueFiles[tab.FileID] = true
		}
	}
	for _, view := range layout.Views {
		if strings.TrimSpace(view.FileID) != "" {
			uniqueFiles[view.FileID] = true
		}
	}
	if len(uniqueFiles) > maxLayoutTabs {
		return ErrExceeded
	}
	filename := filepath.Join(w.DataDir, "layout.json")
	var existing layoutFile
	if err := ReadJSON(filename, &existing); !errors.Is(err, fs.ErrNotExist) &&
		(err != nil || (existing.Version != 1 && existing.Version != 2)) {
		return ErrOperation
	}
	persisted := layoutFile{Version: 2, SidebarWidth: layout.SidebarWidth, AssistantWidth: layout.AssistantWidth,
		Tabs: []savedTab{}, AssistantDraft: normalizeAssistantDraft(layout.AssistantDraft)}
	flatNodeIDs := make([]string, 0, len(layout.Tabs))
	seenTabs := map[string]bool{}
	for _, tab := range layout.Tabs {
		node, err := w.node(tab.FileID)
		if err != nil || !textNode(node) || seenTabs[node.ID] || !validView(tab.Mode, tab.PreviewScroll, tab.EditorScroll) ||
			!validCursor(tab.Cursor) || !validCursor(tab.SelectionAnchor) {
			continue
		}
		seenTabs[node.ID] = true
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
		flatNodeIDs = append(flatNodeIDs, node.ID)
		if node.ID == layout.ActiveID {
			persisted.ActivePath = node.Path
		}
	}
	detail := w.buildLayoutDetail(layout, persisted, flatNodeIDs)
	if err := w.writeLayoutJSON(filename, persisted); err != nil {
		return err
	}
	return w.writeLayoutJSON(filepath.Join(w.DataDir, layoutDetailName), detail)
}

func (w *Workspace) buildLayoutDetail(layout Layout, persisted layoutFile, flatNodeIDs []string) layoutDetail {
	detail := layoutDetail{Version: 1, ProfileID: w.VaultID, Projection: layoutFingerprint(persisted)}
	views := make([]LayoutView, 0, len(layout.Views))
	viewIndex := map[string]int{}
	if len(layout.Views) > 0 {
		for _, candidate := range layout.Views {
			view := candidate
			view.ID = strings.TrimSpace(view.ID)
			if view.ID == "" || viewIndex[view.ID] != 0 {
				continue
			}
			node, err := w.node(view.FileID)
			if err != nil || !textNode(node) || !validView(view.Mode, view.PreviewScroll, view.EditorScroll) ||
				!validCursor(view.Cursor) || !validCursor(view.SelectionAnchor) {
				continue
			}
			if len(views) >= maxLayoutViews {
				break
			}
			view.Mode = layoutMode(node, view.Mode)
			view.FileID = node.ID
			viewIndex[view.ID] = len(views) + 1
			views = append(views, view)
		}
	} else {
		for index, tab := range persisted.Tabs {
			mode := tab.Mode
			if tab.LivePreview && mode == "edit" {
				mode = "live"
			}
			cursor, anchor := tab.Cursor, tab.Cursor
			if tab.SelectionAnchor != nil {
				anchor = *tab.SelectionAnchor
			}
			view := LayoutView{
				ID: "view-" + strconv.Itoa(index+1), FileID: flatNodeIDs[index], Mode: mode,
				PreviewScroll: tab.PreviewScroll, EditorScroll: tab.EditorScroll,
				Cursor: cursor, SelectionAnchor: anchor,
			}
			viewIndex[view.ID] = len(views) + 1
			views = append(views, view)
		}
	}
	if len(views) == 0 {
		detail.Views = []LayoutView{}
		detail.Areas = []LayoutArea{}
		return detail
	}
	assigned := map[string]bool{}
	areas := make([]LayoutArea, 0, len(layout.Areas))
	if len(layout.Areas) > 0 {
		usedAreaIDs := map[string]bool{}
		for _, candidate := range layout.Areas {
			area := candidate
			area.ID = strings.TrimSpace(area.ID)
			if area.ID == "" || usedAreaIDs[area.ID] {
				continue
			}
			usedAreaIDs[area.ID] = true
			if !validAreaSize(area.Size) {
				area.Size = 1
			}
			area.ViewKeys = nil
			for _, key := range candidate.ViewKeys {
				if _, ok := viewIndex[key]; ok && !assigned[key] {
					area.ViewKeys = append(area.ViewKeys, key)
					assigned[key] = true
				}
			}
			if !containsString(area.ViewKeys, area.ActiveKey) {
				if len(area.ViewKeys) > 0 {
					area.ActiveKey = area.ViewKeys[0]
				} else {
					area.ActiveKey = ""
				}
			}
			areas = append(areas, area)
		}
	}
	if len(areas) == 0 {
		areas = append(areas, LayoutArea{ID: "main", Size: 1})
	}
	for _, view := range views {
		if assigned[view.ID] {
			continue
		}
		areas[0].ViewKeys = append(areas[0].ViewKeys, view.ID)
		if areas[0].ActiveKey == "" {
			areas[0].ActiveKey = view.ID
		}
		assigned[view.ID] = true
	}
	areaByID := make(map[string]*LayoutArea, len(areas))
	areaOfView := map[string]string{}
	for index := range areas {
		area := &areas[index]
		areaByID[area.ID] = area
		for _, key := range area.ViewKeys {
			areaOfView[key] = area.ID
		}
	}
	for index := range views {
		views[index].AreaID = areaOfView[views[index].ID]
	}
	if _, ok := areaByID[layout.FocusedAreaID]; ok {
		detail.FocusedAreaID = layout.FocusedAreaID
	} else {
		detail.FocusedAreaID = areas[0].ID
	}
	if _, ok := viewIndex[layout.ActiveViewID]; ok {
		detail.ActiveViewID = layout.ActiveViewID
	} else if area := areaByID[detail.FocusedAreaID]; area != nil && area.ActiveKey != "" {
		detail.ActiveViewID = area.ActiveKey
	} else {
		detail.ActiveViewID = views[0].ID
	}
	groups := make([]LayoutGroup, 0, len(layout.Groups))
	groupByID := map[string]LayoutGroup{}
	groupIDs := map[string]bool{}
	for _, group := range layout.Groups {
		name := strings.TrimSpace(group.Name)
		id := strings.TrimSpace(group.ID)
		if id == "" || groupIDs[id] {
			continue
		}
		if _, ok := areaByID[group.AreaID]; !ok || name == "" || len([]rune(name)) > 80 {
			continue
		}
		group.ID = id
		group.Name = name
		if len(groups) >= maxLayoutGroups {
			break
		}
		groupIDs[id] = true
		groupByID[id] = group
		groups = append(groups, group)
	}
	for index := range views {
		if views[index].GroupID == "" {
			continue
		}
		group, ok := groupByID[views[index].GroupID]
		if !ok || group.AreaID != views[index].AreaID {
			views[index].GroupID = ""
		}
	}
	windows := make([]LayoutWindow, 0, len(layout.Windows))
	windowIDs := map[string]bool{}
	for _, window := range layout.Windows {
		id := strings.TrimSpace(window.ID)
		if id == "" || windowIDs[id] || !validWindowGeometry(window) {
			continue
		}
		node, err := w.node(window.FileID)
		if err != nil || !textNode(node) {
			continue
		}
		window.ID = id
		window.FileID = node.ID
		if len(windows) >= maxLayoutWindows {
			break
		}
		windowIDs[id] = true
		windows = append(windows, window)
	}
	detail.Areas = areas
	detail.Views = views
	detail.Groups = groups
	detail.Windows = windows
	return detail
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
