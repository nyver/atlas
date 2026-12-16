package search

import (
	"strings"
	"unicode"
	"unicode/utf16"
)

type Highlight struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

func Snippet(body string, firstLine int, terms []string) (string, int, []Highlight) {
	raw := []rune(body)
	folded := []rune(strings.ToLower(body))
	at, length := firstMatch(folded, terms)
	line := max(1, firstLine)
	for _, r := range raw[:at] {
		if r == '\n' {
			line++
		}
	}
	start := max(0, at-72)
	end := min(len(raw), start+238)
	if len(raw) == 0 {
		return "", line, []Highlight{}
	}
	excerpt := string(raw[start:end])
	offset := 0
	if start != 0 {
		excerpt = "…" + excerpt
		offset++
	}
	if end < len(raw) {
		excerpt += "…"
	}
	ranges := []Highlight{}
	if length != 0 && at < end {
		begin := offset + len(utf16.Encode(raw[start:at]))
		finish := begin + len(utf16.Encode(raw[at:min(at+length, end)]))
		ranges = append(ranges, Highlight{Start: begin, End: finish})
	}
	return excerpt, line, ranges
}

func firstMatch(source []rune, terms []string) (int, int) {
	folded := string(source)
	start, length := len(source), 0
	choose := func(values []string) {
		for _, raw := range values {
			value := strings.ToLower(strings.TrimSpace(raw))
			if value == "" {
				continue
			}
			if at := strings.Index(folded, value); at >= 0 {
				position, count := len([]rune(folded[:at])), len([]rune(value))
				if position < start || (position == start && count > length) {
					start, length = position, count
				}
			}
		}
	}
	choose(terms)
	if length == 0 {
		for _, term := range terms {
			choose(strings.FieldsFunc(term, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }))
		}
	}
	if length == 0 {
		return 0, 0
	}
	return start, length
}
