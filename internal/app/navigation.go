package app

import (
	"atlas/internal/vault"
)

type NavigationView struct {
	Revision  string            `json:"revision"`
	Searches  []SavedSearchView `json:"searches"`
	Favorites []string          `json:"favorites"`
}

type SavedSearchView struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Query          string `json:"query"`
	NamesOnly      bool   `json:"namesOnly"`
	ExactTag       string `json:"exactTag,omitempty"`
	ScopePath      string `json:"scopePath,omitempty"`
	ScopeID        string `json:"scopeId,omitempty"`
	ScopeAvailable bool   `json:"scopeAvailable"`
}

type SaveSearchRequest struct {
	SessionRef
	Revision  string `json:"revision"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Query     string `json:"query"`
	NamesOnly bool   `json:"namesOnly"`
	ExactTag  string `json:"exactTag,omitempty"`
	ScopeID   string `json:"scopeId,omitempty"`
	ScopePath string `json:"scopePath,omitempty"`
}

type DeleteSearchRequest struct {
	SessionRef
	Revision string `json:"revision"`
	ID       string `json:"id"`
}

type FavoriteRequest struct {
	SessionRef
	Revision string `json:"revision"`
	FileID   string `json:"fileId,omitempty"`
	Path     string `json:"path,omitempty"`
	Favorite bool   `json:"favorite"`
}

func navigationView(w *vault.Workspace, nav vault.Navigation) NavigationView {
	out := NavigationView{
		Revision: nav.Revision, Searches: make([]SavedSearchView, 0, len(nav.Searches)),
		Favorites: append([]string{}, nav.Favorites...),
	}
	for _, item := range nav.Searches {
		view := SavedSearchView{
			ID: item.ID, Name: item.Name, Query: item.Query, NamesOnly: item.NamesOnly,
			ExactTag: item.ExactTag, ScopePath: item.ScopePath, ScopeAvailable: item.ScopePath == "",
		}
		if item.ScopePath != "" {
			if node, err := w.Lookup(item.ScopePath); err == nil && node.Kind == "directory" {
				view.ScopeAvailable = true
				view.ScopeID = node.ID
			}
		}
		out.Searches = append(out.Searches, view)
	}
	if out.Searches == nil {
		out.Searches = []SavedSearchView{}
	}
	if out.Favorites == nil {
		out.Favorites = []string{}
	}
	return out
}

func (a *App) NavigationSettings(ref SessionRef) Result[NavigationView] {
	return within(a, ref, func(s *active) (NavigationView, error) {
		nav, err := s.vault.ReadNavigation()
		if err != nil {
			return NavigationView{}, err
		}
		return navigationView(s.vault, nav), nil
	})
}

func (a *App) SaveNamedSearch(req SaveSearchRequest) Result[NavigationView] {
	return within(a, req.SessionRef, func(s *active) (NavigationView, error) {
		nav, err := s.vault.SaveSearch(vault.SavedSearchInput{
			ID: req.ID, Name: req.Name, Query: req.Query, NamesOnly: req.NamesOnly,
			ExactTag: req.ExactTag, ScopeID: req.ScopeID, ScopePath: req.ScopePath,
		}, req.Revision)
		if err != nil {
			return NavigationView{}, err
		}
		return navigationView(s.vault, nav), nil
	})
}

func (a *App) DeleteNamedSearch(req DeleteSearchRequest) Result[NavigationView] {
	return within(a, req.SessionRef, func(s *active) (NavigationView, error) {
		nav, err := s.vault.DeleteSearch(req.ID, req.Revision)
		if err != nil {
			return NavigationView{}, err
		}
		return navigationView(s.vault, nav), nil
	})
}

func (a *App) SetFavorite(req FavoriteRequest) Result[NavigationView] {
	return within(a, req.SessionRef, func(s *active) (NavigationView, error) {
		nav, err := s.vault.SetFavorite(req.FileID, req.Path, req.Favorite, req.Revision)
		if err != nil {
			return NavigationView{}, err
		}
		return navigationView(s.vault, nav), nil
	})
}
