package assistant

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"atlas/internal/vault"
)

var ErrDraft = errors.New("model response is not a valid draft")

// Draft is the structured result of a task mode. It is immutable once the
// answer finishes; file writes happen only through the confirmed apply call.
type Draft struct {
	Edits    []FileEdit         `json:"edits,omitempty"`
	Findings []Finding          `json:"findings,omitempty"`
	Document *GeneratedDocument `json:"document,omitempty"`
	Diagram  *DiagramCode       `json:"diagram,omitempty"`
	Change   *ChangeDraft       `json:"change,omitempty"`
}

type FileEdit struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Diff     string `json:"diff"`
}

type Finding struct {
	Category  string   `json:"category"`
	Text      string   `json:"text"`
	SourceIDs []string `json:"sourceIds"`
	Confirmed bool     `json:"confirmed"`
}

type GeneratedDocument struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type DiagramCode struct {
	Engine string `json:"engine"`
	Code   string `json:"code"`
}

type ChangeDraft struct {
	Files []DiffFile `json:"files"`
}

type DiffFile struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Diff string `json:"diff"`
}

type editTarget struct {
	sourceID  string
	path      string
	revision  string
	text      string
	selection *Selection
}

func (t editTarget) apply(replacement string) (string, error) {
	if !utf8.ValidString(replacement) || strings.ContainsRune(replacement, '\r') {
		return "", ErrDraft
	}
	after := replacement
	if t.selection != nil {
		start := t.selection.Start
		if start > len(t.text) || start+len(t.selection.Text) > len(t.text) ||
			t.text[start:start+len(t.selection.Text)] != t.selection.Text {
			return "", ErrChanged
		}
		after = t.text[:start] + replacement + t.text[start+len(t.selection.Text):]
	}
	if len(after) > vault.MaxText {
		return "", ErrContext
	}
	return after, nil
}

// parseEditDraft reads the edit protocol: an optional "FILE: S1" marker
// followed by a fenced ```edit block with the replacement text. A single
// target accepts one bare block; several targets require markers.
func parseEditDraft(text string, targets []editTarget) ([]FileEdit, error) {
	if len(targets) == 0 {
		return nil, ErrDraft
	}
	byMarker := make(map[string]editTarget, len(targets))
	for _, target := range targets {
		// Older local commands may still emit paths. Only accept paths
		// belonging to this plan, never use a model-supplied path directly.
		byMarker[strings.ToLower(target.path)] = target
		if target.sourceID != "" {
			byMarker[strings.ToLower(target.sourceID)] = target
			byMarker["["+strings.ToLower(target.sourceID)+"]"] = target
		}
	}
	var edits []FileEdit
	current := ""
	marked := false
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if path, ok := cutPrefixFold(line, "FILE:"); ok {
			current = strings.TrimSpace(path)
			marked = true
			continue
		}
		if !strings.HasPrefix(line, "```edit") {
			continue
		}
		var block []string
		closed := false
		for i++; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "```" {
				closed = true
				break
			}
			block = append(block, lines[i])
		}
		if !closed {
			return nil, ErrDraft
		}
		path := current
		if path == "" {
			if len(targets) != 1 || marked {
				return nil, ErrDraft
			}
			path = targets[0].path
		}
		target, ok := byMarker[strings.ToLower(path)]
		if !ok {
			return nil, ErrDraft
		}
		for _, previous := range edits {
			if strings.EqualFold(previous.Path, target.path) {
				return nil, ErrDraft
			}
		}
		replacement := strings.Join(block, "\n")
		// A whole-document replacement keeps the file's final newline; the
		// closing fence delimiter is not part of the replacement text.
		if target.selection == nil && strings.HasSuffix(target.text, "\n") && !strings.HasSuffix(replacement, "\n") {
			replacement += "\n"
		}
		after, err := target.apply(replacement)
		if err != nil {
			return nil, err
		}
		edits = append(edits, FileEdit{Path: target.path, Revision: target.revision,
			Before: target.text, After: after, Diff: lineDiff(target.path, target.text, after)})
		current = ""
	}
	if len(edits) == 0 {
		return nil, ErrDraft
	}
	return edits, nil
}

func cutPrefixFold(value, prefix string) (string, bool) {
	if len(value) >= len(prefix) && strings.EqualFold(value[:len(prefix)], prefix) {
		return value[len(prefix):], true
	}
	return "", false
}

