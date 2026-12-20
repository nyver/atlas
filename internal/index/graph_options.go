package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

const arrowReadyPredicate = `l.from_id<>l.to_id AND l.state IN ('resolved','missing_anchor')
	AND sf.kind='md' AND sf.state='ready' AND tf.kind='md' AND tf.state='ready'`

type GraphInput struct {
	Folder   string
	Center   string
	Depth    int
	ExactTag string
	Relation string
}

func (s *Service) GraphFiltered(ctx context.Context, input GraphInput) (GraphSnapshot, error) {
	return readIndex(s, func(store *store, generation uint64, partial bool) (GraphSnapshot, error) {
		graph, err := store.graphFiltered(ctx, input)
		graph.Generation, graph.Partial = generation, partial
		return graph, err
	})
}

func (s *store) graphFiltered(ctx context.Context, input GraphInput) (GraphSnapshot, error) {
	if input.Center == "" {
		return s.generalGraph(ctx, input)
	}
	return s.localGraph(ctx, input)
}

func appendGraphFilters(query string, args []any, alias, folder, tag string) (string, []any) {
	if folder != "" && folder != "." {
		key := fileKey(folder)
		query += ` AND ` + alias + `.path_key>=? AND ` + alias + `.path_key<?`
		args = append(args, key+"/", key+"0")
	}
	if tag != "" {
		query += ` AND EXISTS(SELECT 1 FROM tags t WHERE t.file_id=` + alias + `.id AND t.tag_key=?)`
		args = append(args, tag)
	}
	return query, args
}

func graphNodeSelect() string {
	return `SELECT f.id,f.path,CASE WHEN length(f.title)>512 THEN substr(f.title,1,511)||'…' ELSE f.title END
		FROM files f WHERE f.kind='md' AND f.state='ready'`
}

