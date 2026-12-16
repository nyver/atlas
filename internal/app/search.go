package app

import (
	"context"
	"errors"
	"time"

	"atlas/internal/document"
	"atlas/internal/index"
	"atlas/internal/platform"
	"atlas/internal/search"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type SearchRequest struct {
	SessionRef
	Query     string `json:"query"`
	ScopeID   string `json:"scopeId"`
	RequestID string `json:"requestId"`
	Cursor    string `json:"cursor"`
	Limit     int    `json:"limit"`
	NamesOnly bool   `json:"namesOnly"`
}

type SearchHit struct {
	FileID                string             `json:"fileId"`
	Path                  string             `json:"path"`
	Title                 string             `json:"title"`
	Heading               string             `json:"heading"`
	Revision              string             `json:"revision"`
	Snippet               string             `json:"snippet"`
	Kind                  string             `json:"kind"`
	Line                  int                `json:"line"`
	FirstLine             int                `json:"firstLine"`
	LastLine              int                `json:"lastLine"`
	TotalMatchingSections int                `json:"totalMatchingSections"`
	Highlights            []search.Highlight `json:"highlights"`
}

type SearchResponse struct {
	Items      []SearchHit `json:"items"`
	RequestID  string      `json:"requestId"`
	NextCursor string      `json:"nextCursor"`
	Generation uint64      `json:"generation"`
	Partial    bool        `json:"partial"`
}

type JobRequest struct {
	SessionRef
	JobID string `json:"jobId"`
}

func (a *App) Search(req SearchRequest) Result[SearchResponse] {
	return within(a, req.SessionRef, func(s *active) (SearchResponse, error) {
		if s.index == nil {
			return SearchResponse{}, index.ErrDisabled
		}
		if !validOpaqueID(req.RequestID) || (req.Cursor != "" && !validOpaqueID(req.Cursor)) {
			return SearchResponse{}, vault.ErrOperation
		}
		scope := ""
		if req.ScopeID != "" && req.ScopeID != s.vault.RootID {
			node, err := s.vault.Registered(req.ScopeID)
			if err != nil || node.Kind != "directory" {
				return SearchResponse{}, vault.ErrStaleNode
			}
			scope = node.Path
		}
		if err := s.vault.VerifyIndexRoot(); err != nil {
			return SearchResponse{}, err
		}
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		page, err := s.index.Search(ctx, index.SearchInput{Raw: req.Query, Scope: scope,
			Cursor: req.Cursor, Limit: req.Limit, NamesOnly: req.NamesOnly})
		if err != nil {
			return SearchResponse{}, err
		}
		out := SearchResponse{Items: []SearchHit{}, RequestID: req.RequestID, NextCursor: page.NextCursor,
			Generation: page.Generation, Partial: page.Partial}
		for _, hit := range page.Items {
			node, err := s.vault.Lookup(hit.Path)
			if err != nil {
				s.index.Notify(hit.Path)
				out.Partial = true
				continue
			}
			out.Items = append(out.Items, SearchHit{
				FileID: node.ID, Path: hit.Path, Title: hit.Title, Heading: hit.Heading,
				Revision: hit.Revision, Snippet: hit.Snippet, Kind: hit.Kind,
				Line: hit.Line, FirstLine: hit.FirstLine, LastLine: hit.LastLine,
				TotalMatchingSections: hit.TotalMatchingSections, Highlights: hit.Highlights,
			})
		}
		return out, nil
	})
}

func validOpaqueID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && value == id.String()
}

func (a *App) JobStatus(req JobRequest) Result[index.Status] {
	return within(a, req.SessionRef, func(s *active) (index.Status, error) {
		if s.index == nil {
			return index.Status{}, index.ErrDisabled
		}
		return s.index.Status(req.JobID)
	})
}

func (a *App) RebuildIndex(ref SessionRef) Result[index.Status] {
	return within(a, ref, func(s *active) (index.Status, error) {
		if s.index == nil {
			return index.Status{}, index.ErrDisabled
		}
		return s.index.Rebuild()
	})
}

func (a *App) Cancel(req JobRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		if s.index == nil {
			return Done{}, index.ErrDisabled
		}
		return Done{}, s.index.Cancel(req.JobID)
	})
}

type OpenIndexedRequest struct {
	FileRequest
	Revision     string `json:"revision"`
	Query        string `json:"query"`
	Line         int    `json:"line"`
	NamesOnly    bool   `json:"namesOnly"`
	SearchResult bool   `json:"searchResult"`
}

type OpenIndexedResponse struct {
	Node    vault.Node `json:"node"`
	Line    int        `json:"line"`
	Changed bool       `json:"changed"`
}

