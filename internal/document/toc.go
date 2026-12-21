package document

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	tocStartMarker = "<!-- atlas:toc:start checksum=sha256:"
	tocEndMarker   = "<!-- atlas:toc:end -->"
)

type TOCResult struct {
	State    string `json:"state"` // valid, manual, damaged, missing, no_headings
	Block    string `json:"block,omitempty"`
	Checksum string `json:"checksum,omitempty"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Count    int    `json:"count"`
	Message  string `json:"message,omitempty"`
}

func tocChecksum(inner string) string {
	sum := sha256.Sum256([]byte(inner))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func escapeTOCLabel(label string) string {
	var out strings.Builder
	for _, character := range label {
		switch character {
		case '\\', '[', ']':
			out.WriteByte('\\')
		}
		out.WriteRune(character)
	}
	return out.String()
}

func buildTOC(text string) (inner string, block string, checksum string, count int) {
	snapshot := Parse("note.md", "md", []byte(text))
	if len(snapshot.Headings) == 0 {
		return "", "", "", 0
	}
	minLevel := 6
	for _, heading := range snapshot.Headings {
		if heading.Level < minLevel {
			minLevel = heading.Level
		}
	}
	var out strings.Builder
	for index, heading := range snapshot.Headings {
		if index > 0 {
			out.WriteByte('\n')
		}
		depth := heading.Level - minLevel
		if depth < 0 {
			depth = 0
		}
		if depth > 5 {
			depth = 5
		}
		out.WriteString(strings.Repeat("  ", depth))
		out.WriteString("- [")
		out.WriteString(escapeTOCLabel(heading.Title))
		out.WriteString("](#")
		out.WriteString(Anchor(heading.Title))
		out.WriteByte(')')
	}
	inner = out.String()
	checksum = tocChecksum(inner)
	block = tocStartMarker + strings.TrimPrefix(checksum, "sha256:") + " -->\n" + inner + "\n" + tocEndMarker
	return inner, block, checksum, len(snapshot.Headings)
}

type tocLine struct {
	start, end int
	content    string
}

func tocLines(text string) []tocLine {
	lines := make([]tocLine, 0, 16)
	for start := 0; start <= len(text); {
		end := strings.IndexByte(text[start:], '\n')
		next := len(text) + 1
		if end >= 0 {
			end += start
			next = end + 1
		} else {
			end = len(text)
		}
		content := strings.TrimSuffix(text[start:end], "\r")
		lines = append(lines, tocLine{start: start, end: end, content: content})
		if next > len(text) {
			break
		}
		start = next
	}
	return lines
}

func utf16Length(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func parseTOCStart(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, tocStartMarker) || !strings.HasSuffix(trimmed, " -->") {
		return "", false
	}
	checksum := strings.TrimSuffix(strings.TrimPrefix(trimmed, tocStartMarker), " -->")
	if len(checksum) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(checksum); err != nil {
		return "", false
	}
	return "sha256:" + checksum, true
}

// UpdateTableOfContents inspects an existing generated block and builds the
// replacement from the current text. It never rewrites manual edits or
// damaged bounds on its own.
func UpdateTableOfContents(text string) TOCResult {
	_, block, checksum, count := buildTOC(text)
	lines := tocLines(text)
	starts := []int{}
	ends := []int{}
	stored := ""
	for index, line := range lines {
		trimmed := strings.TrimSpace(line.content)
		if strings.HasPrefix(trimmed, "<!-- atlas:toc:start") {
			starts = append(starts, index)
			if value, ok := parseTOCStart(trimmed); ok && stored == "" {
				stored = value
			}
		} else if trimmed == tocEndMarker {
			ends = append(ends, index)
		}
	}
	if len(starts) == 0 && len(ends) == 0 {
		if count == 0 {
			return TOCResult{State: "no_headings", Message: "В заметке нет заголовков для оглавления."}
		}
		return TOCResult{State: "missing", Block: block, Checksum: checksum, Count: count}
	}
	if len(starts) != 1 || len(ends) != 1 || ends[0] <= starts[0] || stored == "" {
		return TOCResult{State: "damaged", Message: "Границы блока оглавления нарушены. Текст не изменён."}
	}
	startLine := lines[starts[0]]
	endLine := lines[ends[0]]
	innerStart := startLine.end
	if innerStart < len(text) && text[innerStart] == '\r' {
		innerStart++
	}
	if innerStart < len(text) && text[innerStart] == '\n' {
		innerStart++
	}
	innerEnd := endLine.start
	if innerEnd < innerStart {
		return TOCResult{State: "damaged", Message: "Границы блока оглавления нарушены. Текст не изменён."}
	}
	existing := text[innerStart:innerEnd]
	existing = strings.TrimSuffix(existing, "\n")
	existing = strings.TrimSuffix(existing, "\r")
	if count == 0 {
		return TOCResult{State: "no_headings", Message: "В заметке нет заголовков для оглавления."}
	}
	state := "valid"
	message := ""
	if tocChecksum(existing) != stored {
		state = "manual"
		message = "Содержимое оглавления изменено вручную. Подтвердите замену после просмотра различий."
	}
	start := startLine.start
	end := endLine.end
	if end > len(text) || start < 0 || !utf8.ValidString(text[start:end]) {
		return TOCResult{State: "damaged", Message: "Границы блока оглавления нарушены. Текст не изменён."}
	}
	return TOCResult{
		State: state, Block: block, Checksum: checksum,
		Start: utf16Length(text[:start]), End: utf16Length(text[:end]),
		Count: count, Message: message,
	}
}
