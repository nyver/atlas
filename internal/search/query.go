package search

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"atlas/internal/document"
)

var ErrQuery = errors.New("invalid search query")

type SyntaxError struct {
	Position int
}

func (e SyntaxError) Error() string { return fmt.Sprintf("unclosed quote at %d", e.Position) }
func (e SyntaxError) Unwrap() error { return ErrQuery }

type Query struct {
	Match, Name, Identifier      string
	ExactTag                     string
	Terms                        []string
	Paths, Tags, Statuses, Types []string
}

type token struct {
	text   string
	quoted bool
}

func Parse(raw string) (Query, error) {
	var out Query
	if !utf8.ValidString(raw) || utf8.RuneCountInString(raw) > 512 {
		return out, ErrQuery
	}
	tokens, err := tokenize(raw)
	if err != nil {
		return out, err
	}
	if len(tokens) > 24 {
		return out, ErrQuery
	}
	var match []string
	last, _ := utf8.DecodeLastRuneInString(raw)
	for i, item := range tokens {
		name, value, filter := strings.Cut(item.text, ":")
		if filter && out.filter(strings.ToLower(name), value) {
			continue
		}
		if !strings.ContainsFunc(item.text, searchable) {
			continue
		}
		out.Terms = append(out.Terms, item.text)
		part := QuoteFTS(item.text)
		if !item.quoted && i == len(tokens)-1 && !unicode.IsSpace(last) &&
			utf8.RuneCountInString(item.text) >= 3 && !strings.ContainsFunc(item.text, func(r rune) bool { return !searchable(r) }) {
			part += "*"
		}
		match = append(match, part)
		if out.Identifier == "" && strings.ContainsAny(item.text, "._-") && !item.quoted {
			out.Identifier = document.Key(item.text)
		}
	}
	out.Match = strings.Join(match, " AND ")
	out.Name = document.Key(strings.Join(out.Terms, " "))
	if len(match) == 0 && !out.HasFilters() && strings.TrimSpace(raw) != "" {
		return out, ErrQuery
	}
	return out, nil
}

func QuoteFTS(value string) string {
	return "\"" + strings.ReplaceAll(value, "\"", "\"\"") + "\""
}

func (q Query) HasFilters() bool {
	return len(q.Paths)+len(q.Tags)+len(q.Statuses)+len(q.Types) > 0
}

func (q *Query) filter(name, value string) bool {
	key := document.Key(value)
	switch name {
	case "path":
		q.Paths = append(q.Paths, strings.TrimSuffix(strings.ReplaceAll(key, "\\", "/"), "/"))
	case "tag":
		q.Tags = append(q.Tags, strings.TrimPrefix(key, "#"))
	case "status":
		q.Statuses = append(q.Statuses, key)
	case "type":
		q.Types = append(q.Types, strings.TrimPrefix(key, "."))
	default:
		return false
	}
	return true
}

func searchable(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) }

func tokenize(raw string) ([]token, error) {
	var terms []token
	var current strings.Builder
	var quote, hadQuote bool
	var position, quoteAt int
	flush := func() {
		if current.Len() != 0 || hadQuote {
			terms = append(terms, token{current.String(), hadQuote})
		}
		current.Reset()
		hadQuote = false
	}
	for len(raw) != 0 {
		r, n := utf8.DecodeRuneInString(raw)
		raw = raw[n:]
		if r == '"' {
			if quote && strings.HasPrefix(raw, "\"") {
				current.WriteByte('"')
				raw = raw[1:]
				position++
			} else {
				quote = !quote
				hadQuote = true
				if quote {
					quoteAt = position
				}
			}
		} else if !quote && unicode.IsSpace(r) {
			flush()
		} else {
			current.WriteRune(r)
		}
		position++
	}
	if quote {
		return nil, SyntaxError{Position: quoteAt + 1}
	}
	flush()
	return terms, nil
}
