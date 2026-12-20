package vault

import (
	"bytes"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	documents "atlas/internal/document"
	"go.yaml.in/yaml/v3"
)

type lineSpan struct {
	start int
	end   int
	text  string
}

func textLineSpans(text string) []lineSpan {
	spans := []lineSpan{}
	start := 0
	for index := 0; index < len(text); index++ {
		if text[index] == '\n' {
			spans = append(spans, lineSpan{start, index, text[start:index]})
			start = index + 1
		}
	}
	spans = append(spans, lineSpan{start, len(text), text[start:]})
	return spans
}

type frontMatter struct {
	present     bool
	valid       bool
	firstYAML   int // line index of first YAML line
	closingLine int // line index of closing ---
	yamlLines   []lineSpan
	bodyFirst   int
}

func splitFrontMatter(text string) frontMatter {
	lines := textLineSpans(text)
	if len(lines) == 0 || strings.TrimRight(lines[0].text, " \t") != "---" {
		return frontMatter{bodyFirst: 0}
	}
	firstStart := lines[1].start
	for index := 1; index < len(lines); index++ {
		line := lines[index]
		if line.start-firstStart > 64*1024 {
			return frontMatter{present: true, valid: false, firstYAML: 1, closingLine: len(lines), bodyFirst: 1}
		}
		if strings.TrimRight(line.text, " \t") == "---" {
			if line.start-firstStart > 64*1024 {
				return frontMatter{present: true, valid: false, firstYAML: 1, closingLine: len(lines), bodyFirst: 1}
			}
			return frontMatter{present: true, valid: true, firstYAML: 1, closingLine: index,
				yamlLines: lines[1:index], bodyFirst: index + 1}
		}
	}
	return frontMatter{present: true, valid: false, firstYAML: 1, closingLine: len(lines), bodyFirst: 1}
}

func (fm frontMatter) yamlText(text string) string {
	if !fm.valid || fm.firstYAML >= fm.closingLine {
		return ""
	}
	lines := textLineSpans(text)
	start := lines[fm.firstYAML].start
	end := lines[fm.closingLine].start
	return text[start:end]
}

func propertyKeyLine(text string, key string) (int, int, int, bool) {
	fm := splitFrontMatter(text)
	if !fm.valid {
		return 0, 0, 0, false
	}
	lines := textLineSpans(text)
	for index := fm.firstYAML; index < fm.closingLine; index++ {
		line := lines[index]
		raw := line.text
		if raw == "" || raw[0] == ' ' || raw[0] == '\t' || strings.HasPrefix(raw, "#") {
			continue
		}
		colon := strings.IndexByte(raw, ':')
		if colon <= 0 {
			continue
		}
		name := strings.TrimSpace(raw[:colon])
		if len(name) >= 2 && ((name[0] == '"' && name[len(name)-1] == '"') || (name[0] == '\'' && name[len(name)-1] == '\'')) {
			name = name[1 : len(name)-1]
		}
		if name != key {
			continue
		}
		value := strings.TrimSpace(raw[colon+1:])
		last := index
		if value == "" || strings.HasPrefix(value, "#") {
			// Block value: indented lines or sequence items, including blank lines.
			for next := index + 1; next < fm.closingLine; next++ {
				nextText := lines[next].text
				trimmed := strings.TrimSpace(nextText)
				if trimmed == "" {
					continue
				}
				if nextText[0] == ' ' || nextText[0] == '\t' || strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
					last = next
					continue
				}
				break
			}
		} else if value[0] == '[' || value[0] == '{' {
			depth := bracketDepth(value)
			for next := index + 1; next < fm.closingLine && depth > 0; next++ {
				depth += bracketDepth(lines[next].text)
				last = next
			}
		}
		return index, index, last, true
	}
	return 0, 0, 0, false
}

func bracketDepth(value string) int {
	depth := 0
	quote := byte(0)
	for index := 0; index < len(value); index++ {
		character := value[index]
		if quote != 0 {
			if character == '\\' && quote == '"' {
				index++
			} else if character == quote {
				quote = 0
			}
			continue
		}
		switch character {
		case '"', '\'':
			quote = character
		case '[':
			depth++
		case ']':
			depth--
		case '{':
			depth++
		case '}':
			depth--
		}
	}
	return depth
}

