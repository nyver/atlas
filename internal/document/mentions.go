package document

import (
	"strings"
	"unicode"

	"github.com/yuin/goldmark/ast"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type positionedRune struct {
	r     rune
	line  int
	plain int
}

type normalizedRune struct {
	r         rune
	line      int
	plainFrom int
	plainTo   int
}

// TextBlock is a visible prose block with source line coordinates. Inline
// formatting is flattened, while code, raw HTML, link destinations/labels and
// embeddings are excluded from the visible text.
type TextBlock struct {
	plain []positionedRune
	norm  []normalizedRune
}

func (b TextBlock) Text() string {
	var out strings.Builder
	for _, item := range b.plain {
		out.WriteRune(item.r)
	}
	return out.String()
}

func (b TextBlock) Line() int {
	if len(b.plain) == 0 {
		return 0
	}
	return b.plain[0].line
}

type MentionOccurrence struct {
	Line    int
	Snippet string
}

type blockBuilder struct {
	body  []byte
	lines []int
	first int
	list  []positionedRune
}

func (b *blockBuilder) appendText(value string, start int) {
	offset := start
	for _, r := range value {
		if r == '\r' {
			continue
		}
		line := b.first + lineFor(b.lines, offset)
		b.list = append(b.list, positionedRune{r: r, line: line, plain: len(b.list)})
		offset += len(string(r))
	}
}

func (b *blockBuilder) skipInline() bool { return false }

func (b *blockBuilder) collect(node ast.Node) {
	switch n := node.(type) {
	case *ast.Text:
		value := string(n.Segment.Value(b.body))
		b.appendText(value, n.Segment.Start)
		if n.SoftLineBreak() || n.HardLineBreak() {
			line := b.first + lineFor(b.lines, n.Segment.Stop)
			b.list = append(b.list, positionedRune{r: ' ', line: line, plain: len(b.list)})
		}
	case *ast.CodeSpan, *ast.RawHTML, *ast.AutoLink, *ast.Link, *ast.Image, *wikiNode, *ast.HTMLBlock:
		return
	case *ast.String:
		b.appendText(string(n.Value), 0)
	default:
		if node.Type() == ast.TypeBlock {
			return
		}
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			b.collect(child)
		}
	}
}

func extractBlocks(root ast.Node, body []byte, lines []int, first int) []TextBlock {
	var out []TextBlock
	var visit func(ast.Node)
	visit = func(node ast.Node) {
		switch node.(type) {
		case *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock, *ast.ThematicBreak:
			return
		}
		if node.Type() == ast.TypeBlock && node != root {
			builder := &blockBuilder{body: body, lines: lines, first: first}
			for child := node.FirstChild(); child != nil; child = child.NextSibling() {
				if child.Type() == ast.TypeBlock {
					continue
				}
				builder.collect(child)
			}
			if len(builder.list) > 0 {
				block := TextBlock{plain: builder.list}
				block.norm = normalizeBlock(builder.list)
				if len(block.norm) > 0 {
					out = append(out, block)
				}
			}
		}
		for child := node.FirstChild(); child != nil; child = child.NextSibling() {
			if child.Type() == ast.TypeBlock {
				visit(child)
			}
		}
	}
	visit(root)
	return out
}

func normalizeBlock(input []positionedRune) []normalizedRune {
	out := make([]normalizedRune, 0, len(input))
	pendingSpace := false
	for i := 0; i < len(input); {
		if unicode.IsSpace(input[i].r) {
			startPlain := input[i].plain
			line := input[i].line
			j := i + 1
			for j < len(input) && unicode.IsSpace(input[j].r) {
				j++
			}
			if !pendingSpace {
				out = append(out, normalizedRune{r: ' ', line: line, plainFrom: startPlain, plainTo: input[j-1].plain})
				pendingSpace = true
			}
			i = j
			continue
		}
		cluster := []rune{input[i].r}
		startPlain := input[i].plain
		line := input[i].line
		endPlain := input[i].plain
		j := i + 1
		for j < len(input) && unicode.Is(unicode.Mn, input[j].r) {
			cluster = append(cluster, input[j].r)
			endPlain = input[j].plain
			j++
		}
		normalized := cases.Fold().String(norm.NFC.String(string(cluster)))
		for _, r := range normalized {
			out = append(out, normalizedRune{r: r, line: line, plainFrom: startPlain, plainTo: endPlain})
		}
		pendingSpace = false
		i = j
	}
	return out
}

func normalizeMentionTitle(title string) []rune {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return nil
	}
	var out strings.Builder
	pendingSpace := false
	for _, r := range norm.NFC.String(trimmed) {
		if unicode.IsSpace(r) {
			if !pendingSpace {
				out.WriteByte(' ')
				pendingSpace = true
			}
			continue
		}
		pendingSpace = false
		out.WriteString(cases.Fold().String(string(r)))
	}
	return []rune(strings.TrimSpace(out.String()))
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

// FindMentions returns visible occurrences of the complete title in prose
// blocks. Matching ignores case and Unicode normalization and requires word
// boundaries made of letters or numbers.
func (s Snapshot) FindMentions(title string) []MentionOccurrence {
	target := normalizeMentionTitle(title)
	if len(target) == 0 {
		return []MentionOccurrence{}
	}
	result := []MentionOccurrence{}
	for _, block := range s.Blocks {
		runes := block.norm
		for i := 0; i+len(target) <= len(runes); i++ {
			matched := true
			for j := range target {
				if runes[i+j].r != target[j] {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
			if i > 0 && isWordRune(runes[i-1].r) && isWordRune(runes[i].r) {
				continue
			}
			last := i + len(target) - 1
			if last+1 < len(runes) && isWordRune(runes[last+1].r) && isWordRune(runes[last].r) {
				continue
			}
			from := runes[i].plainFrom
			to := runes[last].plainTo
			result = append(result, MentionOccurrence{
				Line: runes[i].line, Snippet: blockSnippet(block.plain, from, to),
			})
			i = last
		}
	}
	return result
}

func blockSnippet(plain []positionedRune, from, to int) string {
	if len(plain) == 0 || from < 0 {
		return ""
	}
	if to >= len(plain) {
		to = len(plain) - 1
	}
	start := max(0, from-60)
	end := min(len(plain), to+61)
	var out strings.Builder
	if start > 0 {
		out.WriteString("…")
	}
	space := false
	for _, item := range plain[start:end] {
		r := item.r
		if unicode.IsSpace(r) {
			if out.Len() == 0 || space {
				continue
			}
			r, space = ' ', true
		} else {
			space = false
		}
		out.WriteRune(r)
	}
	if end < len(plain) {
		out.WriteString("…")
	}
	return strings.TrimSpace(out.String())
}
