package app

import (
	"context"
	"strconv"

	"atlas/internal/index"
	"atlas/internal/vault"
)

type CollectionRequest struct {
	OverviewRequest
	Cursor string `json:"cursor"`
}

type ProblemsRequest struct {
	OverviewRequest
	State  string `json:"state,omitempty"`
	Cursor string `json:"cursor"`
}

type CollectionItem struct {
	FileID    string `json:"fileId"`
	Path      string `json:"path"`
	Title     string `json:"title"`
	Revision  string `json:"revision"`
	Available bool   `json:"available"`
}

type CollectionPage struct {
	Items      []CollectionItem `json:"items"`
	NextCursor string           `json:"nextCursor"`
	Generation uint64           `json:"generation"`
	Partial    bool             `json:"partial"`
}

func (a *App) FavoritesPage(req CollectionRequest) Result[CollectionPage] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (CollectionPage, error) {
		if req.Cursor != "" && !validOpaqueID(req.Cursor) {
			return CollectionPage{}, vault.ErrOperation
		}
		nav, err := s.vault.ReadNavigation()
		if err != nil {
			return CollectionPage{}, err
		}
		page, err := s.index.FavoriteDocuments(ctx, nav.Favorites, nav.Revision, req.Cursor)
		if err != nil {
			return CollectionPage{}, err
		}
		return overviewVault(ctx, a, s, func(w *vault.Workspace) (CollectionPage, error) {
			out := CollectionPage{Items: make([]CollectionItem, 0, len(page.Items)),
				NextCursor: page.NextCursor, Generation: page.Generation, Partial: page.Partial}
			for _, item := range page.Items {
				if err := ctx.Err(); err != nil {
					return CollectionPage{}, err
				}
				entry := CollectionItem{Path: item.Path, Title: item.Title, Revision: item.Revision,
					Available: item.Available}
				if item.Available {
					node, err := w.Lookup(item.Path)
					if err != nil || node.Kind != "note" {
						s.index.Notify(item.Path)
						entry.Available = false
						out.Partial = true
					} else {
						entry.FileID = node.ID
					}
				}
				if entry.Title == "" {
					entry.Title = item.Path
				}
				out.Items = append(out.Items, entry)
			}
			return out, nil
		})
	})
}

func collectionPage(ctx context.Context, a *App, s *active, page index.FilePage, skipMissing bool) (CollectionPage, error) {
	return overviewVault(ctx, a, s, func(w *vault.Workspace) (CollectionPage, error) {
		out := CollectionPage{Items: make([]CollectionItem, 0, len(page.Items)),
			NextCursor: page.NextCursor, Generation: page.Generation, Partial: page.Partial}
		for _, item := range page.Items {
			if err := ctx.Err(); err != nil {
				return CollectionPage{}, err
			}
			node, err := w.Lookup(item.Path)
			if err != nil || node.Kind != "note" {
				s.index.Notify(item.Path)
				out.Partial = true
				if skipMissing {
					continue
				}
				out.Items = append(out.Items, CollectionItem{Path: item.Path, Title: item.Title, Revision: item.Revision})
				continue
			}
			out.Items = append(out.Items, CollectionItem{
				FileID: node.ID, Path: item.Path, Title: item.Title, Revision: item.Revision, Available: true,
			})
		}
		return out, nil
	})
}

func (a *App) RecentDocuments(req CollectionRequest) Result[CollectionPage] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (CollectionPage, error) {
		if req.Cursor != "" && !validOpaqueID(req.Cursor) {
			return CollectionPage{}, vault.ErrOperation
		}
		page, err := s.index.RecentDocuments(ctx, req.Cursor)
		if err != nil {
			return CollectionPage{}, err
		}
		return collectionPage(ctx, a, s, page, true)
	})
}

func (a *App) OrphanNotes(req CollectionRequest) Result[CollectionPage] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (CollectionPage, error) {
		if req.Cursor != "" && !validOpaqueID(req.Cursor) {
			return CollectionPage{}, vault.ErrOperation
		}
		page, err := s.index.Orphans(ctx, req.Cursor)
		if err != nil {
			return CollectionPage{}, err
		}
		return collectionPage(ctx, a, s, page, true)
	})
}

type ProblemItemView struct {
	LinkID   string `json:"linkId"`
	FileID   string `json:"fileId"`
	Path     string `json:"path"`
	Revision string `json:"revision"`
	Target   string `json:"target"`
	Label    string `json:"label"`
	Relation string `json:"relation"`
	State    string `json:"state"`
	Snippet  string `json:"snippet"`
	Line     int    `json:"line"`
	Wiki     bool   `json:"wiki"`
}

type ProblemPage struct {
	Items      []ProblemItemView `json:"items"`
	NextCursor string            `json:"nextCursor"`
	Generation uint64            `json:"generation"`
	Partial    bool              `json:"partial"`
}

func (a *App) LinkProblems(req ProblemsRequest) Result[ProblemPage] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (ProblemPage, error) {
		if (req.Cursor != "" && !validOpaqueID(req.Cursor)) ||
			(req.State != "" && req.State != "missing" && req.State != "missing_anchor" && req.State != "ambiguous") {
			return ProblemPage{}, vault.ErrOperation
		}
		page, err := s.index.Problems(ctx, req.State, req.Cursor)
		if err != nil {
			return ProblemPage{}, err
		}
		return overviewVault(ctx, a, s, func(w *vault.Workspace) (ProblemPage, error) {
			out := ProblemPage{Items: make([]ProblemItemView, 0, len(page.Items)),
				NextCursor: page.NextCursor, Generation: page.Generation, Partial: page.Partial}
			for _, item := range page.Items {
				if err := ctx.Err(); err != nil {
					return ProblemPage{}, err
				}
				node, err := w.Lookup(item.Path)
				if err != nil || node.Kind != "note" {
					s.index.Notify(item.Path)
					out.Partial = true
					continue
				}
				out.Items = append(out.Items, ProblemItemView{
					LinkID: strconv.FormatInt(item.LinkID, 10), FileID: node.ID, Path: item.Path,
					Revision: item.Revision, Target: item.Target, Label: item.Label, Relation: item.Relation,
					State: item.State, Snippet: item.Snippet, Line: item.Line, Wiki: item.Wiki,
				})
			}
			return out, nil
		})
	})
}