func yamlMapping(text string) (*yaml.Node, bool) {
	fm := splitFrontMatter(text)
	if !fm.present {
		return nil, true
	}
	if !fm.valid {
		return nil, false
	}
	source := fm.yamlText(text)
	if strings.TrimSpace(source) == "" {
		return nil, true
	}
	var root, trailing yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader([]byte(source)))
	if err := decoder.Decode(&root); err != nil {
		return nil, false
	}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, false
	}
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		return nil, false
	}
	if !validSafeYAML(&root, 0) {
		return nil, false
	}
	return root.Content[0], true
}

func validSafeYAML(node *yaml.Node, depth int) bool {
	if depth > 16 || node.Kind == yaml.AliasNode || node.Tag == "!!merge" ||
		(node.Tag != "" && !strings.HasPrefix(node.Tag, "!!")) {
		return false
	}
	for _, child := range node.Content {
		if !validSafeYAML(child, depth+1) {
			return false
		}
	}
	return true
}

func yamlScalarValue(node *yaml.Node) string {
	if node.Kind != yaml.ScalarNode || node.Tag == "!!null" {
		return ""
	}
	return strings.TrimSpace(node.Value)
}

func mappingValue(mapping *yaml.Node, key string) (*yaml.Node, bool) {
	if mapping == nil {
		return nil, false
	}
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			return mapping.Content[index+1], true
		}
	}
	return nil, false
}

func propertyScalars(text, key string) ([]string, bool, bool) {
	mapping, ok := yamlMapping(text)
	if !ok {
		return nil, false, false
	}
	value, present := mappingValue(mapping, key)
	if !present {
		return nil, false, true
	}
	values := []string{}
	nodes := []*yaml.Node{value}
	if value.Kind == yaml.SequenceNode {
		nodes = value.Content
	}
	for _, node := range nodes {
		if scalar := yamlScalarValue(node); scalar != "" {
			values = append(values, scalar)
		}
	}
	return values, true, true
}

var propertyNamePattern = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_-]*$`)

func validPropertyName(name string) bool {
	return propertyNamePattern.MatchString(name)
}

func validateYAMLValue(value string) error {
	if !utf8.ValidString(value) || strings.ContainsAny(value, "\r\n\x00") {
		return ErrProperty
	}
	for _, character := range value {
		if character < 32 && character != '\t' {
			return ErrProperty
		}
	}
	var node yaml.Node
	decoder := yaml.NewDecoder(strings.NewReader(value))
	if err := decoder.Decode(&node); err != nil {
		return ErrProperty
	}
	var trailing yaml.Node
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrProperty
	}
	if len(node.Content) != 1 || node.Content[0].Kind != yaml.ScalarNode || !validSafeYAML(&node, 0) {
		return ErrProperty
	}
	return nil
}

func encodeYAMLValue(value string) (string, error) {
	if err := validateYAMLValue(value); err != nil {
		return "", err
	}
	if value == "" {
		return `""`, nil
	}
	lower := strings.ToLower(value)
	reserved := map[string]bool{"true": true, "false": true, "null": true, "~": true, "yes": true, "no": true,
		"on": true, "off": true, ".nan": true, ".inf": true, "-.inf": true}
	plain := !reserved[lower] && !strings.ContainsAny(value, ":#{}[],&*!|>'\"%@`?\\") &&
		!strings.HasPrefix(value, "- ") && !strings.HasPrefix(value, " ") && !strings.HasSuffix(value, " ")
	if plain {
		for _, character := range value {
			if !(character == ' ' || character == '_' || character == '-' || character == '.' || character == '/' ||
				(character >= '0' && character <= '9') || (character >= 'A' && character <= 'Z') ||
				(character >= 'a' && character <= 'z') || character > 127) {
				plain = false
				break
			}
		}
	}
	if plain {
		return value, nil
	}
	return strconv.Quote(value), nil
}

