package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"

	"atlas/internal/document"
	"atlas/internal/vault"
)

type targetRef struct {
	key, anchor       string
	paths             []string
	fallback, blocked bool
	name              string
}

func targetFor(source, raw string, wiki bool) targetRef {
	target, anchor, _ := strings.Cut(strings.TrimSpace(raw), "#")
	target, err := url.PathUnescape(target)
	decodedAnchor, anchorErr := url.PathUnescape(anchor)
	out := targetRef{key: baseKey(target), anchor: decodedAnchor, name: document.Key(target)}
	if err != nil || anchorErr != nil || strings.HasPrefix(target, "/") || strings.ContainsAny(target, "\\:\x00?") {
		out.blocked = true
		return out
	}
	if target == "" {
		out.key = baseKey(source)
		out.paths = []string{source}
		return out
	}
	for _, part := range strings.Split(target, "/") {
		if part != ".." && part != "." && !vault.IndexPathAllowed(part) {
			out.blocked = true
			return out
		}
	}
	adjacent := path.Join(path.Dir(source), target)
	if !vault.IndexPathAllowed(adjacent) {
		out.blocked = true
		return out
	}
	out.paths = []string{adjacent}
	fromRoot := path.Clean(target)
	if wiki && adjacent != fromRoot && vault.IndexPathAllowed(fromRoot) {
		out.paths = append(out.paths, fromRoot)
	}
	out.fallback = wiki && !strings.Contains(target, "/") && path.Ext(target) == ""
	return out
}

type Candidate struct {
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Revision string `json:"revision"`
	id       int64
}

type Resolution struct {
	State      string      `json:"state"`
	Candidates []Candidate `json:"candidates"`
}

type LinkItem struct {
	Path     string `json:"path"`
	Label    string `json:"label"`
	Target   string `json:"target"`
	Relation string `json:"relation"`
	Line     int    `json:"line"`
	State    string `json:"state"`
	Revision string `json:"revision"`
	Snippet  string `json:"snippet"`
	Wiki     bool   `json:"wiki"`
}

type DocumentInfo struct {
	Properties     document.Properties `json:"properties"`
	Headings       []document.Heading  `json:"headings"`
	Backlinks      []LinkItem          `json:"backlinks"`
	Problems       []LinkItem          `json:"problems"`
	Outgoing       []LinkItem          `json:"outgoing"`
	Tags           []string            `json:"tags"`
	Revision       string              `json:"revision"`
	IncomingCursor string              `json:"incomingCursor"`
	OutgoingCursor string              `json:"outgoingCursor"`
	Generation     uint64              `json:"generation"`
	Partial        bool                `json:"partial"`
}

type LinkPage struct {
	Items      []LinkItem `json:"items"`
	NextCursor string     `json:"nextCursor"`
	Revision   string     `json:"revision"`
	Generation uint64     `json:"generation"`
	Partial    bool       `json:"partial"`
}

const (
	incomingLinks = "l.to_id=? AND l.state IN ('resolved','missing_anchor')"
	outgoingLinks = "l.from_id=?"
	linkPageLimit = 200
)

type queryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *store) resolve(ctx context.Context, source, raw string, wiki bool) (Resolution, error) {
	return resolveTarget(ctx, s.reader, targetFor(source, raw, wiki))
}

