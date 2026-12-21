package document

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type MarkdownFinding struct {
	Rule     string `json:"rule"`
	Message  string `json:"message"`
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity string `json:"severity"`
}

type TextEdit struct {
	Start   int    `json:"start"`
	End     int    `json:"end"`
	NewText string `json:"newText"`
}

type MarkdownFormatView struct {
	Text    string     `json:"text"`
	Changed bool       `json:"changed"`
	Edits   []TextEdit `json:"edits"`
	Summary string     `json:"summary,omitempty"`
}

type MarkdownCheck struct {
	Findings []MarkdownFinding `json:"findings"`
}

func utf16Offset(text string, byteOffset int) int {
	if byteOffset <= 0 {
		return 0
	}
	if byteOffset > len(text) {
		byteOffset = len(text)
	}
	return len(utf16.Encode([]rune(text[:byteOffset])))
}

func splitMarkdownLines(text string) []string {
	return strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
}

type lineKind int

const (
	linePlain lineKind = iota
	lineStructural
	lineProtected
	lineBlank
)

func frontMatterEnd(lines []string) int {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return -1
	}
	for index := 1; index < len(lines); index++ {
		if strings.TrimSpace(lines[index]) == "---" {
			return index
		}
	}
	return len(lines) - 1
}

func markdownLineKinds(lines []string) []lineKind {
	kinds := make([]lineKind, len(lines))
	propertiesEnd := frontMatterEnd(lines)
	fence := ""
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if index <= propertiesEnd {
			if trimmed == "" {
				kinds[index] = lineBlank
			} else {
				kinds[index] = lineProtected
			}
			continue
		}
		if fence != "" {
			kinds[index] = lineProtected
			if strings.HasPrefix(strings.TrimSpace(strings.TrimLeft(line, " \t")), fence) &&
				strings.TrimSpace(strings.TrimLeft(line, " \t")) == fence {
				fence = ""
			}
			continue
		}
		leading := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		content := line[len(leading):]
		if strings.HasPrefix(content, "```") || strings.HasPrefix(content, "~~~") {
			marker := content[:3]
			fence = marker
			kinds[index] = lineProtected
			continue
		}
		switch {
		case trimmed == "":
			kinds[index] = lineBlank
		case strings.HasPrefix(content, "|"), strings.HasPrefix(content, ">"),
			strings.HasPrefix(content, "- "), strings.HasPrefix(content, "* "), strings.HasPrefix(content, "+ "),
			strings.HasPrefix(content, "<!--"), strings.HasPrefix(content, "[^"),
			strings.HasPrefix(content, "    "), strings.HasPrefix(line, "\t"):
			kinds[index] = lineProtected
		case isOrderedMarker(content):
			kinds[index] = lineProtected
		case strings.HasPrefix(leading, "    ") || strings.HasPrefix(line, "\t"):
			kinds[index] = lineProtected
		default:
			kinds[index] = linePlain
		}
	}
	return kinds
}

func isOrderedMarker(content string) bool {
	index := 0
	for index < len(content) && content[index] >= '0' && content[index] <= '9' {
		index++
	}
	if index == 0 || index+1 >= len(content) {
		return false
	}
	return (content[index] == '.' || content[index] == ')') && content[index+1] == ' '
}

func hasHardBreak(line string) bool {
	return strings.HasSuffix(line, "  ") || strings.HasSuffix(line, "\\")
}

func LintMarkdown(text string) MarkdownCheck {
	lines := splitMarkdownLines(text)
	kinds := markdownLineKinds(lines)
	propertiesEnd := frontMatterEnd(lines)
	findings := make([]MarkdownFinding, 0)
	previousLevel := 0
	for index, line := range lines {
		if index <= propertiesEnd || kinds[index] == lineProtected {
			continue
		}
		trimmed := strings.TrimLeft(line, " \t")
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		level := 0
		for level < len(trimmed) && trimmed[level] == '#' {
			level++
		}
		if level == 0 || level > 6 || level >= len(trimmed) || trimmed[level] != ' ' {
			continue
		}
		if previousLevel > 0 && level > previousLevel+1 {
			findings = append(findings, MarkdownFinding{
				Rule: "heading-level",
				Message: "Уровень заголовка пропущен: после H" + itoaInt(previousLevel) +
					" идёт H" + itoaInt(level) + ". Выберите уровень заголовка вручную.",
				Line: index + 1, Column: 1, Severity: "warning",
			})
		}
		previousLevel = level
	}
	for index := 0; index < len(lines); {
		if kinds[index] != lineBlank {
			index++
			continue
		}
		start := index
		for index < len(lines) && kinds[index] == lineBlank {
			index++
		}
		run := index - start
		if run < 2 || start == 0 || index >= len(lines) {
			continue
		}
		before, after := start-1, index
		if kinds[before] != linePlain && kinds[before] != lineStructural {
			continue
		}
		if kinds[after] != linePlain && kinds[after] != lineStructural {
			continue
		}
		if hasHardBreak(lines[before]) || hasHardBreak(lines[after]) {
			continue
		}
		findings = append(findings, MarkdownFinding{
			Rule: "blank-lines", Message: "Лишние пустые строки между абзацами.",
			Line: start + 1, Column: 1, Severity: "warning",
		})
	}
	return MarkdownCheck{Findings: findings}
}

