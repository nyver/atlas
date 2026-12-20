package app

import (
	"context"
	"crypto/sha256"
	"strings"
	"time"
	"unicode/utf8"

	"atlas/internal/index"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type OverviewRequest struct {
	SessionRef
	RequestID string `json:"requestId,omitempty"`
}

type GraphRequest struct {
	OverviewRequest
	ScopeID  string `json:"scopeId"`
	CenterID string `json:"centerId,omitempty"`
	Depth    int    `json:"depth,omitempty"`
	ExactTag string `json:"exactTag,omitempty"`
	Relation string `json:"relation,omitempty"`
}

type OverviewNode struct {
	FileID string `json:"fileId"`
	Path   string `json:"path"`
	Title  string `json:"title"`
}

type OverviewEdge struct {
	FromID string `json:"fromId"`
	ToID   string `json:"toId"`
}

type GraphResponse struct {
	Nodes      []OverviewNode `json:"nodes"`
	Edges      []OverviewEdge `json:"edges"`
	Limited    bool           `json:"limited"`
	Partial    bool           `json:"partial"`
	Generation uint64         `json:"generation"`
	CenterID   string         `json:"centerId,omitempty"`
}

type TagCloudRequest struct {
	OverviewRequest
	Cursor string `json:"cursor"`
}

type NoteDetailsRequest struct {
	OverviewRequest
	FileID string `json:"fileId"`
}

type NoteLinkRequest struct {
	NoteDetailsRequest
	Revision string `json:"revision"`
	Cursor   string `json:"cursor"`
	Incoming bool   `json:"incoming"`
}

type NoteLinkResponse struct {
	Items      []Backlink `json:"items"`
	NextCursor string     `json:"nextCursor"`
	Revision   string     `json:"revision"`
	Generation uint64     `json:"generation"`
	Partial    bool       `json:"partial"`
}

const overviewReadLimit = 4

func runOverview[T any](a *App, req OverviewRequest, run func(context.Context, *active) (T, error)) Result[T] {
	var zero T
	requestID := req.RequestID
	if requestID == "" {
		requestID = uuid.NewString()
	}
	if !validOpaqueID(requestID) {
		return result(zero, vault.ErrOperation)
	}
	a.mu.Lock()
	s := a.current
	if s == nil || s.id != req.SessionID || s.ctx.Err() != nil {
		a.mu.Unlock()
		return result(zero, errClosed)
	}
	if s.index == nil {
		a.mu.Unlock()
		return result(zero, index.ErrDisabled)
	}
	if len(s.overviewReads) >= overviewReadLimit || s.overviewReads[requestID] != nil {
		a.mu.Unlock()
		return result(zero, index.ErrBusy)
	}
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	if s.overviewReads == nil {
		s.overviewReads = make(map[string]context.CancelFunc)
	}
	s.overviewReads[requestID] = cancel
	a.mu.Unlock()
	defer cancel()

	value, err := run(ctx, s)
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(s.overviewReads, requestID)
	if a.current != s || s.ctx.Err() != nil {
		return result(zero, errClosed)
	}
	if ctx.Err() != nil {
		return result(zero, ctx.Err())
	}
	return result(value, err)
}

// Workspace owns mutable node registries. Only the SQLite reads run outside App.mu.
func overviewVault[T any](ctx context.Context, a *App, s *active, run func(*vault.Workspace) (T, error)) (T, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, err
	}
	return run(s.vault)
}

func (a *App) CancelOverview(req OverviewRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		if !validOpaqueID(req.RequestID) {
			return Done{}, vault.ErrOperation
		}
		if cancel := s.overviewReads[req.RequestID]; cancel != nil {
			cancel()
		}
		return Done{}, nil
	})
}

func validGraphRelation(value string) bool {
	switch value {
	case "", "wiki", "markdown", "embed", "property":
		return true
	default:
		return false
	}
}

func (a *App) KnowledgeGraph(req GraphRequest) Result[GraphResponse] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (GraphResponse, error) {
		if !validGraphRelation(req.Relation) || (req.Depth != 0 && (req.Depth < 1 || req.Depth > 3)) ||
			(req.CenterID == "" && req.Depth != 0) || !utf8.ValidString(req.ExactTag) || len(req.ExactTag) > 4*64*1024 {
			return GraphResponse{}, vault.ErrOperation
		}
		center := vault.Node{}
		scope, err := overviewVault(ctx, a, s, func(w *vault.Workspace) (string, error) {
			if err := w.VerifyIndexRoot(); err != nil {
				return "", err
			}
			if req.CenterID != "" {
				node, err := checkOverviewNode(w, req.CenterID, "note")
				if err != nil {
					return "", err
				}
				center = node
			}
			if req.ScopeID == "" || req.ScopeID == w.RootID {
				return "", nil
			}
			node, err := checkOverviewNode(w, req.ScopeID, "directory")
			return node.Path, err
		})
		if err != nil {
			return GraphResponse{}, err
		}
		graph, err := s.index.GraphFiltered(ctx, index.GraphInput{
			Folder: scope, Center: center.Path, Depth: req.Depth, ExactTag: req.ExactTag, Relation: req.Relation,
		})
		if err != nil {
			return GraphResponse{}, err
		}
		return overviewVault(ctx, a, s, func(w *vault.Workspace) (GraphResponse, error) {
			out := GraphResponse{Nodes: []OverviewNode{}, Edges: []OverviewEdge{}, Limited: graph.Limited,
				Partial: graph.Partial, Generation: graph.Generation}
			if center.ID != "" {
				out.CenterID = center.ID
			}
			ids := make(map[int64]string, len(graph.Nodes))
			centerIncluded := false
			for _, row := range graph.Nodes {
				if err := ctx.Err(); err != nil {
					return GraphResponse{}, err
				}
				node, err := w.Lookup(row.Path)
				if err != nil || node.Kind != "note" {
					s.index.Notify(row.Path)
					out.Partial = true
					continue
				}
				ids[row.ID] = node.ID
				if node.ID == center.ID {
					centerIncluded = true
				}
				out.Nodes = append(out.Nodes, OverviewNode{node.ID, row.Path, row.Title})
			}
			if center.ID != "" && !centerIncluded {
				// The center is preserved even while the index is catching up.
				out.Partial = true
				out.Nodes = append([]OverviewNode{{center.ID, center.Path, center.Name}}, out.Nodes...)
			}
			for _, edge := range graph.Edges {
				if from, to := ids[edge.FromID], ids[edge.ToID]; from != "" && to != "" {
					out.Edges = append(out.Edges, OverviewEdge{from, to})
				}
			}
			return out, nil
		})
	})
}

