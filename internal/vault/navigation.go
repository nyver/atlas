package vault

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	documents "atlas/internal/document"
	"atlas/internal/search"
	"github.com/google/uuid"
)

var (
	ErrNavigation        = errors.New("profile navigation invalid")
	ErrNavigationName    = errors.New("invalid saved search name")
	ErrNavigationTaken   = errors.New("saved search name already used")
	ErrNavigationMissing = errors.New("saved search not found")
)

const (
	navigationVersion     = 1
	maxSavedSearches      = 200
	maxSavedSearchName    = 200
	maxFavorites          = 5000
	maxNavigationExactTag = 4 * 64 * 1024
)

type SavedSearch struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Query     string `json:"query"`
	NamesOnly bool   `json:"namesOnly"`
	ExactTag  string `json:"exactTag,omitempty"`
	ScopePath string `json:"scopePath,omitempty"`
}

type Navigation struct {
	Revision  string        `json:"revision"`
	Searches  []SavedSearch `json:"searches"`
	Favorites []string      `json:"favorites"`
}

type SavedSearchInput struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Query     string `json:"query"`
	NamesOnly bool   `json:"namesOnly"`
	ExactTag  string `json:"exactTag,omitempty"`
	ScopeID   string `json:"scopeId,omitempty"`
	ScopePath string `json:"scopePath,omitempty"`
}

type navigationFile struct {
	Version   int           `json:"schemaVersion"`
	Revision  string        `json:"revision"`
	Searches  []SavedSearch `json:"searches"`
	Favorites []string      `json:"favorites"`
}

func emptyNavigation() Navigation {
	return Navigation{Searches: []SavedSearch{}, Favorites: []string{}}
}

func validateSavedSearch(item SavedSearch) error {
	id, err := uuid.Parse(item.ID)
	if err != nil || id == uuid.Nil || id.String() != item.ID {
		return ErrNavigation
	}
	if item.Name == "" || item.Name != strings.TrimSpace(item.Name) ||
		utf8.RuneCountInString(item.Name) > maxSavedSearchName || !utf8.ValidString(item.Name) {
		return ErrNavigation
	}
	if !utf8.ValidString(item.Query) || utf8.RuneCountInString(item.Query) > 512 ||
		!utf8.ValidString(item.ExactTag) || len(item.ExactTag) > maxNavigationExactTag {
		return ErrNavigation
	}
	if _, err := search.Parse(item.Query); err != nil {
		return ErrNavigation
	}
	if item.ScopePath != "" && (path.Clean(item.ScopePath) != item.ScopePath || !IndexPathAllowed(item.ScopePath)) {
		return ErrNavigation
	}
	return nil
}

func validateNavigation(nav Navigation) error {
	if len(nav.Searches) > maxSavedSearches || len(nav.Favorites) > maxFavorites {
		return ErrNavigation
	}
	ids := make(map[string]struct{}, len(nav.Searches))
	names := make(map[string]struct{}, len(nav.Searches))
	for _, item := range nav.Searches {
		if err := validateSavedSearch(item); err != nil {
			return err
		}
		if _, exists := ids[item.ID]; exists {
			return ErrNavigation
		}
		ids[item.ID] = struct{}{}
		name := documents.Key(item.Name)
		if name == "" {
			return ErrNavigation
		}
		if _, exists := names[name]; exists {
			return ErrNavigation
		}
		names[name] = struct{}{}
	}
	favorites := make(map[string]struct{}, len(nav.Favorites))
	for _, relative := range nav.Favorites {
		if path.Clean(relative) != relative || !IndexPathAllowed(relative) || documents.Kind(relative) != "md" {
			return ErrNavigation
		}
		key := strings.ToLower(relative)
		if _, exists := favorites[key]; exists {
			return ErrNavigation
		}
		favorites[key] = struct{}{}
	}
	return nil
}

// ReadNavigation returns the profile navigation state. A missing file is a
// valid empty profile; a damaged or unknown file is reported without being
// rewritten.
func (w *Workspace) ReadNavigation() (Navigation, error) {
	w.navMu.Lock()
	defer w.navMu.Unlock()
	return w.readNavigation()
}