func (a *App) OpenIndexed(req OpenIndexedRequest) Result[OpenIndexedResponse] {
	return within(a, req.SessionRef, func(s *active) (OpenIndexedResponse, error) {
		if req.Line < 0 || req.Line > vault.MaxText {
			return OpenIndexedResponse{}, vault.ErrOperation
		}
		node, err := s.vault.Registered(req.FileID)
		if err != nil {
			return OpenIndexedResponse{}, err
		}
		node, err = s.vault.Lookup(node.Path)
		if err != nil {
			return OpenIndexedResponse{}, err
		}
		if req.Revision == "" {
			return OpenIndexedResponse{Node: node, Line: req.Line}, nil
		}
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		snapshot, err := s.vault.IndexSource().Read(ctx, node.Path)
		if err != nil {
			return OpenIndexedResponse{}, err
		}
		if snapshot.Revision == req.Revision {
			return OpenIndexedResponse{Node: node, Line: req.Line}, nil
		}
		if s.index != nil {
			s.index.Notify(node.Path)
		}
		if !req.SearchResult {
			return OpenIndexedResponse{}, errChanged
		}
		hit, found, err := index.FindCurrent(ctx, req.Query, req.NamesOnly, snapshot)
		if err != nil {
			return OpenIndexedResponse{}, err
		}
		if !found {
			return OpenIndexedResponse{}, errChanged
		}
		return OpenIndexedResponse{Node: node, Line: hit.Line, Changed: true}, nil
	})
}

type ResolveDocumentRequest struct {
	LinkRequest
	Wiki bool `json:"wiki"`
}

type LinkedTarget struct {
	Node     vault.Node `json:"node"`
	Line     int        `json:"line"`
	Revision string     `json:"revision"`
}

type LinkedResponse struct {
	State      string         `json:"state"`
	Candidates []LinkedTarget `json:"candidates"`
}

func (a *App) ResolveDocumentLink(req ResolveDocumentRequest) Result[LinkedResponse] {
	return within(a, req.SessionRef, func(s *active) (LinkedResponse, error) {
		out := LinkedResponse{Candidates: []LinkedTarget{}}
		from, err := s.vault.Registered(req.FromID)
		if err != nil || len(req.Target) > 4096 || (from.Kind != "note" && from.Kind != "source") {
			return out, vault.ErrOperation
		}
		if s.index != nil {
			resolved, err := s.index.Resolve(s.ctx, from.Path, req.Target, req.Wiki)
			if err == nil && (req.Wiki || resolved.State != "missing") {
				out.State = resolved.State
				for _, item := range resolved.Candidates {
					node, err := s.vault.Lookup(item.Path)
					if err != nil {
						continue
					}
					out.Candidates = append(out.Candidates, LinkedTarget{node, item.Line, item.Revision})
				}
				if len(resolved.Candidates) != 0 && len(out.Candidates) == 0 {
					out.State = "missing"
				}
				return out, nil
			}
			if err != nil && !errors.Is(err, index.ErrDisabled) {
				return out, err
			}
		}
		if req.Wiki {
			return out, index.ErrDisabled
		}
		node, err := s.vault.Resolve(req.FromID, req.Target)
		switch {
		case errors.Is(err, platform.ErrBoundary):
			out.State = "blocked"
		case err != nil:
			out.State = "missing"
		default:
			out.State = "resolved"
			out.Candidates = append(out.Candidates, LinkedTarget{Node: node})
		}
		return out, nil
	})
}

type Backlink struct {
	index.LinkItem
	FileID string `json:"fileId"`
}

type NoteInfo struct {
	Properties document.Properties `json:"properties"`
	Headings   []document.Heading  `json:"headings"`
	Backlinks  []Backlink          `json:"backlinks"`
	Problems   []index.LinkItem    `json:"problems"`
	Revision   string              `json:"revision"`
}

func (a *App) Backlinks(req FileRequest) Result[NoteInfo] {
	return within(a, req.SessionRef, func(s *active) (NoteInfo, error) {
		if s.index == nil {
			return NoteInfo{}, index.ErrDisabled
		}
		node, err := s.vault.Registered(req.FileID)
		if err != nil {
			return NoteInfo{}, err
		}
		if _, err := s.vault.Lookup(node.Path); err != nil {
			return NoteInfo{}, err
		}
		info, err := s.index.Info(s.ctx, node.Path)
		if err != nil {
			return NoteInfo{}, err
		}
		out := NoteInfo{Properties: info.Properties, Headings: info.Headings, Backlinks: []Backlink{},
			Problems: info.Problems, Revision: info.Revision}
		registered := make(map[string]string)
		for _, item := range info.Backlinks {
			id, known := registered[item.Path]
			if !known {
				author, err := s.vault.Lookup(item.Path)
				if err == nil {
					id = author.ID
				}
				registered[item.Path] = id
			}
			if id != "" {
				out.Backlinks = append(out.Backlinks, Backlink{item, id})
			}
		}
		return out, nil
	})
}
