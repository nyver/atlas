package index

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const (
	collectionPageLimit = 100
	problemPageLimit    = 100
)

type FileEntry struct {
	ID        int64
	Path      string
	Title     string
	Revision  string
	Available bool
}

type FilePage struct {
	Items      []FileEntry `json:"items"`
	NextCursor string      `json:"nextCursor"`
	Generation uint64      `json:"generation"`
	Partial    bool        `json:"partial"`
}

type ProblemItem struct {
	LinkID   int64  `json:"linkId"`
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
	Items      []ProblemItem `json:"items"`
	NextCursor string        `json:"nextCursor"`
	Generation uint64        `json:"generation"`
	Partial    bool          `json:"partial"`
}

func (s *Service) RecentDocuments(ctx context.Context, cursor string) (FilePage, error) {
	return readIndex(s, func(store *store, generation uint64, partial bool) (FilePage, error) {
		const key = "recent-documents"
		offset, err := s.pageOffset(cursor, key)
		if err != nil {
			return FilePage{}, err
		}
		items, err := store.recentDocuments(ctx, collectionPageLimit+1, offset)
		if err != nil {
			return FilePage{}, err
		}
		page := FilePage{Items: items, Generation: generation, Partial: partial}
		if len(items) > collectionPageLimit {
			page.Items = items[:collectionPageLimit]
			page.NextCursor = s.nextPage(key, offset+collectionPageLimit)
		}
		return page, nil
	})
}

func (s *store) recentDocuments(ctx context.Context, limit, offset int) ([]FileEntry, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT f.id,f.path,
		CASE WHEN length(f.title)>512 THEN substr(f.title,1,511)||'…' ELSE f.title END,
		f.revision FROM files f WHERE f.kind='md' AND f.state='ready'
		ORDER BY f.mtime_ns DESC,f.path_key,f.id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []FileEntry{}
	for rows.Next() {
		item := FileEntry{Available: true}
		if err := rows.Scan(&item.ID, &item.Path, &item.Title, &item.Revision); err != nil {
			return nil, sqliteError(err)
		}
		items = append(items, item)
	}
	return items, sqliteError(rows.Err())
}

type favoritePath struct {
	Path string `json:"path"`
	Key  string `json:"key"`
}

func favoritesKey(paths []string, settingsRevision string) string {
	sum := sha256.New()
	for _, value := range paths {
		sum.Write([]byte(strings.ToLower(value)))
		sum.Write([]byte{0})
	}
	return fmt.Sprintf("favorites:%q:%s", settingsRevision, hex.EncodeToString(sum.Sum(nil)))
}

func prepareFavoritePaths(paths []string) []favoritePath {
	result := make([]favoritePath, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, value := range paths {
		key := strings.ToLower(value)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, favoritePath{Path: value, Key: key})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Key != result[j].Key {
			return result[i].Key < result[j].Key
		}
		return result[i].Path < result[j].Path
	})
	return result
}

func (s *Service) FavoriteDocuments(ctx context.Context, paths []string, settingsRevision, cursor string) (FilePage, error) {
	prepared := prepareFavoritePaths(paths)
	key := favoritesKeyFromPrepared(prepared, settingsRevision)
	return readIndex(s, func(store *store, generation uint64, partial bool) (FilePage, error) {
		offset, err := s.pageOffset(cursor, key)
		if err != nil {
			return FilePage{}, err
		}
		items, err := store.favoriteDocuments(ctx, prepared, collectionPageLimit+1, offset)
		if err != nil {
			return FilePage{}, err
		}
		page := FilePage{Items: items, Generation: generation, Partial: partial}
		if len(items) > collectionPageLimit {
			page.Items = items[:collectionPageLimit]
			page.NextCursor = s.nextPage(key, offset+collectionPageLimit)
		}
		return page, nil
	})
}

func favoritesKeyFromPrepared(paths []favoritePath, settingsRevision string) string {
	list := make([]string, len(paths))
	for i, item := range paths {
		list[i] = item.Path
	}
	return favoritesKey(list, settingsRevision)
}

func (s *store) favoriteDocuments(ctx context.Context, paths []favoritePath, limit, offset int) ([]FileEntry, error) {
	if len(paths) == 0 {
		return []FileEntry{}, nil
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		return nil, err
	}
	rows, err := s.reader.QueryContext(ctx, `WITH chosen(value) AS MATERIALIZED (SELECT value FROM json_each(?))
		SELECT json_extract(c.value,'$.path'),f.id,f.title,f.revision
		FROM chosen c LEFT JOIN files f ON f.path_key=json_extract(c.value,'$.key')
		  AND f.kind='md' AND f.state='ready'
		ORDER BY json_extract(c.value,'$.key'),json_extract(c.value,'$.path') LIMIT ? OFFSET ?`,
		string(encoded), limit, offset)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []FileEntry{}
	for rows.Next() {
		var item FileEntry
		var id sql.NullInt64
		var title, revision sql.NullString
		if err := rows.Scan(&item.Path, &id, &title, &revision); err != nil {
			return nil, sqliteError(err)
		}
		if id.Valid && title.Valid && revision.Valid {
			item.ID, item.Title, item.Revision, item.Available = id.Int64, title.String, revision.String, true
		}
		items = append(items, item)
	}
	return items, sqliteError(rows.Err())
}

