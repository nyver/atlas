package vault

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type TemplateContext struct {
	Date      string
	Name      string
	Folder    string
	Selection string
	YAML      map[string]string
}

type TemplateInspection struct {
	Variables     []string `json:"variables"`
	YAMLKeys      []string `json:"yamlKeys"`
	UsesSelection bool     `json:"usesSelection"`
	UsesDate      bool     `json:"usesDate"`
	UsesName      bool     `json:"usesName"`
	UsesFolder    bool     `json:"usesFolder"`
}

type TemplateField struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

type templateToken struct {
	start, end           int
	valueStart, valueEnd int
	inner                string
	yamlKey              string
	yaml                 bool
	line, column         int
}

type parsedTemplate struct {
	source        string
	frontMatter   frontMatter
	tokens        []templateToken
	yamlKeys      []string
	variables     []string
	usesSelection bool
	usesDate      bool
	usesName      bool
	usesFolder    bool
}

func templatePosition(source string, offset int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	line, start := 1, 0
	for index := 0; index < offset && index < len(source); index++ {
		if source[index] == '\n' {
			line++
			start = index + 1
		}
	}
	column := utf8.RuneCountInString(source[start:offset]) + 1
	return line, column
}

func templateSyntaxError(source string, offset int, message string) error {
	line, column := templatePosition(source, offset)
	return &TemplateError{Line: line, Column: column, Offset: offset, Message: message}
}

func validateTemplateVariable(inner string, source string, offset int, raw string) (string, bool, error) {
	switch inner {
	case "date", "name", "folder", "selection":
		return "", false, nil
	}
	if strings.HasPrefix(inner, "yaml.") {
		key := strings.TrimPrefix(inner, "yaml.")
		if validPropertyName(key) {
			return key, true, nil
		}
		return "", false, templateSyntaxError(source, offset, "недопустимое имя свойства в переменной "+raw)
	}
	return "", false, templateSyntaxError(source, offset, "неизвестная переменная "+raw)
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func parseTemplate(source string) (*parsedTemplate, error) {
	if len(source) > MaxText {
		return nil, ErrExceeded
	}
	fm := splitFrontMatter(source)
	if fm.present && !fm.valid {
		return nil, templateSyntaxError(source, 0, "некорректный или слишком большой YAML-заголовок")
	}
	lines := textLineSpans(source)
	yamlStart, yamlEnd := -1, -1
	if fm.present && fm.valid && fm.closingLine < len(lines) {
		if fm.firstYAML < len(lines) {
			yamlStart = lines[fm.firstYAML].start
		} else {
			yamlStart = len(source)
		}
		yamlEnd = lines[fm.closingLine].start
	}
	parsed := &parsedTemplate{source: source, frontMatter: fm}
	for cursor := 0; cursor < len(source); {
		relative := strings.Index(source[cursor:], "{{")
		if relative < 0 {
			break
		}
		start := cursor + relative
		closeRelative := strings.Index(source[start+2:], "}}")
		if closeRelative < 0 {
			return nil, templateSyntaxError(source, start, "не закрыта переменная шаблона")
		}
		end := start + 2 + closeRelative + 2
		inner := source[start+2 : end-2]
		raw := source[start:end]
		yamlKey, _, err := validateTemplateVariable(inner, source, start, raw)
		if err != nil {
			return nil, err
		}
		line, column := templatePosition(source, start)
		token := templateToken{start: start, end: end, inner: inner, yamlKey: yamlKey, line: line, column: column}
		if yamlStart >= 0 && start >= yamlStart && start < yamlEnd {
			token.yaml = true
			lineIndex := -1
			for index, span := range lines {
				if start >= span.start && start <= span.end {
					lineIndex = index
					break
				}
			}
			if lineIndex < 0 {
				return nil, templateSyntaxError(source, start, "переменная вне YAML-заголовка")
			}
			span := lines[lineIndex]
			colon := strings.IndexByte(span.text, ':')
			keyPart := ""
			if colon > 0 {
				keyPart = strings.TrimSpace(span.text[:colon])
			}
			want := `"` + raw + `"`
			if colon <= 0 || keyPart == "" || strings.TrimSpace(span.text[colon+1:]) != want {
				return nil, templateSyntaxError(source, start,
					"в YAML-заголовке переменная допустима только как полное строковое значение в двойных кавычках")
			}
			found := strings.Index(span.text[colon+1:], want)
			if found < 0 {
				return nil, templateSyntaxError(source, start, "не удалось найти значение переменной в YAML-заголовке")
			}
			token.valueStart = span.start + colon + 1 + found
			token.valueEnd = token.valueStart + len(want)
		}
		parsed.tokens = append(parsed.tokens, token)
		parsed.variables = appendUnique(parsed.variables, inner)
		switch inner {
		case "selection":
			parsed.usesSelection = true
		case "date":
			parsed.usesDate = true
		case "name":
			parsed.usesName = true
		case "folder":
			parsed.usesFolder = true
		default:
			if yamlKey != "" {
				parsed.yamlKeys = appendUnique(parsed.yamlKeys, yamlKey)
			}
		}
		cursor = end
	}
	return parsed, nil
}

func templateTokenValue(token templateToken, context TemplateContext) string {
	switch token.inner {
	case "date":
		return context.Date
	case "name":
		return context.Name
	case "folder":
		return context.Folder
	case "selection":
		return context.Selection
	default:
		if token.yamlKey != "" && context.YAML != nil {
			return context.YAML[token.yamlKey]
		}
		return ""
	}
}

func encodeYAMLString(value string) (string, error) {
	if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return "", ErrTemplateSyntax
	}
	return strconv.Quote(value), nil
}

