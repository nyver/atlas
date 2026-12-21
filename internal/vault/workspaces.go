package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const namedWorkspacesFile = "workspaces.json"

var (
	ErrWorkspaceName   = errors.New("invalid workspace name")
	ErrWorkspaceTaken  = errors.New("workspace name is already used")
	ErrWorkspaceStale  = errors.New("workspace revision is stale")
	ErrWorkspaceAbsent = errors.New("workspace not found")
)

type NamedWorkspace struct {
	Name     string `json:"name"`
	Revision string `json:"revision"`
	Layout   Layout `json:"layout"`
}

type storedNamedView struct {
	ID              string `json:"id"`
	Path            string `json:"path"`
	AreaID          string `json:"areaId,omitempty"`
	Mode            string `json:"mode"`
	PreviewScroll   int    `json:"previewScroll"`
	EditorScroll    int    `json:"editorScroll"`
	Cursor          int    `json:"cursor"`
	SelectionAnchor int    `json:"selectionAnchor"`
	GroupID         string `json:"groupId,omitempty"`
}

type storedNamedWindow struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Maximized bool   `json:"maximized,omitempty"`
}

type storedNamedLayout struct {
	SidebarWidth   int                 `json:"sidebarWidth"`
	AssistantWidth int                 `json:"assistantWidth,omitempty"`
	ActivePath     string              `json:"activePath,omitempty"`
	FocusedAreaID  string              `json:"focusedAreaId,omitempty"`
	ActiveViewID   string              `json:"activeViewId,omitempty"`
	Areas          []LayoutArea        `json:"areas"`
	Views          []storedNamedView   `json:"views"`
	Groups         []LayoutGroup       `json:"groups,omitempty"`
	Windows        []storedNamedWindow `json:"windows,omitempty"`
}

type storedNamedWorkspace struct {
	Name     string            `json:"name"`
	Revision string            `json:"revision"`
	Layout   storedNamedLayout `json:"layout"`
}

type namedWorkspaceFile struct {
	Version    int                    `json:"schemaVersion"`
	Workspaces []storedNamedWorkspace `json:"workspaces"`
}

func validWorkspaceName(name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed != "" && utf8.RuneCountInString(trimmed) <= 80 && !strings.ContainsAny(trimmed, "\r\n\x00")
}

