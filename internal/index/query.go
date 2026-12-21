package index

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"

	"atlas/internal/document"
	"atlas/internal/search"
)

// FindCurrent runs the same query against one freshly checked document when an
// indexed result is opened after the file changed on disk.
func FindCurrent(ctx context.Context, input SearchInput, snapshot document.Snapshot) (Hit, bool, error) {
	query, err := parseSearch(input)
	if err != nil {
		return Hit{}, false, err
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return Hit{}, false, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return Hit{}, false, err
	}
	if _, err := db.ExecContext(ctx, schemaV2); err != nil {
		return Hit{}, false, err
	}
	catalogue := store{reader: db, writer: db}
	if err := catalogue.apply(ctx, []change{{path: snapshot.Path, snapshot: &snapshot}}, 1, false); err != nil {
		return Hit{}, false, err
	}
	hits, err := catalogue.search(ctx, query, "", snapshot.Path, 1, 0)
	if err != nil || len(hits) == 0 {
		return Hit{}, false, err
	}
	return hits[0], true, nil
}

func parseSearch(input SearchInput) (search.Query, error) {
	// The key comes from a YAML header of at most 64 KiB, before normalization.
	if !utf8.ValidString(input.ExactTag) || len(input.ExactTag) > 4*64*1024 {
		return search.Query{}, search.ErrQuery
	}
	query, err := search.Parse(input.Raw)
	if err != nil {
		return query, err
	}
	query.ExactTag = input.ExactTag
	if input.NamesOnly && query.Match != "" {
		query.Match = "{title path} : (" + query.Match + ")"
	}
	return query, nil
}

type Hit struct {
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

func restrictions(query search.Query, scope, exactPath string) (string, []any) {
	parts := []string{"f.state='ready'"}
	var args []any
	addPaths := func(paths []string) {
		if len(paths) == 0 {
			return
		}
		var terms []string
		for _, value := range paths {
			terms = append(terms, "(f.norm_path=? OR (f.norm_path>=? AND f.norm_path<?))")
			args = append(args, value, value+"/", value+"0")
		}
		parts = append(parts, "("+strings.Join(terms, " OR ")+")")
	}
	addPaths(query.Paths)
	if scope != "" && scope != "." {
		addPaths([]string{document.Key(scope)})
	}
	if exactPath != "" {
		parts = append(parts, "f.path_key=?")
		args = append(args, fileKey(exactPath))
	}
	if len(query.Tags) != 0 {
		parts = append(parts, "EXISTS(SELECT 1 FROM tags t WHERE t.file_id=f.id AND t.tag_key IN ("+markers(len(query.Tags))+"))")
		for _, tag := range query.Tags {
			args = append(args, tag)
		}
	}
	if query.ExactTag != "" {
		parts = append(parts, "EXISTS(SELECT 1 FROM tags t WHERE t.file_id=f.id AND t.tag_key=?)")
		args = append(args, query.ExactTag)
	}
	if len(query.Statuses) != 0 {
		parts = append(parts, "f.status_key IN ("+markers(len(query.Statuses))+")")
		for _, status := range query.Statuses {
			args = append(args, status)
		}
	}
	if len(query.Types) != 0 {
		list := markers(len(query.Types))
		parts = append(parts, "(f.kind IN ("+list+") OR f.extension IN ("+list+"))")
		for range 2 {
			for _, kind := range query.Types {
				args = append(args, kind)
			}
		}
	}
	return strings.Join(parts, " AND "), args
}

func (s *store) search(ctx context.Context, query search.Query, scope, exactPath string, limit, offset int) ([]Hit, error) {
	where, values := restrictions(query, scope, exactPath)
	var statement string
	var args []any
	if query.Match == "" {
		statement = `
		SELECT f.path,f.title,c.heading,f.revision,f.kind,c.first_line,c.last_line,c.body,1
		FROM files f JOIN chunks c ON c.file_id=f.id AND c.ordinal=0 WHERE ` + where + `
		ORDER BY f.last_opened_ns DESC,f.mtime_ns DESC,f.norm_path,f.path LIMIT ? OFFSET ?`
		args = append(values, limit, offset)
	} else {
		statement = `
		WITH eligible AS MATERIALIZED (
		  SELECT f.id,
		    CASE WHEN f.name_key=? OR f.basename_key=? OR f.norm_path=? OR
		      EXISTS(SELECT 1 FROM aliases a WHERE a.file_id=f.id AND a.alias_key=?)
		    THEN 0 ELSE 1 END AS exact
		  FROM files f WHERE ` + where + `
		),
		fts AS MATERIALIZED (
		  SELECT c.id,c.file_id,c.first_line,e.exact,
		    CASE WHEN ?<>'' AND (instr(lower(c.body),?)>0 OR instr(lower(c.heading),?)>0 OR instr(lower(c.path),?)>0)
		         THEN 0 ELSE 1 END AS identifier,
		    bm25(search_fts,8.0,5.0,3.0,1.0) AS score
		  FROM search_fts JOIN chunks c ON c.id=search_fts.rowid JOIN eligible e ON e.id=c.file_id
		  WHERE search_fts MATCH ?
		),
		candidates AS (
		  SELECT id,file_id,first_line,exact,identifier,score FROM fts
		  UNION ALL
		  SELECT c.id,c.file_id,c.first_line,0,1,0
		  FROM eligible e JOIN chunks c ON c.file_id=e.id AND c.ordinal=0
		  WHERE e.exact=0 AND NOT EXISTS(SELECT 1 FROM fts WHERE fts.file_id=e.id)
		),
		ranked AS (
		  SELECT id,file_id,exact,identifier,score,first_line,
		    ROW_NUMBER() OVER (PARTITION BY file_id ORDER BY exact,identifier,score,first_line,id) AS position,
		    COUNT(*) OVER (PARTITION BY file_id) AS sections
		  FROM candidates
		)
		SELECT f.path,f.title,c.heading,f.revision,f.kind,c.first_line,c.last_line,c.body,r.sections
		FROM ranked r JOIN files f ON f.id=r.file_id JOIN chunks c ON c.id=r.id
		WHERE r.position=1
		ORDER BY r.exact,r.identifier,r.score,f.norm_path,f.path,r.first_line,r.id LIMIT ? OFFSET ?`
		args = []any{query.Name, query.Name, query.Name, query.Name}
		args = append(args, values...)
		args = append(args, query.Identifier, query.Identifier, query.Identifier, query.Identifier, query.Match, limit, offset)
	}
	rows, err := s.reader.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	results := []Hit{}
	for rows.Next() {
		var item Hit
		var body string
		if err := rows.Scan(&item.Path, &item.Title, &item.Heading, &item.Revision, &item.Kind, &item.FirstLine,
			&item.LastLine, &body, &item.TotalMatchingSections); err != nil {
			return nil, sqliteError(err)
		}
		item.Snippet, item.Line, item.Highlights = search.Snippet(body, item.FirstLine, query.Terms)
		results = append(results, item)
	}
	return results, sqliteError(rows.Err())
}