var yamlErrorLine = regexp.MustCompile(`line ([0-9]+)`)

func validateRenderedTemplate(result string, _ frontMatter) error {
	if len(result) > MaxText {
		return ErrExceeded
	}
	final := splitFrontMatter(result)
	if final.present && !final.valid {
		return templateSyntaxError(result, 0, "некорректный или слишком большой YAML-заголовок после подстановки")
	}
	if !final.present {
		return nil
	}
	source := final.yamlText(result)
	if strings.TrimSpace(source) == "" {
		return nil
	}
	var root, trailing yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader([]byte(source)))
	if err := decoder.Decode(&root); err != nil {
		line, column := 1, 1
		if match := yamlErrorLine.FindStringSubmatch(err.Error()); len(match) == 2 {
			if value, convErr := strconv.Atoi(match[1]); convErr == nil {
				line = value + final.firstYAML
			}
		}
		return &TemplateError{Line: line, Column: column, Message: "ошибка YAML-заголовка после подстановки: " + err.Error()}
	}
	if err := decoder.Decode(&trailing); err != io.EOF {
		return &TemplateError{Line: final.firstYAML + 1, Column: 1, Message: "YAML-заголовок содержит несколько документов"}
	}
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode || !validSafeYAML(&root, 0) {
		return &TemplateError{Line: final.firstYAML + 1, Column: 1, Message: "YAML-заголовок должен быть отображением свойств"}
	}
	if duplicate := duplicateMappingKey(root.Content[0]); duplicate != nil {
		return &TemplateError{Line: duplicate.Line + final.firstYAML, Column: duplicate.Column,
			Message: "повторяющееся свойство YAML: " + duplicate.Value}
	}
	return nil
}

func duplicateMappingKey(node *yaml.Node) *yaml.Node {
	if node == nil {
		return nil
	}
	switch node.Kind {
	case yaml.MappingNode:
		seen := map[string]bool{}
		for index := 0; index+1 < len(node.Content); index += 2 {
			key := node.Content[index]
			if seen[key.Value] {
				return key
			}
			seen[key.Value] = true
			if duplicate := duplicateMappingKey(node.Content[index+1]); duplicate != nil {
				return duplicate
			}
		}
	case yaml.SequenceNode:
		for _, child := range node.Content {
			if duplicate := duplicateMappingKey(child); duplicate != nil {
				return duplicate
			}
		}
	}
	return nil
}