func resolveTarget(ctx context.Context, db queryer, ref targetRef) (Resolution, error) {
	result := Resolution{State: "missing", Candidates: []Candidate{}}
	if ref.blocked {
		result.State = "blocked"
		return result, nil
	}
	var matched []Candidate
	for _, relative := range ref.paths {
		key := document.Key(relative)
		found, err := candidates(ctx, db, "f.norm_path=?", key)
		if err != nil {
			return result, err
		}
		if len(found) == 0 && path.Ext(relative) == "" {
			found, err = candidates(ctx, db, "f.norm_path IN (?,?)", key+".md", key+".markdown")
			if err != nil {
				return result, err
			}
		}
		if len(found) != 0 {
			matched = found
			break
		}
	}
	if len(matched) == 0 && ref.fallback {
		found, err := candidates(ctx, db, `(f.basename_key=? AND f.kind='md')
			OR EXISTS(SELECT 1 FROM aliases a WHERE a.file_id=f.id AND a.alias_key=?)`, ref.key, ref.name)
		if err != nil {
			return result, err
		}
		matched = found
	}
	switch len(matched) {
	case 0:
		return result, nil
	case 1:
		result.State = "resolved"
		result.Candidates = matched
	default:
		result.State = "ambiguous"
		result.Candidates = matched
		return result, nil
	}
	if ref.anchor == "" {
		return result, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT line FROM headings WHERE file_id=? AND anchor_key=? ORDER BY line LIMIT 30",
		matched[0].id, document.Anchor(ref.anchor))
	if err != nil {
		return result, sqliteError(err)
	}
	defer rows.Close()
	options := []Candidate{}
	for rows.Next() {
		candidate := matched[0]
		if err := rows.Scan(&candidate.Line); err != nil {
			return result, err
		}
		options = append(options, candidate)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if len(options) == 0 {
		result.State = "missing_anchor"
	} else {
		result.Candidates = options
		if len(options) > 1 {
			result.State = "ambiguous"
		}
	}
	return result, nil
}

func candidates(ctx context.Context, db queryer, where string, args ...any) ([]Candidate, error) {
	rows, err := db.QueryContext(ctx, `SELECT f.id,f.path,f.revision FROM files f WHERE f.state='ready' AND (`+where+
		") ORDER BY f.path LIMIT 30", args...)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	var result []Candidate
	for rows.Next() {
		var item Candidate
		if err := rows.Scan(&item.id, &item.Path, &item.Revision); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func resolveKeys(ctx context.Context, tx *sql.Tx, keys map[string]struct{}) error {
	list := make([]string, 0, len(keys))
	for key := range keys {
		list = append(list, key)
	}
	sort.Strings(list)
	for block := range slices.Chunk(list, 200) {
		args := make([]any, 0, len(block))
		for _, key := range block {
			args = append(args, key)
		}
		if err := resolveEdges(ctx, tx, "AND l.target_key IN ("+markers(len(block))+")", args); err != nil {
			return err
		}
	}
	return nil
}

func resolveEdges(ctx context.Context, tx *sql.Tx, condition string, args []any) error {
	type edge struct {
		id          int64
		source, raw string
		wiki        bool
	}
	rows, err := tx.QueryContext(ctx, `SELECT l.id,f.path,l.raw_target,l.wiki FROM links l
		JOIN files f ON f.id=l.from_id WHERE f.state='ready' `+condition, args...)
	if err != nil {
		return err
	}
	var edges []edge
	for rows.Next() {
		var item edge
		if err := rows.Scan(&item.id, &item.source, &item.raw, &item.wiki); err != nil {
			rows.Close()
			return err
		}
		edges = append(edges, item)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, item := range edges {
		resolution, err := resolveTarget(ctx, tx, targetFor(item.source, item.raw, item.wiki))
		if err != nil {
			return err
		}
		var target sql.NullInt64
		if (resolution.State == "resolved" || resolution.State == "missing_anchor") && len(resolution.Candidates) == 1 {
			target = sql.NullInt64{Int64: resolution.Candidates[0].id, Valid: true}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE links SET to_id=?,state=? WHERE id=?", target, resolution.State, item.id); err != nil {
			return err
		}
	}
	return nil
}

// incomingForRewrite lists every backlink of a moved path with source
// revisions. Ambiguous links that could point at the moved path are returned
// flagged so the refactoring plan can report them before applying changes.
func (s *store) incomingForRewrite(ctx context.Context, relative string) ([]vault.IncomingLink, error) {
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, sqliteError(err)
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM files WHERE path_key=? AND state='ready'", fileKey(relative)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return []vault.IncomingLink{}, nil
	}
	if err != nil {
		return nil, sqliteError(err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.path,f.revision,l.raw_target,l.wiki,l.relation,l.line,l.state
		FROM links l JOIN files f ON f.id=l.from_id
		WHERE f.state='ready' AND (
			(l.to_id=? AND l.state IN ('resolved','missing_anchor')) OR l.state='ambiguous')
		ORDER BY f.path,l.line,l.id`, id)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []vault.IncomingLink{}
	for rows.Next() {
		var item vault.IncomingLink
		var state string
		if err := rows.Scan(&item.SourcePath, &item.Revision, &item.Raw, &item.Wiki, &item.Relation, &item.Line, &state); err != nil {
			return nil, err
		}
		if state == "ambiguous" {
			if !targetRefPointsAt(targetFor(item.SourcePath, item.Raw, item.Wiki), relative) {
				continue
			}
			item.Ambiguous = true
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, sqliteError(tx.Commit())
}

func targetRefPointsAt(ref targetRef, relative string) bool {
	for _, candidate := range ref.paths {
		if linkPathMatches(candidate, relative) {
			return true
		}
	}
	return ref.fallback && document.Kind(relative) == "md" && ref.key == baseKey(relative)
}

func linkPathMatches(candidate, target string) bool {
	if strings.EqualFold(candidate, target) {
		return true
	}
	if path.Ext(candidate) == "" {
		return strings.EqualFold(candidate+".md", target) || strings.EqualFold(candidate+".markdown", target)
	}
	return false
}

// brokenLinks lists every link whose target is unresolved in the index.
func (s *store) brokenLinks(ctx context.Context) ([]vault.BrokenLink, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT f.path,f.revision,l.raw_target,l.anchor,l.label,l.wiki,l.relation,l.line,l.state
		FROM links l JOIN files f ON f.id=l.from_id
		WHERE f.state='ready' AND l.state<>'resolved'
		ORDER BY f.path,l.line,l.id`)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []vault.BrokenLink{}
	for rows.Next() {
		var item vault.BrokenLink
		if err := rows.Scan(&item.SourcePath, &item.Revision, &item.Raw, &item.Anchor, &item.Label,
			&item.Wiki, &item.Relation, &item.Line, &item.State); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, sqliteError(rows.Err())
}

// filesWithTag lists ready notes carrying the normalized tag key.
func (s *store) filesWithTag(ctx context.Context, key string) ([]vault.TaggedFile, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT f.path,f.revision FROM tags t JOIN files f ON f.id=t.file_id
		WHERE f.kind='md' AND f.state='ready' AND t.tag_key=? ORDER BY f.path`, key)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []vault.TaggedFile{}
	for rows.Next() {
		var item vault.TaggedFile
		if err := rows.Scan(&item.Path, &item.Revision); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, sqliteError(rows.Err())
}

// anchorLinks lists links with a fragment pointing at the ready target file.
func (s *store) anchorLinks(ctx context.Context, relative string) ([]vault.AnchorLink, error) {
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, sqliteError(err)
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM files WHERE path_key=? AND state='ready'", fileKey(relative)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return []vault.AnchorLink{}, nil
	}
	if err != nil {
		return nil, sqliteError(err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT f.path,f.revision,l.raw_target,l.anchor,l.wiki,l.relation,l.line
		FROM links l JOIN files f ON f.id=l.from_id
		WHERE l.to_id=? AND l.anchor<>'' AND l.state IN ('resolved','missing_anchor') AND f.state='ready'
		ORDER BY f.path,l.line,l.id`, id)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []vault.AnchorLink{}
	for rows.Next() {
		var item vault.AnchorLink
		if err := rows.Scan(&item.SourcePath, &item.Revision, &item.Raw, &item.Anchor, &item.Wiki, &item.Relation, &item.Line); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, sqliteError(tx.Commit())
}

func (s *store) documentInfo(ctx context.Context, relative string) (DocumentInfo, error) {
	out := DocumentInfo{
		Headings: []document.Heading{}, Backlinks: []LinkItem{}, Problems: []LinkItem{}, Outgoing: []LinkItem{}, Tags: []string{},
	}
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, sqliteError(err)
	}
	defer tx.Rollback()
	var meta string
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id,meta_json,revision FROM files WHERE path_key=? AND state='ready'", fileKey(relative)).
		Scan(&id, &meta, &out.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, sqliteError(err)
	}
	if err := json.Unmarshal([]byte(meta), &out.Properties); err != nil {
		return out, ErrCorrupt
	}
	rows, err := tx.QueryContext(ctx, "SELECT title,level,line FROM headings WHERE file_id=? ORDER BY line", id)
	if err != nil {
		return out, sqliteError(err)
	}
	for rows.Next() {
		var h document.Heading
		if err := rows.Scan(&h.Title, &h.Level, &h.Line); err != nil {
			rows.Close()
			return out, err
		}
		out.Headings = append(out.Headings, h)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return out, err
	}
	out.Tags, err = documentTags(ctx, tx, id)
	if err != nil {
		return out, err
	}
	out.Backlinks, err = related(ctx, tx, incomingLinks, id, linkPageLimit+1, 0)
	if err != nil {
		return out, err
	}
	out.Outgoing, err = related(ctx, tx, outgoingLinks, id, linkPageLimit+1, 0)
	if err != nil {
		return out, err
	}
	out.Problems, err = related(ctx, tx, "l.from_id=? AND l.state<>'resolved'", id, linkPageLimit, 0)
	if err != nil {
		return out, err
	}
	return out, sqliteError(tx.Commit())
}

func documentTags(ctx context.Context, tx *sql.Tx, id int64) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT tag_key FROM tags WHERE file_id=? AND tag_key<>'' ORDER BY tag_key", id)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	tags := []string{}
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, sqliteError(err)
		}
		tags = append(tags, tag)
	}
	return tags, sqliteError(rows.Err())
}

func (s *store) documentLinkPage(ctx context.Context, relative, revision string, incoming bool, offset int) ([]LinkItem, error) {
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, sqliteError(err)
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM files WHERE path_key=? AND state='ready' AND revision=?", fileKey(relative), revision).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrCursor
	}
	if err != nil {
		return nil, sqliteError(err)
	}
	where := outgoingLinks
	if incoming {
		where = incomingLinks
	}
	items, err := related(ctx, tx, where, id, linkPageLimit+1, offset)
	if err != nil {
		return nil, err
	}
	return items, sqliteError(tx.Commit())
}

