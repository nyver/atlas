package app

import "atlas/internal/vault"

type BookmarkAddRequest struct {
	SessionRef
	vault.BookmarkInput
	ExpectedRevision string `json:"expectedRevision,omitempty"`
}

type BookmarkRemoveRequest struct {
	SessionRef
	ID               string `json:"id"`
	ExpectedRevision string `json:"expectedRevision,omitempty"`
}

type BookmarkRebindRequest struct {
	SessionRef
	ID string `json:"id"`
	vault.BookmarkInput
	ExpectedRevision string `json:"expectedRevision,omitempty"`
}

func (a *App) Bookmarks(ref SessionRef) Result[vault.BookmarkCatalog] {
	return within(a, ref, func(s *active) (vault.BookmarkCatalog, error) {
		return s.vault.Bookmarks()
	})
}

func (a *App) AddBookmark(req BookmarkAddRequest) Result[vault.BookmarkCatalog] {
	return within(a, req.SessionRef, func(s *active) (vault.BookmarkCatalog, error) {
		return s.vault.AddBookmark(req.BookmarkInput, req.ExpectedRevision)
	})
}

func (a *App) RemoveBookmark(req BookmarkRemoveRequest) Result[vault.BookmarkCatalog] {
	return within(a, req.SessionRef, func(s *active) (vault.BookmarkCatalog, error) {
		return s.vault.RemoveBookmark(req.ID, req.ExpectedRevision)
	})
}

func (a *App) RebindBookmark(req BookmarkRebindRequest) Result[vault.BookmarkCatalog] {
	return within(a, req.SessionRef, func(s *active) (vault.BookmarkCatalog, error) {
		return s.vault.RebindBookmark(req.ID, req.BookmarkInput, req.ExpectedRevision)
	})
}