func itoaInt(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func FormatMarkdown(text string) MarkdownFormatView {
	lines := splitMarkdownLines(text)
	kinds := markdownLineKinds(lines)
	edits := make([]TextEdit, 0)
	var out strings.Builder
	changed := false
	// Reconstruct with exact original newlines by tracking byte offsets.
	offset := 0
	lineStarts := make([]int, len(lines))
	for index, line := range lines {
		lineStarts[index] = offset
		offset += len(line)
		if index < len(lines)-1 {
			if offset < len(text) && text[offset] == '\r' {
				offset++
			}
			if offset < len(text) && text[offset] == '\n' {
				offset++
			}
		}
	}
	for index := 0; index < len(lines); {
		if kinds[index] != lineBlank {
			out.WriteString(lines[index])
			if index < len(lines)-1 {
				out.WriteString("\n")
			}
			index++
			continue
		}
		start := index
		for index < len(lines) && kinds[index] == lineBlank {
			index++
		}
		run := index - start
		if run >= 2 && start > 0 && index < len(lines) &&
			(kinds[start-1] == linePlain || kinds[start-1] == lineStructural) &&
			(kinds[index] == linePlain || kinds[index] == lineStructural) &&
			!hasHardBreak(lines[start-1]) && !hasHardBreak(lines[index]) {
			removeStart := start + 1
			// Keep one blank line, remove the remaining blank lines between it and the next line.
			byteStart := lineStarts[removeStart]
			byteEnd := lineStarts[index]
			edits = append(edits, TextEdit{
				Start: utf16Offset(text, byteStart), End: utf16Offset(text, byteEnd), NewText: "",
			})
			out.WriteString(lines[start])
			out.WriteString("\n")
			changed = true
			continue
		}
		for current := start; current < index; current++ {
			out.WriteString(lines[current])
			if current < len(lines)-1 {
				out.WriteString("\n")
			}
		}
	}
	formatted := out.String()
	if !utf8.ValidString(formatted) || richEqual(text, formatted) {
		return MarkdownFormatView{Text: text, Changed: false, Edits: []TextEdit{}}
	}
	// Verify that formatting only changed whitespace between blocks.
	if !sameStructure(text, formatted) {
		return MarkdownFormatView{Text: text, Changed: false, Edits: []TextEdit{}, Summary: "Форматирование отменено: структура документа изменилась."}
	}
	if !changed {
		return MarkdownFormatView{Text: text, Changed: false, Edits: []TextEdit{}}
	}
	return MarkdownFormatView{Text: formatted, Changed: true, Edits: edits,
		Summary: "Удалены лишние пустые строки между абзацами."}
}

func richEqual(left, right string) bool {
	return strings.ReplaceAll(left, "\r\n", "\n") == strings.ReplaceAll(right, "\r\n", "\n")
}

func sameStructure(before, after string) bool {
	first := Parse("note.md", "md", []byte(before))
	second := Parse("note.md", "md", []byte(after))
	if len(first.Headings) != len(second.Headings) || len(first.Links) != len(second.Links) {
		return false
	}
	for index := range first.Headings {
		if first.Headings[index].Title != second.Headings[index].Title ||
			first.Headings[index].Level != second.Headings[index].Level {
			return false
		}
	}
	strip := func(value string) string {
		fields := strings.Fields(strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n"))
		return strings.Join(fields, " ")
	}
	return strip(before) == strip(after)
}
