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

// EvidencePaths limits external retrieval. A non-nil policy with no allows matches nothing.
type EvidencePaths struct {
	Allow, Deny []string
}

func PathWithin(name, directory string) bool {
	if directory == "." {
		return true
	}
	name, directory = fileKey(name), fileKey(directory)
	return name == directory || strings.HasPrefix(name, directory+"/")
}

func (p EvidencePaths) Permits(name string) bool {
	for _, directory := range p.Deny {
		if PathWithin(name, directory) {
			return false
		}
	}
	for _, directory := range p.Allow {
		if PathWithin(name, directory) {
			return true
		}
	}
	return false
}

func pathCondition(paths []string) (string, []any) {
	var terms []string
	var args []any
	for _, value := range paths {
		if value == "." {
			return "1", nil
		}
		key := fileKey(value)
		terms = append(terms, "(f.path_key=? OR (f.path_key>=? AND f.path_key<?))")
		args = append(args, key, key+"/", key+"0")
	}
	if len(terms) == 0 {
		return "0", nil
	}
	return "(" + strings.Join(terms, " OR ") + ")", args
}

// Evidence returns sections from a single live generation and never exposes a public MATCH input.
func (s *Service) Evidence(ctx context.Context, match, folder, file string, linked []string, limit int, paths *EvidencePaths) (EvidenceResult, error) {
	if limit < 1 || limit > 30 || len(linked) > 30 || match == "" {
		return EvidenceResult{}, search.ErrQuery
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.active == nil || s.active.corrupt.Load() {
		return EvidenceResult{}, s.unavailable()
	}
	s.mu.Lock()
	partial := s.status.Partial || s.status.Running
	s.mu.Unlock()
	where, values := restrictions(search.Query{}, folder, file)
	if paths != nil {
		if folder != "" {
			var scope string
			var args []any
			where, values = restrictions(search.Query{}, "", file)
			scope, args = pathCondition([]string{folder})
			where += " AND " + scope
			values = append(values, args...)
		}
		allow, allowed := pathCondition(paths.Allow)
		deny, denied := pathCondition(paths.Deny)
		where += " AND " + allow + " AND NOT " + deny
		values = append(values, allowed...)
		values = append(values, denied...)
	}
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
		return EvidenceResult{}, s.active.checked(err)
	}
	defer rows.Close()
	result := EvidenceResult{Partial: partial, Generation: s.generation}
	for rows.Next() {
		var chunk EvidenceChunk
		if err := rows.Scan(&chunk.Path, &chunk.Revision, &chunk.Hash, &chunk.Ordinal, &chunk.Score); err != nil {
			return EvidenceResult{}, s.active.checked(err)
		}
		result.Chunks = append(result.Chunks, chunk)
	}
	return result, s.active.checked(rows.Err())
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