func (s *Service) Orphans(ctx context.Context, cursor string) (FilePage, error) {
	return readIndex(s, func(store *store, generation uint64, partial bool) (FilePage, error) {
		const key = "orphan-notes"
		offset, err := s.pageOffset(cursor, key)
		if err != nil {
			return FilePage{}, err
		}
		items, err := store.orphans(ctx, collectionPageLimit+1, offset)
		if err != nil {
			return FilePage{}, err
		}
		page := FilePage{Items: items, Generation: generation, Partial: partial}
		if len(items) > collectionPageLimit {
			page.Items = items[:collectionPageLimit]
			page.NextCursor = s.nextPage(key, offset+collectionPageLimit)
		}
		return page, nil
	})
}

func (s *store) orphans(ctx context.Context, limit, offset int) ([]FileEntry, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT f.id,f.path,
		CASE WHEN length(f.title)>512 THEN substr(f.title,1,511)||'…' ELSE f.title END,f.revision
		FROM files f
		WHERE f.kind='md' AND f.state='ready'
		  AND NOT EXISTS (
		    SELECT 1 FROM links l JOIN files tf ON tf.id=l.to_id
		    WHERE l.from_id=f.id AND l.from_id<>l.to_id
		      AND l.state IN ('resolved','missing_anchor')
		      AND tf.kind='md' AND tf.state='ready')
		  AND NOT EXISTS (
		    SELECT 1 FROM links l JOIN files sf ON sf.id=l.from_id
		    WHERE l.to_id=f.id AND l.from_id<>l.to_id
		      AND l.state IN ('resolved','missing_anchor')
		      AND sf.kind='md' AND sf.state='ready')
		ORDER BY f.path_key LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []FileEntry{}
	for rows.Next() {
		item := FileEntry{Available: true}
		if err := rows.Scan(&item.ID, &item.Path, &item.Title, &item.Revision); err != nil {
			return nil, sqliteError(err)
		}
		items = append(items, item)
	}
	return items, sqliteError(rows.Err())
}

func validProblemState(state string) bool {
	switch state {
	case "", "missing", "missing_anchor", "ambiguous":
		return true
	default:
		return false
	}
}

func (s *Service) Problems(ctx context.Context, state, cursor string) (ProblemPage, error) {
	if !validProblemState(state) {
		return ProblemPage{}, ErrCursor
	}
	key := fmt.Sprintf("problems:%q", state)
	return readIndex(s, func(store *store, generation uint64, partial bool) (ProblemPage, error) {
		offset, err := s.pageOffset(cursor, key)
		if err != nil {
			return ProblemPage{}, err
		}
		items, err := store.problems(ctx, state, problemPageLimit+1, offset)
		if err != nil {
			return ProblemPage{}, err
		}
		page := ProblemPage{Items: items, Generation: generation, Partial: partial}
		if len(items) > problemPageLimit {
			page.Items = items[:problemPageLimit]
			page.NextCursor = s.nextPage(key, offset+problemPageLimit)
		}
		return page, nil
	})
}

func (s *store) problems(ctx context.Context, state string, limit, offset int) ([]ProblemItem, error) {
	query := `SELECT l.id,f.path,f.revision,l.raw_target,l.label,l.relation,l.line,l.state,l.wiki,
		COALESCE((SELECT c.body FROM chunks c WHERE c.file_id=f.id AND c.first_line<=l.line AND c.last_line>=l.line ORDER BY c.ordinal LIMIT 1),''),
		COALESCE((SELECT c.first_line FROM chunks c WHERE c.file_id=f.id AND c.first_line<=l.line AND c.last_line>=l.line ORDER BY c.ordinal LIMIT 1),l.line)
		FROM links l JOIN files f ON f.id=l.from_id
		WHERE f.kind='md' AND f.state='ready' AND l.state IN ('missing','missing_anchor','ambiguous')`
	args := []any{}
	if state != "" {
		query += ` AND l.state=?`
		args = append(args, state)
	}
	query += ` ORDER BY f.path_key,l.line,l.id LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []ProblemItem{}
	for rows.Next() {
		var item ProblemItem
		var body string
		var first int
		if err := rows.Scan(&item.LinkID, &item.Path, &item.Revision, &item.Target, &item.Label, &item.Relation,
			&item.Line, &item.State, &item.Wiki, &body, &first); err != nil {
			return nil, sqliteError(err)
		}
		lines := strings.Split(body, "\n")
		if offset := item.Line - first; offset >= 0 && offset < len(lines) {
			line := []rune(strings.TrimSpace(lines[offset]))
			item.Snippet = string(line[:min(240, len(line))])
		}
		items = append(items, item)
	}
	return items, sqliteError(rows.Err())
}
