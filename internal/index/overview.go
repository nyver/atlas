package index

import (
	"context"
	"database/sql"
	"encoding/json"
)

const (
	graphNodeLimit = 500
	graphEdgeLimit = 2500
)

type GraphNode struct {
	ID          int64
	Path, Title string
}

type GraphEdge struct {
	FromID int64 `json:"fromId"`
	ToID   int64 `json:"toId"`
}

type GraphSnapshot struct {
	Nodes      []GraphNode
	Edges      []GraphEdge
	Limited    bool
	Generation uint64
	Partial    bool
}

type TagCount struct {
	Key       string `json:"key"`
	Documents int    `json:"documents"`
}

type TagPage struct {
	Items      []TagCount `json:"items"`
	NextCursor string     `json:"nextCursor"`
	Generation uint64     `json:"generation"`
	Partial    bool       `json:"partial"`
}

const tagPageLimit = 60
const tagCounts = `SELECT t.tag_key,COUNT(*) AS documents
	FROM tags t JOIN files f ON f.id=t.file_id WHERE f.kind='md' AND f.state='ready' AND t.tag_key<>''
	GROUP BY t.tag_key ORDER BY documents DESC,t.tag_key LIMIT ? OFFSET ?`

func (s *Service) Tags(ctx context.Context, cursor string) (TagPage, error) {
	return readIndex(s, func(store *store, generation uint64, partial bool) (TagPage, error) {
		const key = "tag-cloud"
		offset, err := s.pageOffset(cursor, key)
		if err != nil {
			return TagPage{}, err
		}
		items, err := store.tags(ctx, tagPageLimit+1, offset)
		if err != nil {
			return TagPage{}, err
		}
		page := TagPage{Items: items, Generation: generation, Partial: partial}
		if len(items) > tagPageLimit {
			page.Items = items[:tagPageLimit]
			page.NextCursor = s.nextPage(key, offset+tagPageLimit)
		}
		return page, nil
	})
}

func (s *store) tags(ctx context.Context, limit, offset int) ([]TagCount, error) {
	rows, err := s.reader.QueryContext(ctx, tagCounts, limit, offset)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []TagCount{}
	for rows.Next() {
		var item TagCount
		if err := rows.Scan(&item.Key, &item.Documents); err != nil {
			return nil, sqliteError(err)
		}
		items = append(items, item)
	}
	return items, sqliteError(rows.Err())
}

const graphNodeColumns = `SELECT id,path,CASE WHEN length(title)>512 THEN substr(title,1,511)||'…' ELSE title END FROM files`
const graphNodesAll = graphNodeColumns + `
	WHERE kind='md' AND state='ready' ORDER BY path_key LIMIT ?`
const graphNodesInFolder = graphNodeColumns + `
	WHERE path_key>=? AND path_key<? AND kind='md' AND state='ready' ORDER BY path_key LIMIT ?`
const graphEdges = `WITH visible(id) AS MATERIALIZED (SELECT value FROM json_each(?))
	SELECT DISTINCT l.from_id,l.to_id FROM links l INDEXED BY links_from
	WHERE l.from_id IN (SELECT id FROM visible) AND l.to_id IN (SELECT id FROM visible)
	  AND l.from_id<>l.to_id AND l.state IN ('resolved','missing_anchor')
	ORDER BY l.from_id,l.to_id LIMIT ?`

func (s *Service) Graph(ctx context.Context, folder string) (GraphSnapshot, error) {
	return readIndex(s, func(store *store, generation uint64, partial bool) (GraphSnapshot, error) {
		graph, err := store.graph(ctx, folder)
		graph.Generation, graph.Partial = generation, partial
		return graph, err
	})
}

func readIndex[T any](s *Service, read func(*store, uint64, bool) (T, error)) (T, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.active == nil || s.active.corrupt.Load() {
		var zero T
		return zero, s.unavailable()
	}
	s.mu.Lock()
	partial := s.status.Partial || s.status.Running
	s.mu.Unlock()
	value, err := read(s.active, s.generation, partial)
	return value, s.active.checked(err)
}

func (s *store) graph(ctx context.Context, folder string) (GraphSnapshot, error) {
	graph := GraphSnapshot{Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return graph, sqliteError(err)
	}
	defer tx.Rollback()

	query, args := graphNodesAll, []any{graphNodeLimit + 1}
	if folder != "" && folder != "." {
		key := fileKey(folder)
		query, args = graphNodesInFolder, []any{key + "/", key + "0", graphNodeLimit + 1}
	}
	graph.Nodes, err = readGraphNodes(ctx, tx, query, args)
	if err != nil {
		return graph, err
	}
	if len(graph.Nodes) > graphNodeLimit {
		graph.Limited = true
		graph.Nodes = graph.Nodes[:graphNodeLimit]
	}
	if len(graph.Nodes) > 0 {
		graph.Edges, err = readGraphEdges(ctx, tx, graph.Nodes)
		if err != nil {
			return graph, err
		}
		if len(graph.Edges) > graphEdgeLimit {
			graph.Limited = true
			graph.Edges = graph.Edges[:graphEdgeLimit]
		}
	}
	return graph, sqliteError(tx.Commit())
}

func readGraphNodes(ctx context.Context, tx *sql.Tx, query string, args []any) ([]GraphNode, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	nodes := []GraphNode{}
	for rows.Next() {
		var node GraphNode
		if err := rows.Scan(&node.ID, &node.Path, &node.Title); err != nil {
			return nil, sqliteError(err)
		}
		nodes = append(nodes, node)
	}
	return nodes, sqliteError(rows.Err())
}

func readGraphEdges(ctx context.Context, tx *sql.Tx, nodes []GraphNode) ([]GraphEdge, error) {
	ids := make([]int64, len(nodes))
	for i, node := range nodes {
		ids[i] = node.ID
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, graphEdges, string(encoded), graphEdgeLimit+1)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	edges := []GraphEdge{}
	for rows.Next() {
		var edge GraphEdge
		if err := rows.Scan(&edge.FromID, &edge.ToID); err != nil {
			return nil, sqliteError(err)
		}
		edges = append(edges, edge)
	}
	return edges, sqliteError(rows.Err())
}