func (w *Workspace) readNavigation() (Navigation, error) {
	result := emptyNavigation()
	filename := filepath.Join(w.DataDir, "navigation.json")
	var stored navigationFile
	err := ReadJSON(filename, &stored)
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil || stored.Version != navigationVersion || !utf8.ValidString(stored.Revision) || len(stored.Revision) > 128 {
		return result, ErrNavigation
	}
	if stored.Searches == nil {
		stored.Searches = []SavedSearch{}
	}
	if stored.Favorites == nil {
		stored.Favorites = []string{}
	}
	next := Navigation{Revision: stored.Revision, Searches: stored.Searches, Favorites: stored.Favorites}
	if err := validateNavigation(next); err != nil {
		return emptyNavigation(), err
	}
	return cloneNavigation(next), nil
}

func cloneNavigation(nav Navigation) Navigation {
	out := Navigation{Revision: nav.Revision, Searches: slices.Clone(nav.Searches), Favorites: slices.Clone(nav.Favorites)}
	if out.Searches == nil {
		out.Searches = []SavedSearch{}
	}
	if out.Favorites == nil {
		out.Favorites = []string{}
	}
	return out
}

func normalizeNavigation(nav Navigation) Navigation {
	out := cloneNavigation(nav)
	slices.SortFunc(out.Favorites, func(a, b string) int {
		if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	if len(out.Favorites) == 0 {
		out.Favorites = []string{}
	}
	if len(out.Searches) == 0 {
		out.Searches = []SavedSearch{}
	}
	return out
}

func (w *Workspace) writeNavigationLocked(nav Navigation, expectedRevision string) (Navigation, error) {
	current, err := w.readNavigation()
	if err != nil {
		return emptyNavigation(), err
	}
	if expectedRevision != current.Revision {
		return emptyNavigation(), ErrConflict
	}
	next := normalizeNavigation(nav)
	if err := validateNavigation(next); err != nil {
		return emptyNavigation(), err
	}
	next.Revision = uuid.NewString()
	stored := navigationFile{
		Version: navigationVersion, Revision: next.Revision,
		Searches: next.Searches, Favorites: next.Favorites,
	}
	if err := WriteJSON(filepath.Join(w.DataDir, "navigation.json"), stored); err != nil {
		return emptyNavigation(), err
	}
	return cloneNavigation(next), nil
}

// WriteNavigation atomically replaces the complete navigation state when the
// expected revision still matches.
func (w *Workspace) WriteNavigation(nav Navigation, expectedRevision string) (Navigation, error) {
	w.navMu.Lock()
	defer w.navMu.Unlock()
	return w.writeNavigationLocked(nav, expectedRevision)
}

func (w *Workspace) resolveNavigationScope(input SavedSearchInput, existing *SavedSearch) (string, error) {
	if input.ScopeID != "" {
		node, err := w.node(input.ScopeID)
		if err != nil || node.Kind != "directory" {
			return "", ErrStaleNode
		}
		dir, err := w.directory(node.Path)
		if err != nil {
			return "", err
		}
		dir.Close()
		if node.Path == "." {
			return "", nil
		}
		return node.Path, nil
	}
	if input.ScopePath != "" {
		if existing == nil || existing.ScopePath != input.ScopePath {
			return "", ErrStaleNode
		}
		return existing.ScopePath, nil
	}
	return "", nil
}

func (w *Workspace) SaveSearch(input SavedSearchInput, expectedRevision string) (Navigation, error) {
	w.navMu.Lock()
	defer w.navMu.Unlock()
	current, err := w.readNavigation()
	if err != nil {
		return emptyNavigation(), err
	}
	if expectedRevision != current.Revision {
		return emptyNavigation(), ErrConflict
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > maxSavedSearchName || !utf8.ValidString(name) {
		return emptyNavigation(), ErrNavigationName
	}
	if !utf8.ValidString(input.Query) || utf8.RuneCountInString(input.Query) > 512 {
		return emptyNavigation(), search.ErrQuery
	}
	if _, err := search.Parse(input.Query); err != nil {
		return emptyNavigation(), err
	}
	if !utf8.ValidString(input.ExactTag) || len(input.ExactTag) > maxNavigationExactTag {
		return emptyNavigation(), search.ErrQuery
	}
	if len(current.Searches) >= maxSavedSearches {
		if input.ID == "" || !slices.ContainsFunc(current.Searches, func(item SavedSearch) bool { return item.ID == input.ID }) {
			return emptyNavigation(), ErrExceeded
		}
	}
	key := documents.Key(name)
	index := -1
	var existing *SavedSearch
	if input.ID != "" {
		index = slices.IndexFunc(current.Searches, func(item SavedSearch) bool { return item.ID == input.ID })
		if index < 0 {
			return emptyNavigation(), ErrNavigationMissing
		}
		existing = &current.Searches[index]
	}
	for i, item := range current.Searches {
		if i != index && documents.Key(item.Name) == key {
			return emptyNavigation(), ErrNavigationTaken
		}
	}
	scope, err := w.resolveNavigationScope(input, existing)
	if err != nil {
		return emptyNavigation(), err
	}
	id := input.ID
	if id == "" {
		id = uuid.NewString()
	}
	saved := SavedSearch{
		ID: id, Name: name, Query: input.Query, NamesOnly: input.NamesOnly,
		ExactTag: input.ExactTag, ScopePath: scope,
	}
	if err := validateSavedSearch(saved); err != nil {
		if errors.Is(err, ErrNavigation) {
			return emptyNavigation(), ErrOperation
		}
		return emptyNavigation(), err
	}
	if index >= 0 {
		current.Searches[index] = saved
	} else {
		current.Searches = append(current.Searches, saved)
	}
	return w.writeNavigationLocked(current, expectedRevision)
}

func (w *Workspace) DeleteSearch(id, expectedRevision string) (Navigation, error) {
	w.navMu.Lock()
	defer w.navMu.Unlock()
	current, err := w.readNavigation()
	if err != nil {
		return emptyNavigation(), err
	}
	if expectedRevision != current.Revision {
		return emptyNavigation(), ErrConflict
	}
	index := slices.IndexFunc(current.Searches, func(item SavedSearch) bool { return item.ID == id })
	if index < 0 {
		return emptyNavigation(), ErrNavigationMissing
	}
	current.Searches = slices.Delete(current.Searches, index, index+1)
	return w.writeNavigationLocked(current, expectedRevision)
}

func (w *Workspace) SetFavorite(fileID, relative string, favorite bool, expectedRevision string) (Navigation, error) {
	w.navMu.Lock()
	defer w.navMu.Unlock()
	current, err := w.readNavigation()
	if err != nil {
		return emptyNavigation(), err
	}
	if expectedRevision != current.Revision {
		return emptyNavigation(), ErrConflict
	}
	var target string
	if fileID != "" {
		node, err := w.node(fileID)
		if err != nil || node.Kind != "note" {
			return emptyNavigation(), ErrStaleNode
		}
		if favorite {
			currentNode, err := w.lookup(node.Path)
			if err != nil || currentNode.Kind != "note" {
				return emptyNavigation(), ErrStaleNode
			}
			target = currentNode.Path
		} else {
			target = node.Path
		}
	} else {
		if favorite || relative == "" || path.Clean(relative) != relative ||
			!IndexPathAllowed(relative) || documents.Kind(relative) != "md" {
			return emptyNavigation(), ErrOperation
		}
		index := slices.IndexFunc(current.Favorites, func(item string) bool {
			return strings.EqualFold(item, relative)
		})
		if index < 0 {
			return emptyNavigation(), ErrOperation
		}
		target = current.Favorites[index]
	}
	key := strings.ToLower(target)
	index := slices.IndexFunc(current.Favorites, func(item string) bool {
		return strings.ToLower(item) == key
	})
	if favorite {
		if index >= 0 {
			return cloneNavigation(current), nil
		}
		if len(current.Favorites) >= maxFavorites {
			return emptyNavigation(), ErrExceeded
		}
		current.Favorites = append(current.Favorites, target)
	} else {
		if index < 0 {
			return cloneNavigation(current), nil
		}
		current.Favorites = slices.Delete(current.Favorites, index, index+1)
	}
	return w.writeNavigationLocked(current, expectedRevision)
}
