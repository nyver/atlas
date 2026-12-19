package index

import (
	"context"
	"regexp/syntax"
	"strings"
	"unicode"

	"atlas/internal/document"
	"atlas/internal/vault"
)

func (s *Service) BrokenLinks(ctx context.Context) ([]vault.BrokenLink, error) {
	return readIndex(s, func(store *store, _ uint64, _ bool) ([]vault.BrokenLink, error) {
		return store.brokenLinks(ctx)
	})
}

func (s *Service) FilesWithTag(ctx context.Context, tag string) ([]vault.TaggedFile, error) {
	key := strings.TrimPrefix(document.Key(tag), "#")
	return readIndex(s, func(store *store, _ uint64, _ bool) ([]vault.TaggedFile, error) {
		return store.filesWithTag(ctx, key)
	})
}

func (s *Service) AnchorLinks(ctx context.Context, relative string) ([]vault.AnchorLink, error) {
	return readIndex(s, func(store *store, _ uint64, _ bool) ([]vault.AnchorLink, error) {
		return store.anchorLinks(ctx, relative)
	})
}

// TextCandidates selects files that may contain a match of pattern. When the
// expression has mandatory literal terms FTS5 narrows the candidates; patterns
// without literals (or with branches that can match without one) use a full
// cancellable walk over Markdown files.
func (s *Service) TextCandidates(ctx context.Context, pattern string) ([]string, error) {
	terms, ok := regexpCandidateTerms(pattern)
	if !ok {
		return s.walkMarkdownCandidates(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.dbMu.RLock()
	if s.active != nil && !s.active.corrupt.Load() {
		items, err := s.active.ftsCandidates(ctx, terms)
		s.dbMu.RUnlock()
		return items, s.active.checked(err)
	}
	s.dbMu.RUnlock()
	return s.walkMarkdownCandidates(ctx)
}

func (s *Service) walkMarkdownCandidates(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dirs := []string{"."}
	paths := []string{}
	for len(dirs) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		relative := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		var entries []vault.IndexEntry
		err := s.source.Enumerate(ctx, relative, func(string) {}, func(entry vault.IndexEntry) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			entries = append(entries, entry)
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if relative == "." {
				return nil, err
			}
			continue
		}
		for _, entry := range entries {
			if entry.Directory {
				if entry.Err == nil {
					dirs = append(dirs, entry.Path)
				}
				continue
			}
			if entry.Err == nil && document.Kind(entry.Path) == "md" {
				paths = append(paths, entry.Path)
			}
		}
	}
	return paths, nil
}

func (s *store) ftsCandidates(ctx context.Context, terms []string) ([]string, error) {
	if len(terms) == 0 {
		return []string{}, nil
	}
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		quoted = append(quoted, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT DISTINCT f.path FROM search_fts
		JOIN chunks c ON c.id=search_fts.rowid
		JOIN files f ON f.id=c.file_id
		WHERE f.kind='md' AND f.state='ready' AND search_fts MATCH ?
		ORDER BY f.path`, strings.Join(quoted, " OR "))
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	paths := []string{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, sqliteError(rows.Err())
}

// regexpCandidateTerms returns mandatory FTS terms extracted from an RE2
// expression. The boolean is false when some match path can avoid every
// literal term, in which case a full walk is required.
func regexpCandidateTerms(pattern string) ([]string, bool) {
	expression, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, false
	}
	if !everyPathHasLiteral(expression) {
		return nil, false
	}
	seen := map[string]struct{}{}
	var terms []string
	var walk func(*syntax.Regexp)
	walk = func(node *syntax.Regexp) {
		if node.Op == syntax.OpLiteral {
			for _, token := range literalTokens(string(node.Rune)) {
				if _, ok := seen[token]; ok {
					continue
				}
				seen[token] = struct{}{}
				terms = append(terms, token)
			}
		}
		for _, child := range node.Sub {
			walk(child)
		}
	}
	walk(expression)
	if len(terms) == 0 {
		return nil, false
	}
	return terms, true
}

func everyPathHasLiteral(node *syntax.Regexp) bool {
	switch node.Op {
	case syntax.OpLiteral:
		return true
	case syntax.OpCapture, syntax.OpPlus:
		return len(node.Sub) == 1 && everyPathHasLiteral(node.Sub[0])
	case syntax.OpConcat:
		for _, child := range node.Sub {
			if everyPathHasLiteral(child) {
				return true
			}
		}
		return false
	case syntax.OpAlternate:
		if len(node.Sub) == 0 {
			return false
		}
		for _, child := range node.Sub {
			if !everyPathHasLiteral(child) {
				return false
			}
		}
		return true
	case syntax.OpRepeat:
		return node.Min > 0 && len(node.Sub) == 1 && everyPathHasLiteral(node.Sub[0])
	default:
		return false
	}
}

func literalTokens(literal string) []string {
	var tokens []string
	var current []rune
	flush := func() {
		if len(current) >= 2 {
			tokens = append(tokens, string(current))
		}
		current = current[:0]
	}
	for _, letter := range literal {
		if unicode.IsLetter(letter) || unicode.IsNumber(letter) || letter == '_' {
			current = append(current, letter)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}