func (s *store) generalGraph(ctx context.Context, input GraphInput) (GraphSnapshot, error) {
	graph := GraphSnapshot{Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return graph, sqliteError(err)
	}
	defer tx.Rollback()
	query, args := appendGraphFilters(graphNodeSelect(), nil, "f", input.Folder, input.ExactTag)
	query += ` ORDER BY f.path_key LIMIT ?`
	args = append(args, graphNodeLimit+1)
	graph.Nodes, err = readGraphNodes(ctx, tx, query, args)
	if err != nil {
		return graph, err
	}
	if len(graph.Nodes) > graphNodeLimit {
		graph.Limited = true
		graph.Nodes = graph.Nodes[:graphNodeLimit]
	}
	if len(graph.Nodes) > 0 {
		graph.Edges, err = readGraphEdgesFiltered(ctx, tx, graph.Nodes, input.Relation, graphEdgeLimit+1)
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

func readGraphEdgesFiltered(ctx context.Context, tx *sql.Tx, nodes []GraphNode, relation string, limit int) ([]GraphEdge, error) {
	ids := make([]int64, len(nodes))
	for i, node := range nodes {
		ids[i] = node.ID
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	statement := `WITH visible(id) AS MATERIALIZED (SELECT value FROM json_each(?))
		SELECT DISTINCT l.from_id,l.to_id FROM links l INDEXED BY links_from
		WHERE l.from_id IN (SELECT id FROM visible) AND l.to_id IN (SELECT id FROM visible)
		  AND l.from_id<>l.to_id AND l.state IN ('resolved','missing_anchor')`
	args := []any{string(encoded)}
	if relation != "" {
		statement += ` AND l.relation=?`
		args = append(args, relation)
	}
	statement += ` ORDER BY l.from_id,l.to_id LIMIT ?`
	args = append(args, limit)
	rows, err := tx.QueryContext(ctx, statement, args...)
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

func (s *store) localGraph(ctx context.Context, input GraphInput) (GraphSnapshot, error) {
	graph := GraphSnapshot{Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	depth := input.Depth
	if depth < 1 {
		depth = 1
	}
	if depth > 3 {
		depth = 3
	}
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return graph, sqliteError(err)
	}
	defer tx.Rollback()
	var center GraphNode
	err = tx.QueryRowContext(ctx, `SELECT id,path,CASE WHEN length(title)>512 THEN substr(title,1,511)||'…' ELSE title END
		FROM files WHERE path_key=? AND kind='md' AND state='ready'`, fileKey(input.Center)).
		Scan(&center.ID, &center.Path, &center.Title)
	if err == sql.ErrNoRows {
		return graph, sqliteError(tx.Commit())
	}
	if err != nil {
		return graph, sqliteError(err)
	}
	nodes := []GraphNode{center}
	visited := map[int64]bool{center.ID: true}
	previous := []int64{center.ID}
	var traversal []GraphEdge
	traversalSet := map[GraphEdge]bool{}
	limited := false
	for d := 1; d <= depth && len(nodes) < graphNodeLimit; d++ {
		remaining := graphNodeLimit - len(nodes)
		neighbors, err := readLocalNeighbors(ctx, tx, input, previous, visited, remaining+1)
		if err != nil {
			return graph, err
		}
		if len(neighbors) > remaining {
			neighbors = neighbors[:remaining]
			limited = true
		}
		if len(neighbors) == 0 {
			break
		}
		nextIDs := make([]int64, len(neighbors))
		for i, node := range neighbors {
			nextIDs[i] = node.ID
		}
		edgeLimit := graphEdgeLimit + 1 - len(traversal)
		if edgeLimit > 0 {
			layerEdges, err := readLayerEdges(ctx, tx, input.Relation, previous, nextIDs, edgeLimit)
			if err != nil {
				return graph, err
			}
			for _, edge := range layerEdges {
				if traversalSet[edge] {
					continue
				}
				traversalSet[edge] = true
				traversal = append(traversal, edge)
			}
		} else {
			limited = true
		}
		for _, node := range neighbors {
			visited[node.ID] = true
			nodes = append(nodes, node)
		}
		previous = nextIDs
		if limited {
			break
		}
	}
	graph.Nodes = nodes
	edges := append([]GraphEdge{}, traversal...)
	if len(edges) > graphEdgeLimit {
		edges = edges[:graphEdgeLimit]
		limited = true
	}
	// Add all remaining directed pairs among visible nodes in a stable order.
	remainingEdges := graphEdgeLimit + 1 - len(edges)
	if remainingEdges > 0 {
		ids := make([]int64, len(nodes))
		for i, node := range nodes {
			ids[i] = node.ID
		}
		encoded, err := json.Marshal(ids)
		if err != nil {
			return graph, err
		}
		statement := `WITH visible(id) AS MATERIALIZED (SELECT value FROM json_each(?))
			SELECT DISTINCT l.from_id,l.to_id,sf.path_key,tf.path_key FROM links l INDEXED BY links_from
			JOIN files sf ON sf.id=l.from_id
			JOIN files tf ON tf.id=l.to_id
			WHERE l.from_id IN (SELECT id FROM visible) AND l.to_id IN (SELECT id FROM visible)
			  AND ` + arrowReadyPredicate
		args := []any{string(encoded)}
		if input.Relation != "" {
			statement += ` AND l.relation=?`
			args = append(args, input.Relation)
		}
		statement += ` ORDER BY sf.path_key,tf.path_key,l.from_id,l.to_id LIMIT ?`
		args = append(args, graphEdgeLimit+1+len(traversalSet))
		rows, err := tx.QueryContext(ctx, statement, args...)
		if err != nil {
			return graph, sqliteError(err)
		}
		extra := []GraphEdge{}
		for rows.Next() {
			var edge GraphEdge
			var fromKey, toKey string
			if err := rows.Scan(&edge.FromID, &edge.ToID, &fromKey, &toKey); err != nil {
				rows.Close()
				return graph, sqliteError(err)
			}
			if traversalSet[edge] {
				continue
			}
			extra = append(extra, edge)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return graph, sqliteError(err)
		}
		if err := rows.Close(); err != nil {
			return graph, sqliteError(err)
		}
		if len(extra) > remainingEdges {
			limited = true
			extra = extra[:remainingEdges]
		}
		edges = append(edges, extra...)
	}
	if len(edges) > graphEdgeLimit {
		limited = true
		edges = edges[:graphEdgeLimit]
	}
	graph.Edges = edges
	graph.Limited = limited
	return graph, sqliteError(tx.Commit())
}

func readLocalNeighbors(ctx context.Context, tx *sql.Tx, input GraphInput, previous []int64, visited map[int64]bool, limit int) ([]GraphNode, error) {
	encodedPrevious, err := json.Marshal(previous)
	if err != nil {
		return nil, err
	}
	visitedIDs := make([]int64, 0, len(visited))
	for id := range visited {
		visitedIDs = append(visitedIDs, id)
	}
	encodedVisited, err := json.Marshal(visitedIDs)
	if err != nil {
		return nil, err
	}
	relationFilter := ""
	if input.Relation != "" {
		relationFilter = ` AND l.relation=?`
	}
	statement := `WITH current_ids(id) AS MATERIALIZED (SELECT value FROM json_each(?)),
		neighbors(id) AS (
		  SELECT l.to_id FROM links l INDEXED BY links_from
		  WHERE l.from_id IN (SELECT id FROM current_ids)
		    AND l.from_id<>l.to_id AND l.state IN ('resolved','missing_anchor')` + relationFilter + `
		  UNION
		  SELECT l.from_id FROM links l INDEXED BY links_back
		  WHERE l.to_id IN (SELECT id FROM current_ids)
		    AND l.from_id<>l.to_id AND l.state IN ('resolved','missing_anchor')` + relationFilter + `
		)
		SELECT f.id,f.path,CASE WHEN length(f.title)>512 THEN substr(f.title,1,511)||'…' ELSE f.title END
		FROM files f JOIN neighbors n ON n.id=f.id
		WHERE f.kind='md' AND f.state='ready' AND f.id NOT IN (SELECT value FROM json_each(?))`
	args := []any{string(encodedPrevious)}
	if input.Relation != "" {
		args = append(args, input.Relation, input.Relation)
	}
	args = append(args, string(encodedVisited))
	statement, args = appendGraphFilters(statement, args, "f", input.Folder, input.ExactTag)
	statement += ` ORDER BY f.path_key LIMIT ?`
	args = append(args, limit)
	rows, err := tx.QueryContext(ctx, statement, args...)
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

func readLayerEdges(ctx context.Context, tx *sql.Tx, relation string, previous, next []int64, limit int) ([]GraphEdge, error) {
	encodedPrevious, err := json.Marshal(previous)
	if err != nil {
		return nil, err
	}
	encodedNext, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	statement := `SELECT DISTINCT l.from_id,l.to_id,sf.path_key,tf.path_key FROM links l
		JOIN files sf ON sf.id=l.from_id
		JOIN files tf ON tf.id=l.to_id
		WHERE ` + arrowReadyPredicate + `
		  AND ((l.from_id IN (SELECT value FROM json_each(?)) AND l.to_id IN (SELECT value FROM json_each(?)))
		    OR (l.from_id IN (SELECT value FROM json_each(?)) AND l.to_id IN (SELECT value FROM json_each(?))))`
	args := []any{string(encodedPrevious), string(encodedNext), string(encodedNext), string(encodedPrevious)}
	if relation != "" {
		statement += ` AND l.relation=?`
		args = append(args, relation)
	}
	statement += ` ORDER BY sf.path_key,tf.path_key,l.from_id,l.to_id LIMIT ?`
	args = append(args, limit)
	rows, err := tx.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	edges := []GraphEdge{}
	for rows.Next() {
		var edge GraphEdge
		var fromKey, toKey string
		if err := rows.Scan(&edge.FromID, &edge.ToID, &fromKey, &toKey); err != nil {
			return nil, sqliteError(err)
		}
		edges = append(edges, edge)
	}
	return edges, sqliteError(rows.Err())
}

func normalizeRelation(value string) bool {
	switch strings.ToLower(value) {
	case "", "wiki", "markdown", "embed", "property":
		return true
	default:
		return false
	}
}