func checkOverviewNode(w *vault.Workspace, id, kind string) (vault.Node, error) {
	node, err := w.Registered(id)
	if err != nil {
		return vault.Node{}, err
	}
	current, err := w.Lookup(node.Path)
	if err != nil {
		return vault.Node{}, err
	}
	if current.ID != id || current.Kind != kind {
		return vault.Node{}, vault.ErrStaleNode
	}
	return current, nil
}

func (a *App) TagCloud(req TagCloudRequest) Result[index.TagPage] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (index.TagPage, error) {
		if req.Cursor != "" && !validOpaqueID(req.Cursor) {
			return index.TagPage{}, vault.ErrOperation
		}
		// Root verification uses only the immutable workspace identity.
		if err := s.vault.VerifyIndexRoot(); err != nil {
			return index.TagPage{}, err
		}
		return s.index.Tags(ctx, req.Cursor)
	})
}

func (a *App) Backlinks(req NoteDetailsRequest) Result[NoteInfo] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (NoteInfo, error) {
		node, err := overviewVault(ctx, a, s, func(w *vault.Workspace) (vault.Node, error) {
			return checkOverviewNode(w, req.FileID, "note")
		})
		if err != nil {
			return NoteInfo{}, err
		}
		info, err := s.index.Info(ctx, node.Path)
		if err != nil {
			return NoteInfo{}, err
		}
		incoming, err := registerLinkSources(ctx, a, s, node.ID, true, info.Backlinks)
		return NoteInfo{
			Properties: info.Properties, Headings: info.Headings, Backlinks: incoming, Problems: info.Problems,
			Revision: info.Revision, Tags: info.Tags, Outgoing: info.Outgoing, IncomingCursor: info.IncomingCursor,
			OutgoingCursor: info.OutgoingCursor, Generation: info.Generation, Partial: info.Partial || len(incoming) != len(info.Backlinks),
		}, err
	})
}

func (a *App) NoteLinksPage(req NoteLinkRequest) Result[NoteLinkResponse] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (NoteLinkResponse, error) {
		if !validOpaqueID(req.Cursor) || !strings.HasPrefix(req.Revision, "sha256:") || len(req.Revision) != len("sha256:")+2*sha256.Size {
			return NoteLinkResponse{}, vault.ErrOperation
		}
		node, err := overviewVault(ctx, a, s, func(w *vault.Workspace) (vault.Node, error) {
			return checkOverviewNode(w, req.FileID, "note")
		})
		if err != nil {
			return NoteLinkResponse{}, err
		}
		page, err := s.index.Links(ctx, node.Path, req.Revision, req.Cursor, req.Incoming)
		if err != nil {
			return NoteLinkResponse{}, err
		}
		items, err := registerLinkSources(ctx, a, s, node.ID, req.Incoming, page.Items)
		return NoteLinkResponse{
			Items: items, NextCursor: page.NextCursor, Revision: page.Revision,
			Generation: page.Generation, Partial: page.Partial || len(items) != len(page.Items),
		}, err
	})
}

func registerLinkSources(ctx context.Context, a *App, s *active, fileID string, incoming bool, links []index.LinkItem) ([]Backlink, error) {
	return overviewVault(ctx, a, s, func(w *vault.Workspace) ([]Backlink, error) {
		if _, err := checkOverviewNode(w, fileID, "note"); err != nil {
			return nil, err
		}
		items := make([]Backlink, 0, len(links))
		seen := make(map[string]string)
		for _, link := range links {
			id := fileID
			if incoming {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				var known bool
				id, known = seen[link.Path]
				if !known {
					if node, err := w.Lookup(link.Path); err == nil && node.Kind == "note" {
						id = node.ID
					} else {
						s.index.Notify(link.Path)
					}
					seen[link.Path] = id
				}
			}
			if id != "" {
				items = append(items, Backlink{link, id})
			}
		}
		return items, nil
	})
}