func RenderTemplate(source string, context TemplateContext) (string, error) {
	parsed, err := parseTemplate(source)
	if err != nil {
		return "", err
	}
	var builder strings.Builder
	cursor := 0
	appendLimited := func(value string) error {
		if builder.Len()+len(value) > MaxText {
			return ErrExceeded
		}
		builder.WriteString(value)
		return nil
	}
	for _, token := range parsed.tokens {
		value := templateTokenValue(token, context)
		if token.yaml {
			if err := appendLimited(source[cursor:token.valueStart]); err != nil {
				return "", err
			}
			encoded, err := encodeYAMLString(value)
			if err != nil {
				return "", &TemplateError{Line: token.line, Column: token.column, Message: "недопустимое значение YAML-переменной"}
			}
			if err := appendLimited(encoded); err != nil {
				return "", err
			}
			cursor = token.valueEnd
		} else {
			if err := appendLimited(source[cursor:token.start]); err != nil {
				return "", err
			}
			if err := appendLimited(value); err != nil {
				return "", err
			}
			cursor = token.end
		}
	}
	if err := appendLimited(source[cursor:]); err != nil {
		return "", err
	}
	result := builder.String()
	if err := validateRenderedTemplate(result, parsed.frontMatter); err != nil {
		return "", err
	}
	return result, nil
}

func InspectTemplate(source string) (TemplateInspection, error) {
	parsed, err := parseTemplate(source)
	if err != nil {
		return TemplateInspection{}, err
	}
	if _, err := RenderTemplate(source, TemplateContext{}); err != nil {
		return TemplateInspection{}, err
	}
	return TemplateInspection{
		Variables: parsed.variables, YAMLKeys: parsed.yamlKeys,
		UsesSelection: parsed.usesSelection, UsesDate: parsed.usesDate, UsesName: parsed.usesName, UsesFolder: parsed.usesFolder,
	}, nil
}

func templateSourceMapping(text string) (*yaml.Node, bool) {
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
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode || !validSafeYAML(&root, 0) {
		return nil, false
	}
	if duplicateMappingKey(root.Content[0]) != nil {
		return nil, false
	}
	return root.Content[0], true
}

func templateScalarText(node *yaml.Node) (string, bool, string) {
	if node == nil {
		return "", false, "complex"
	}
	switch node.Kind {
	case yaml.ScalarNode:
		switch node.Tag {
		case "!!str", "!!int", "!!float", "!!bool", "!!timestamp":
			return node.Value, true, ""
		case "!!null":
			return "", false, "empty"
		default:
			return "", false, "complex"
		}
	case yaml.SequenceNode:
		values := make([]string, 0, len(node.Content))
		for _, item := range node.Content {
			if item.Kind != yaml.ScalarNode {
				return "", false, "complex"
			}
			switch item.Tag {
			case "!!str", "!!int", "!!float", "!!bool", "!!timestamp":
				values = append(values, item.Value)
			case "!!null":
				continue
			default:
				return "", false, "complex"
			}
		}
		return strings.Join(values, ", "), true, ""
	default:
		return "", false, "complex"
	}
}

func ExtractTemplateFields(sourceText string, keys []string) ([]TemplateField, error) {
	if len(sourceText) > MaxText {
		return nil, ErrExceeded
	}
	fields := make([]TemplateField, 0, len(keys))
	seen := map[string]bool{}
	ordered := make([]string, 0, len(keys))
	for _, key := range keys {
		if !validPropertyName(key) || seen[key] {
			continue
		}
		seen[key] = true
		ordered = append(ordered, key)
	}
	mapping, ok := templateSourceMapping(sourceText)
	if !ok {
		for _, key := range ordered {
			fields = append(fields, TemplateField{Key: key, Available: false, Reason: "invalid"})
		}
		return fields, nil
	}
	for _, key := range ordered {
		field := TemplateField{Key: key}
		value, present := mappingValue(mapping, key)
		if !present {
			field.Reason = "missing"
			fields = append(fields, field)
			continue
		}
		text, available, reason := templateScalarText(value)
		field.Value, field.Available, field.Reason = text, available, reason
		fields = append(fields, field)
	}
	return fields, nil
}

func TemplateErrorOf(err error) *TemplateError {
	var templateErr *TemplateError
	if errors.As(err, &templateErr) {
		return templateErr
	}
	return nil
}