func removePropertyEdit(text, key, name string) ([]RefactorEdit, error) {
	startLine, _, lastLine, ok := propertyKeyLine(text, key)
	if !ok {
		return nil, nil
	}
	lines := textLineSpans(text)
	start := lines[startLine].start
	end := lines[lastLine].end
	if lastLine+1 < len(lines) && lines[lastLine+1].start == lines[lastLine].end+1 {
		end = lines[lastLine+1].start
	} else if lastLine+1 < len(lines) {
		end = lines[lastLine].end
	}
	// Remove the trailing newline after the property line when present.
	if lastLine < len(lines)-1 {
		end = lines[lastLine].end + 1
	}
	return []RefactorEdit{{Start: start, End: end, Old: text[start:end], New: ""}}, nil
}

func setPropertyEdit(text, key, encoded string) ([]RefactorEdit, error) {
	fm := splitFrontMatter(text)
	lines := textLineSpans(text)
	line := key + ": " + encoded
	if !fm.present {
		insert := "---\n" + line + "\n---\n"
		return []RefactorEdit{{Start: 0, End: 0, Old: "", New: insert}}, nil
	}
	if !fm.valid {
		return nil, ErrConflict
	}
	startLine, _, lastLine, ok := propertyKeyLine(text, key)
	if ok {
		start := lines[startLine].start
		end := lines[lastLine].end
		original := text[start:end]
		if original == line {
			return nil, nil
		}
		return []RefactorEdit{{Start: start, End: end, Old: original, New: line}}, nil
	}
	closing := lines[fm.closingLine]
	insert := line + "\n"
	return []RefactorEdit{{Start: closing.start, End: closing.start, Old: "", New: insert}}, nil
}

func renameTagEdits(text, oldTag, newTag string) ([]RefactorEdit, error) {
	values, present, ok := propertyScalars(text, "tags")
	if !ok {
		return nil, ErrConflict
	}
	if !present {
		return nil, nil
	}
	oldKey := normalizeTagKey(oldTag)
	newKey := normalizeTagKey(newTag)
	if oldKey == "" || newKey == "" {
		return nil, ErrProperty
	}
	if !containsTagKey(values, oldKey) {
		return nil, nil
	}
	desired := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		next := value
		if normalizeTagKey(value) == oldKey {
			next = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(newTag), "#"))
		}
		key := normalizeTagKey(next)
		if key == "" {
			continue
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		desired = append(desired, next)
	}
	keyLine, _, lastLine, found := propertyKeyLine(text, "tags")
	if !found {
		return nil, ErrConflict
	}
	lines := textLineSpans(text)
	start := lines[keyLine].start
	end := lines[lastLine].end
	original := text[start:end]
	block := false
	for _, line := range lines[keyLine : lastLine+1] {
		trimmed := strings.TrimSpace(line.text)
		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			block = true
			break
		}
	}
	encoded := make([]string, 0, len(desired))
	for _, value := range desired {
		item, err := encodeYAMLValue(value)
		if err != nil {
			return nil, err
		}
		encoded = append(encoded, item)
	}
	var rebuilt string
	if block {
		indent := "  "
		for _, line := range lines[keyLine+1 : lastLine+1] {
			trimmed := strings.TrimSpace(line.text)
			if strings.HasPrefix(trimmed, "-") {
				index := strings.Index(line.text, "-")
				if index > 0 {
					indent = line.text[:index]
				}
				break
			}
		}
		var builder strings.Builder
		builder.WriteString("tags:")
		for _, item := range encoded {
			builder.WriteByte('\n')
			builder.WriteString(indent)
			builder.WriteString("- ")
			builder.WriteString(item)
		}
		rebuilt = builder.String()
	} else {
		flow := strings.Contains(original, "[")
		switch {
		case flow || len(encoded) > 1:
			rebuilt = "tags: [" + strings.Join(encoded, ", ") + "]"
		case len(encoded) == 1:
			rebuilt = "tags: " + encoded[0]
		default:
			rebuilt = "tags: []"
		}
	}
	if rebuilt == original {
		return nil, nil
	}
	return []RefactorEdit{{Start: start, End: end, Old: original, New: rebuilt}}, nil
}

func normalizeTagKey(value string) string {
	key := strings.TrimSpace(value)
	key = strings.TrimPrefix(key, "#")
	return strings.TrimPrefix(documents.Key(key), "#")
}

func containsTagKey(values []string, key string) bool {
	for _, value := range values {
		if normalizeTagKey(value) == key {
			return true
		}
	}
	return false
}