// lineDiff produces a unified line diff. Common prefix and suffix are trimmed
// first; a large middle is shown as one replacement hunk to keep the cost
// bounded for whole-document rewrites.
func lineDiff(path, before, after string) string {
	if before == after {
		return ""
	}
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	midA, midB := a[prefix:len(a)-suffix], b[prefix:len(b)-suffix]
	var hunks []string
	if len(midA) > 0 || len(midB) > 0 {
		if len(midA)*len(midB) <= 4_000_000 {
			hunks = lcsHunks(midA, midB, prefix)
		} else {
			hunks = []string{replaceHunk(midA, midB, prefix)}
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n", path, path)
	for _, hunk := range hunks {
		out.WriteString(hunk)
	}
	return out.String()
}

func replaceHunk(a, b []string, offset int) string {
	var out strings.Builder
	fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", offset+1, len(a), offset+1, len(b))
	for _, line := range a {
		out.WriteString("-" + line + "\n")
	}
	for _, line := range b {
		out.WriteString("+" + line + "\n")
	}
	return out.String()
}

// lcsHunks walks the LCS table backwards and groups changes into hunks with
// three lines of context, merging neighbours like a unified diff.
func lcsHunks(a, b []string, offset int) []string {
	n, m := len(a), len(b)
	table := make([][]int, n+1)
	for i := range table {
		table[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				table[i][j] = table[i+1][j+1] + 1
			} else {
				table[i][j] = max(table[i+1][j], table[i][j+1])
			}
		}
	}
	type op struct {
		kind byte
		line string
	}
	var ops []op
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, op{' ', a[i]})
			i++
			j++
		case table[i+1][j] >= table[i][j+1]:
			ops = append(ops, op{'-', a[i]})
			i++
		default:
			ops = append(ops, op{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, op{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, op{'+', b[j]})
	}
	const context = 3
	var hunks []string
	for start := 0; start < len(ops); {
		if ops[start].kind == ' ' {
			start++
			continue
		}
		end := start
		for end < len(ops) {
			if ops[end].kind != ' ' {
				end++
				continue
			}
			run := end
			for run < len(ops) && ops[run].kind == ' ' {
				run++
			}
			if run-end > 2*context || run == len(ops) {
				break
			}
			end = run
		}
		from := max(0, start-context)
		to := min(len(ops), end+context)
		oldLine, newLine := offset+1, offset+1
		for k := 0; k < from; k++ {
			if ops[k].kind != '+' {
				oldLine++
			}
			if ops[k].kind != '-' {
				newLine++
			}
		}
		oldCount, newCount := 0, 0
		var body strings.Builder
		for _, item := range ops[from:to] {
			body.WriteByte(item.kind)
			body.WriteString(item.line)
			body.WriteByte('\n')
			if item.kind != '+' {
				oldCount++
			}
			if item.kind != '-' {
				newCount++
			}
		}
		hunks = append(hunks, fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", oldLine, oldCount, newLine, newCount)+body.String())
		start = to
	}
	return hunks
}

// parseFindings reads the review protocol: FINDING blocks with category, text
// and sources keys. A finding is confirmed only when every referenced source
// ID was issued with the plan.
func parseFindings(text string, sources []Source) []Finding {
	known := make(map[string]bool, len(sources))
	for _, source := range sources {
		known[source.ID] = true
	}
	var findings []Finding
	var current *Finding
	flush := func() {
		if current == nil {
			return
		}
		if strings.TrimSpace(current.Text) != "" {
			current.Confirmed = len(current.SourceIDs) > 0
			for _, id := range current.SourceIDs {
				if !known[id] {
					current.Confirmed = false
				}
			}
			findings = append(findings, *current)
		}
		current = nil
	}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.EqualFold(line, "FINDING"):
			flush()
			current = &Finding{}
		case current == nil:
			continue
		default:
			key, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			value = strings.TrimSpace(value)
			switch strings.ToLower(strings.TrimSpace(key)) {
			case "category":
				switch strings.ToLower(value) {
				case "contradiction", "risk", "gap":
					current.Category = strings.ToLower(value)
				}
			case "text":
				current.Text = value
			case "sources":
				for _, id := range strings.Fields(value) {
					id = strings.Trim(id, "[],")
					if id != "" {
						current.SourceIDs = append(current.SourceIDs, id)
					}
				}
			}
		}
	}
	flush()
	return findings
}

// parseDiagram extracts the first fenced block of the requested engine.
func parseDiagram(text, engine string) (*DiagramCode, error) {
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, "```") {
			continue
		}
		language := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(line, "```")))
		if language == "puml" {
			language = "plantuml"
		}
		if language != engine {
			continue
		}
		var body strings.Builder
		for i++; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "```" {
				code := strings.TrimSuffix(body.String(), "\n")
				if strings.TrimSpace(code) == "" {
					return nil, ErrDraft
				}
				return &DiagramCode{Engine: engine, Code: code}, nil
			}
			body.WriteString(lines[i])
			body.WriteByte('\n')
		}
		return nil, ErrDraft
	}
	return nil, ErrDraft
}
