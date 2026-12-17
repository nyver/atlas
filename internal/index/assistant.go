package index

import (
	"context"
	"strings"

	"atlas/internal/search"
	"atlas/internal/vault"
)

type EvidenceChunk struct {
	Path, Revision, Hash string
	Ordinal              int
	Score                float64
}

type EvidenceResult struct {
	Chunks     []EvidenceChunk
	Partial    bool
	Generation uint64
}

// Evidence returns sections from a single live generation and never exposes a public MATCH input.
func (s *Service) Evidence(ctx context.Context, match, folder, file string, linked []string, limit int) (EvidenceResult, error) {
	if limit < 1 || limit > 30 || len(linked) > 30 || match == "" {
		return EvidenceResult{}, search.ErrQuery
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.active == nil {
		return EvidenceResult{}, ErrDisabled
	}
	s.mu.Lock()
	partial := s.status.Partial || s.status.Running
	s.mu.Unlock()
	where, values := restrictions(search.Query{}, folder, file)
	where += " AND f.kind IN ('md','mermaid','plantuml')"
	if len(linked) > 0 {
		params := markers(len(linked))
		where += ` AND EXISTS (
			SELECT 1 FROM links l JOIN files origin ON origin.id = l.from_id
			WHERE l.to_id = f.id AND l.state = 'resolved' AND origin.path_key IN (` + params + `)
			UNION ALL
			SELECT 1 FROM links l JOIN files origin ON origin.id = l.to_id
			WHERE l.from_id = f.id AND l.state = 'resolved' AND origin.path_key IN (` + params + `))
			AND f.path_key NOT IN (` + params + `)`
		for range 3 {
			for _, name := range linked {
				values = append(values, fileKey(name))
			}
		}
	}
	args := append([]any{match}, values...)
	args = append(args, limit)
	rows, err := s.active.reader.QueryContext(ctx, `
		SELECT f.path,f.revision,c.chunk_hash,c.ordinal,bm25(search_fts,0,3,0,8) AS score
		FROM search_fts JOIN chunks c ON c.id=search_fts.rowid JOIN files f ON f.id=c.file_id
		WHERE search_fts MATCH ? AND `+where+`
		ORDER BY score,f.norm_path,f.path,c.ordinal LIMIT ?`, args...)
	if err != nil {
		return EvidenceResult{}, sqliteError(err)
	}
	defer rows.Close()
	result := EvidenceResult{Partial: partial, Generation: s.generation}
	for rows.Next() {
		var chunk EvidenceChunk
		if err := rows.Scan(&chunk.Path, &chunk.Revision, &chunk.Hash, &chunk.Ordinal, &chunk.Score); err != nil {
			return EvidenceResult{}, sqliteError(err)
		}
		result.Chunks = append(result.Chunks, chunk)
	}
	return result, sqliteError(rows.Err())
}

// RefreshEvidence asks the index worker to apply a bounded, checked file update
// and waits for its commit. Cancellation also releases a waiting caller.
func (s *Service) RefreshEvidence(ctx context.Context, paths []string) error {
	if len(paths) == 0 || len(paths) > 30 {
		return search.ErrQuery
	}
	for _, name := range paths {
		if !vault.IndexPathAllowed(name) {
			return search.ErrQuery
		}
	}
	request := refreshRequest{ctx: ctx, paths: paths, reply: make(chan error, 1)}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ctx.Done():
		return s.ctx.Err()
	case s.refreshes <- request:
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.ctx.Done():
		return s.ctx.Err()
	case err := <-request.reply:
		return err
	}
}

func (s *Service) refresh(ctx context.Context, paths []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.active == nil {
		return ErrDisabled
	}
	full, err := s.applyEvents(ctx, s.active, paths, true)
	if full {
		s.requestReconcile()
		return ErrBusy
	}
	if err == nil {
		s.statusEvent("index.ready", func(status *Status) { status.Generation = s.generation })
	}
	return err
}

func EvidenceTextMatch(terms []string) string {
	return "body : (" + strings.Join(terms, " OR ") + ")"
}