func related(ctx context.Context, tx *sql.Tx, where string, id int64, limit, offset int) ([]LinkItem, error) {
	rows, err := tx.QueryContext(ctx, `SELECT f.path,l.label,l.raw_target,l.relation,l.line,l.state,f.revision,l.wiki,
		COALESCE((SELECT c.body FROM chunks c WHERE c.file_id=f.id AND c.first_line<=l.line AND c.last_line>=l.line ORDER BY c.ordinal LIMIT 1),''),
		COALESCE((SELECT c.first_line FROM chunks c WHERE c.file_id=f.id AND c.first_line<=l.line AND c.last_line>=l.line ORDER BY c.ordinal LIMIT 1),l.line)
		FROM links l JOIN files f ON f.id=l.from_id WHERE f.state='ready' AND `+where+
		" ORDER BY f.path,l.line,l.id LIMIT ? OFFSET ?", id, limit, offset)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	items := []LinkItem{}
	for rows.Next() {
		var item LinkItem
		var body string
		var first int
		if err := rows.Scan(&item.Path, &item.Label, &item.Target, &item.Relation, &item.Line, &item.State, &item.Revision, &item.Wiki, &body, &first); err != nil {
			return nil, err
		}
		lines := strings.Split(body, "\n")
		if offset := item.Line - first; offset >= 0 && offset < len(lines) {
			line := []rune(strings.TrimSpace(lines[offset]))
			item.Snippet = string(line[:min(240, len(line))])
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