func namedWorkspaceRevision(workspace storedNamedWorkspace) string {
	payload := struct {
		Name   string            `json:"name"`
		Layout storedNamedLayout `json:"layout"`
	}{workspace.Name, workspace.Layout}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (w *Workspace) readNamedWorkspaces() (namedWorkspaceFile, error) {
	file := namedWorkspaceFile{Version: 1, Workspaces: []storedNamedWorkspace{}}
	filename := filepath.Join(w.DataDir, namedWorkspacesFile)
	err := ReadJSON(filename, &file)
	if errors.Is(err, fs.ErrNotExist) {
		return namedWorkspaceFile{Version: 1, Workspaces: []storedNamedWorkspace{}}, nil
	}
	if err != nil || file.Version != 1 {
		return namedWorkspaceFile{}, ErrOperation
	}
	seen := map[string]bool{}
	for _, workspace := range file.Workspaces {
		if !validWorkspaceName(workspace.Name) {
			return namedWorkspaceFile{}, ErrOperation
		}
		key := strings.ToLower(strings.TrimSpace(workspace.Name))
		if seen[key] || workspace.Revision == "" {
			return namedWorkspaceFile{}, ErrOperation
		}
		seen[key] = true
		if workspace.Revision != namedWorkspaceRevision(workspace) {
			return namedWorkspaceFile{}, ErrOperation
		}
	}
	return file, nil
}

func (w *Workspace) writeNamedWorkspaces(file namedWorkspaceFile) error {
	file.Version = 1
	if file.Workspaces == nil {
		file.Workspaces = []storedNamedWorkspace{}
	}
	return WriteJSON(filepath.Join(w.DataDir, namedWorkspacesFile), file)
}

func namedWorkspaceIndex(file namedWorkspaceFile, name string) int {
	trimmed := strings.TrimSpace(name)
	for index, workspace := range file.Workspaces {
		if strings.EqualFold(strings.TrimSpace(workspace.Name), trimmed) {
			return index
		}
	}
	return -1
}

func (w *Workspace) NamedWorkspaceList() ([]NamedWorkspace, error) {
	w.workspaceMu.Lock()
	defer w.workspaceMu.Unlock()
	file, err := w.readNamedWorkspaces()
	if err != nil {
		return nil, err
	}
	sort.Slice(file.Workspaces, func(i, j int) bool {
		return strings.ToLower(file.Workspaces[i].Name) < strings.ToLower(file.Workspaces[j].Name)
	})
	result := make([]NamedWorkspace, 0, len(file.Workspaces))
	for _, workspace := range file.Workspaces {
		result = append(result, w.resolveNamedWorkspace(workspace))
	}
	return result, nil
}

func (w *Workspace) NamedWorkspaceOpen(name string) (NamedWorkspace, error) {
	w.workspaceMu.Lock()
	defer w.workspaceMu.Unlock()
	file, err := w.readNamedWorkspaces()
	if err != nil {
		return NamedWorkspace{}, err
	}
	index := namedWorkspaceIndex(file, name)
	if index < 0 {
		return NamedWorkspace{}, ErrWorkspaceAbsent
	}
	return w.resolveNamedWorkspace(file.Workspaces[index]), nil
}

func (w *Workspace) NamedWorkspaceSave(name string, layout Layout, expectedRevision string) (NamedWorkspace, error) {
	w.workspaceMu.Lock()
	defer w.workspaceMu.Unlock()
	trimmed := strings.TrimSpace(name)
	if !validWorkspaceName(trimmed) {
		return NamedWorkspace{}, ErrWorkspaceName
	}
	file, err := w.readNamedWorkspaces()
	if err != nil {
		return NamedWorkspace{}, err
	}
	index := namedWorkspaceIndex(file, trimmed)
	if expectedRevision == "" {
		if index >= 0 {
			return NamedWorkspace{}, ErrWorkspaceTaken
		}
	} else {
		if index < 0 {
			return NamedWorkspace{}, ErrWorkspaceAbsent
		}
		if file.Workspaces[index].Revision != expectedRevision {
			return NamedWorkspace{}, ErrWorkspaceStale
		}
	}
	stored, err := w.buildStoredLayout(layout)
	if err != nil {
		return NamedWorkspace{}, err
	}
	entry := storedNamedWorkspace{Name: trimmed, Layout: stored}
	entry.Revision = namedWorkspaceRevision(entry)
	if index >= 0 {
		file.Workspaces[index] = entry
	} else {
		file.Workspaces = append(file.Workspaces, entry)
	}
	if err := w.writeNamedWorkspaces(file); err != nil {
		return NamedWorkspace{}, err
	}
	return w.resolveNamedWorkspace(entry), nil
}

func (w *Workspace) NamedWorkspaceRename(name, newName, expectedRevision string) (NamedWorkspace, error) {
	w.workspaceMu.Lock()
	defer w.workspaceMu.Unlock()
	trimmed := strings.TrimSpace(newName)
	if !validWorkspaceName(trimmed) {
		return NamedWorkspace{}, ErrWorkspaceName
	}
	file, err := w.readNamedWorkspaces()
	if err != nil {
		return NamedWorkspace{}, err
	}
	index := namedWorkspaceIndex(file, name)
	if index < 0 {
		return NamedWorkspace{}, ErrWorkspaceAbsent
	}
	if file.Workspaces[index].Revision != expectedRevision {
		return NamedWorkspace{}, ErrWorkspaceStale
	}
	other := namedWorkspaceIndex(file, trimmed)
	if other >= 0 && other != index {
		return NamedWorkspace{}, ErrWorkspaceTaken
	}
	entry := file.Workspaces[index]
	entry.Name = trimmed
	entry.Revision = namedWorkspaceRevision(entry)
	file.Workspaces[index] = entry
	if err := w.writeNamedWorkspaces(file); err != nil {
		return NamedWorkspace{}, err
	}
	return w.resolveNamedWorkspace(entry), nil
}

func (w *Workspace) NamedWorkspaceDelete(name, expectedRevision string) error {
	w.workspaceMu.Lock()
	defer w.workspaceMu.Unlock()
	file, err := w.readNamedWorkspaces()
	if err != nil {
		return err
	}
	index := namedWorkspaceIndex(file, name)
	if index < 0 {
		return ErrWorkspaceAbsent
	}
	if file.Workspaces[index].Revision != expectedRevision {
		return ErrWorkspaceStale
	}
	file.Workspaces = append(file.Workspaces[:index], file.Workspaces[index+1:]...)
	return w.writeNamedWorkspaces(file)
}

func (w *Workspace) buildStoredLayout(layout Layout) (storedNamedLayout, error) {
	if layout.SidebarWidth < 210 || layout.SidebarWidth > 420 ||
		(layout.AssistantWidth != 0 && (layout.AssistantWidth < 325 || layout.AssistantWidth > 450)) {
		return storedNamedLayout{}, ErrExceeded
	}
	if len(layout.Areas) > maxLayoutAreas || len(layout.Views) > maxLayoutViews ||
		len(layout.Groups) > maxLayoutGroups || len(layout.Windows) > maxLayoutWindows {
		return storedNamedLayout{}, ErrExceeded
	}
	unique := map[string]bool{}
	for _, tab := range layout.Tabs {
		if node, err := w.node(tab.FileID); err == nil && textNode(node) {
			unique[node.Path] = true
		}
	}
	for _, view := range layout.Views {
		if node, err := w.node(view.FileID); err == nil && textNode(node) {
			unique[node.Path] = true
		}
	}
	if len(unique) > maxLayoutTabs {
		return storedNamedLayout{}, ErrExceeded
	}
	stored := storedNamedLayout{SidebarWidth: layout.SidebarWidth, AssistantWidth: layout.AssistantWidth,
		Areas: []LayoutArea{}, Views: []storedNamedView{}, Groups: []LayoutGroup{}, Windows: []storedNamedWindow{}}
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
			if len(stored.Views) >= maxLayoutViews {
				break
			}
			stored.Views = append(stored.Views, storedNamedView{
				ID: view.ID, Path: node.Path, Mode: layoutMode(node, view.Mode),
				PreviewScroll: view.PreviewScroll, EditorScroll: view.EditorScroll,
				Cursor: view.Cursor, SelectionAnchor: view.SelectionAnchor, GroupID: view.GroupID,
			})
			viewIndex[view.ID] = len(stored.Views)
		}
	} else {
		seenPaths := map[string]bool{}
		for index, tab := range layout.Tabs {
			node, err := w.node(tab.FileID)
			if err != nil || !textNode(node) || seenPaths[node.Path] ||
				!validView(tab.Mode, tab.PreviewScroll, tab.EditorScroll) ||
				!validCursor(tab.Cursor) || !validCursor(tab.SelectionAnchor) {
				continue
			}
			seenPaths[node.Path] = true
			viewID := "view-" + strconv.Itoa(index+1)
			stored.Views = append(stored.Views, storedNamedView{
				ID: viewID, Path: node.Path, Mode: layoutMode(node, tab.Mode),
				PreviewScroll: tab.PreviewScroll, EditorScroll: tab.EditorScroll,
				Cursor: tab.Cursor, SelectionAnchor: tab.SelectionAnchor,
			})
			viewIndex[viewID] = len(stored.Views)
		}
	}
	if len(stored.Views) == 0 {
		return stored, nil
	}
	assigned := map[string]bool{}
	areas := make([]LayoutArea, 0, len(layout.Areas))
	if len(layout.Areas) > 0 {
		used := map[string]bool{}
		for _, candidate := range layout.Areas {
			area := candidate
			area.ID = strings.TrimSpace(area.ID)
			if area.ID == "" || used[area.ID] {
				continue
			}
			used[area.ID] = true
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
	for _, view := range stored.Views {
		if assigned[view.ID] {
			continue
		}
		areas[0].ViewKeys = append(areas[0].ViewKeys, view.ID)
		if areas[0].ActiveKey == "" {
			areas[0].ActiveKey = view.ID
		}
		assigned[view.ID] = true
	}
	areaByID := map[string]*LayoutArea{}
	areaOfView := map[string]string{}
	for index := range areas {
		area := &areas[index]
		areaByID[area.ID] = area
		for _, key := range area.ViewKeys {
			areaOfView[key] = area.ID
		}
	}
	for index := range stored.Views {
		stored.Views[index].AreaID = areaOfView[stored.Views[index].ID]
	}
	if _, ok := areaByID[layout.FocusedAreaID]; ok {
		stored.FocusedAreaID = layout.FocusedAreaID
	} else {
		stored.FocusedAreaID = areas[0].ID
	}
	if _, ok := viewIndex[layout.ActiveViewID]; ok {
		stored.ActiveViewID = layout.ActiveViewID
	} else if area := areaByID[stored.FocusedAreaID]; area != nil && area.ActiveKey != "" {
		stored.ActiveViewID = area.ActiveKey
	} else {
		stored.ActiveViewID = stored.Views[0].ID
	}
	groupByID := map[string]LayoutGroup{}
	groupIDs := map[string]bool{}
	for _, group := range layout.Groups {
		name := strings.TrimSpace(group.Name)
		id := strings.TrimSpace(group.ID)
		if id == "" || groupIDs[id] || len(stored.Groups) >= maxLayoutGroups {
			continue
		}
		if _, ok := areaByID[group.AreaID]; !ok || name == "" || utf8.RuneCountInString(name) > 80 {
			continue
		}
		group.ID, group.Name = id, name
		groupIDs[id] = true
		groupByID[id] = group
		stored.Groups = append(stored.Groups, group)
	}
	for index := range stored.Views {
		if stored.Views[index].GroupID == "" {
			continue
		}
		group, ok := groupByID[stored.Views[index].GroupID]
		if !ok || group.AreaID != stored.Views[index].AreaID {
			stored.Views[index].GroupID = ""
		}
	}
	windowIDs := map[string]bool{}
	for _, window := range layout.Windows {
		id := strings.TrimSpace(window.ID)
		if id == "" || windowIDs[id] || !validWindowGeometry(window) || len(stored.Windows) >= maxLayoutWindows {
			continue
		}
		node, err := w.node(window.FileID)
		if err != nil || !textNode(node) {
			continue
		}
		windowIDs[id] = true
		stored.Windows = append(stored.Windows, storedNamedWindow{
			ID: id, Path: node.Path, X: window.X, Y: window.Y, Width: window.Width,
			Height: window.Height, Maximized: window.Maximized,
		})
	}
	if node, err := w.node(layout.ActiveID); err == nil && textNode(node) {
		stored.ActivePath = node.Path
	}
	stored.Areas = areas
	return stored, nil
}

func (w *Workspace) resolveNamedWorkspace(entry storedNamedWorkspace) NamedWorkspace {
	layout := Layout{
		Tabs: []ViewTab{}, Missing: []string{}, SidebarWidth: 280, AssistantWidth: 360,
		AssistantDraft: AssistantDraft{Mode: "question"},
	}
	if entry.Layout.SidebarWidth >= 210 && entry.Layout.SidebarWidth <= 420 {
		layout.SidebarWidth = entry.Layout.SidebarWidth
	}
	if entry.Layout.AssistantWidth >= 325 && entry.Layout.AssistantWidth <= 450 {
		layout.AssistantWidth = entry.Layout.AssistantWidth
	}
	missing := []string{}
	seenMissing := map[string]bool{}
	addMissing := func(value string) {
		if value == "" || seenMissing[strings.ToLower(value)] {
			return
		}
		seenMissing[strings.ToLower(value)] = true
		missing = append(missing, value)
	}
	resolved := map[string]LayoutView{}
	resolvedOrder := make([]string, 0, len(entry.Layout.Views))
	for _, stored := range entry.Layout.Views {
		node, err := w.lookup(stored.Path)
		if err != nil || !textNode(node) {
			addMissing(stored.Path)
			continue
		}
		if !validView(stored.Mode, stored.PreviewScroll, stored.EditorScroll) ||
			!validCursor(stored.Cursor) || !validCursor(stored.SelectionAnchor) {
			continue
		}
		view := LayoutView{
			ID: stored.ID, FileID: node.ID, Mode: layoutMode(node, stored.Mode),
			PreviewScroll: stored.PreviewScroll, EditorScroll: stored.EditorScroll,
			Cursor: stored.Cursor, SelectionAnchor: stored.SelectionAnchor, GroupID: stored.GroupID,
		}
		if _, exists := resolved[view.ID]; exists {
			continue
		}
		resolved[view.ID] = view
		resolvedOrder = append(resolvedOrder, view.ID)
	}
	assigned := map[string]bool{}
	areas := make([]LayoutArea, 0, len(entry.Layout.Areas))
	areaByID := map[string]*LayoutArea{}
	for _, candidate := range entry.Layout.Areas {
		area := candidate
		area.ViewKeys = nil
		if !validAreaSize(area.Size) {
			area.Size = 1
		}
		for _, key := range candidate.ViewKeys {
			if _, ok := resolved[key]; ok && !assigned[key] {
				area.ViewKeys = append(area.ViewKeys, key)
				assigned[key] = true
			}
		}
		if len(area.ViewKeys) == 0 {
			continue
		}
		if !containsString(area.ViewKeys, area.ActiveKey) {
			area.ActiveKey = area.ViewKeys[0]
		}
		areas = append(areas, area)
	}
	if len(areas) == 0 && len(resolvedOrder) > 0 {
		areas = append(areas, LayoutArea{ID: "main", Size: 1})
	}
	if len(resolvedOrder) > 0 {
		for index := range areas {
			areaByID[areas[index].ID] = &areas[index]
		}
		for _, key := range resolvedOrder {
			if assigned[key] {
				continue
			}
			areas[0].ViewKeys = append(areas[0].ViewKeys, key)
			if areas[0].ActiveKey == "" {
				areas[0].ActiveKey = key
			}
			assigned[key] = true
		}
		viewArea := map[string]string{}
		for index := range areas {
			area := &areas[index]
			areaByID[area.ID] = area
			for _, key := range area.ViewKeys {
				viewArea[key] = area.ID
			}
		}
		for _, key := range resolvedOrder {
			view := resolved[key]
			view.AreaID = viewArea[key]
			resolved[key] = view
			layout.Views = append(layout.Views, view)
		}
		layout.Areas = areas
	}
	groupByID := map[string]LayoutGroup{}
	for _, group := range entry.Layout.Groups {
		if _, ok := areaByID[group.AreaID]; !ok || strings.TrimSpace(group.Name) == "" {
			continue
		}
		groupByID[group.ID] = group
		layout.Groups = append(layout.Groups, group)
	}
	for index := range layout.Views {
		if layout.Views[index].GroupID == "" {
			continue
		}
		group, ok := groupByID[layout.Views[index].GroupID]
		if !ok || group.AreaID != layout.Views[index].AreaID {
			layout.Views[index].GroupID = ""
		}
	}
	windows := map[string]bool{}
	for _, window := range entry.Layout.Windows {
		if windows[window.ID] || !validWindowGeometry(LayoutWindow{ID: window.ID, X: window.X, Y: window.Y,
			Width: window.Width, Height: window.Height}) {
			continue
		}
		node, err := w.lookup(window.Path)
		if err != nil || !textNode(node) {
			addMissing(window.Path)
			continue
		}
		windows[window.ID] = true
		layout.Windows = append(layout.Windows, LayoutWindow{
			ID: window.ID, FileID: node.ID, X: window.X, Y: window.Y, Width: window.Width,
			Height: window.Height, Maximized: window.Maximized,
		})
	}
	seenTab := map[string]bool{}
	for _, view := range layout.Views {
		if seenTab[view.FileID] {
			continue
		}
		seenTab[view.FileID] = true
		layout.Tabs = append(layout.Tabs, ViewTab{
			FileID: view.FileID, Mode: view.Mode, PreviewScroll: view.PreviewScroll,
			EditorScroll: view.EditorScroll, Cursor: view.Cursor, SelectionAnchor: view.SelectionAnchor,
		})
		if node, err := w.node(view.FileID); err == nil && node.Path == entry.Layout.ActivePath && layout.ActiveID == "" {
			layout.ActiveID = view.FileID
		}
	}
	if layout.ActiveID == "" {
		if node, err := w.lookup(entry.Layout.ActivePath); err == nil && textNode(node) &&
			seenTab[node.ID] {
			layout.ActiveID = node.ID
		}
	}
	if layout.ActiveViewID == "" && resolved[entry.Layout.ActiveViewID].ID != "" {
		layout.ActiveViewID = entry.Layout.ActiveViewID
	}
	if layout.ActiveViewID == "" && len(areas) > 0 {
		for _, area := range areas {
			if area.ID == entry.Layout.FocusedAreaID && area.ActiveKey != "" {
				layout.ActiveViewID = area.ActiveKey
				break
			}
		}
	}
	if layout.ActiveViewID == "" && len(layout.Views) > 0 {
		layout.ActiveViewID = layout.Views[0].ID
	}
	if _, ok := areaByID[entry.Layout.FocusedAreaID]; ok {
		layout.FocusedAreaID = entry.Layout.FocusedAreaID
	} else if len(areas) > 0 {
		layout.FocusedAreaID = areas[0].ID
	}
	if layout.ActiveID == "" {
		if active := resolved[layout.ActiveViewID]; active.FileID != "" {
			layout.ActiveID = active.FileID
		} else if len(layout.Tabs) > 0 {
			layout.ActiveID = layout.Tabs[0].FileID
		}
	}
	layout.Missing = missing
	return NamedWorkspace{Name: entry.Name, Revision: entry.Revision, Layout: layout}
}
