package vault

import (
	"errors"
	"strings"
	"testing"
)

func TestRenderTemplateVariablesSinglePass(t *testing.T) {
	source := "---\nowner: \"{{yaml.owner}}\"\ncreated: \"{{date}}\"\n---\n# {{name}}\n\nПапка: {{folder}}\n\n{{selection}}\n\n{{yaml.owner}} / {{yaml.owner}}\n"
	context := TemplateContext{
		Date: "2026-12-20", Name: "Очередь", Folder: "Проекты/API",
		Selection: "см. {{name}}\nвторая строка", YAML: map[string]string{"owner": "Лев"},
	}
	rendered, err := RenderTemplate(source, context)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"owner: \"Лев\"", "created: \"2026-12-20\"", "# Очередь", "Папка: Проекты/API",
		"см. {{name}}\nвторая строка", "Лев / Лев",
	} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("rendered template missing %q:\n%s", expected, rendered)
		}
	}
	if strings.Count(rendered, "Лев") != 3 {
		t.Fatalf("repeated variable replaced incorrectly:\n%s", rendered)
	}
	inspection, err := InspectTemplate(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(inspection.YAMLKeys) != 1 || inspection.YAMLKeys[0] != "owner" || !inspection.UsesSelection ||
		!inspection.UsesDate || !inspection.UsesName || !inspection.UsesFolder {
		t.Fatalf("inspection: %+v", inspection)
	}

	// An empty folder and selection at the root are allowed.
	root, err := RenderTemplate("{{folder}}|{{selection}}|{{name}}", TemplateContext{Name: "Корень"})
	if err != nil || root != "||Корень" {
		t.Fatalf("root context: %q, %v", root, err)
	}
}

func TestTemplateYAMLHeaderRulesAndSpecialCharacters(t *testing.T) {
	source := "---\nowner: \"{{yaml.owner}}\"\n---\n# {{name}}\n"
	owner := "Команда: \"А\" #1"
	rendered, err := RenderTemplate(source, TemplateContext{Name: "Отчёт", YAML: map[string]string{"owner": owner}})
	if err != nil {
		t.Fatal(err)
	}
	mapping, ok := yamlMapping(rendered)
	if !ok {
		t.Fatalf("rendered header is invalid YAML:\n%s", rendered)
	}
	value, present := mappingValue(mapping, "owner")
	if !present || value.Value != owner {
		t.Fatalf("owner value: %+v, present=%v", value, present)
	}

	multi := "строка 1\nстрока \"2\"\t#3"
	rendered, err = RenderTemplate("---\nnote: \"{{selection}}\"\n---\ntext\n", TemplateContext{Selection: multi})
	if err != nil {
		t.Fatal(err)
	}
	mapping, ok = yamlMapping(rendered)
	value, present = mappingValue(mapping, "note")
	if !ok || !present || value.Value != multi {
		t.Fatalf("multiline YAML value: %+v, ok=%v, %v", value, ok, rendered)
	}

	for name, invalid := range map[string]struct {
		source string
		line   int
	}{
		"unquoted":     {"---\nowner: {{yaml.owner}}\n---\n", 2},
		"quoted text":  {"---\nowner: \"x {{yaml.owner}}\"\n---\n", 2},
		"single quote": {"---\nowner: '{{yaml.owner}}'\n---\n", 2},
		"key position": {"---\n{{yaml.owner}}: value\n---\n", 2},
		"block scalar": {"---\nowner: |\n  \"{{yaml.owner}}\"\n---\n", 3},
		"two tokens":   {"---\nowner: \"{{yaml.owner}}{{date}}\"\n---\n", 2},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := RenderTemplate(invalid.source, TemplateContext{YAML: map[string]string{"owner": "x"}})
			if !errors.Is(err, ErrTemplateSyntax) {
				t.Fatalf("template accepted: %v", err)
			}
			location := TemplateErrorOf(err)
			if location == nil || location.Line != invalid.line {
				t.Fatalf("error location = %+v, want line %d", location, invalid.line)
			}
		})
	}
	if _, err := RenderTemplate("---\nowner: [unclosed\n---\n", TemplateContext{}); !errors.Is(err, ErrTemplateSyntax) {
		t.Fatalf("invalid final header accepted: %v", err)
	}
	if _, err := RenderTemplate("---\nowner: \"{{yaml.owner}}\"\n---\n", TemplateContext{
		YAML: map[string]string{"owner": strings.Repeat("a", 70*1024)},
	}); !errors.Is(err, ErrTemplateSyntax) {
		t.Fatalf("oversized substituted header accepted: %v", err)
	}
}

func TestTemplateErrorsLocationsAndLimits(t *testing.T) {
	_, err := RenderTemplate("line one\nline two\n{{nmae}}\n", TemplateContext{})
	if !errors.Is(err, ErrTemplateSyntax) {
		t.Fatalf("unknown token accepted: %v", err)
	}
	location := TemplateErrorOf(err)
	if location == nil || location.Line != 3 || location.Column != 1 || !strings.Contains(location.Message, "nmae") {
		t.Fatalf("unknown token location: %+v", location)
	}
	_, err = RenderTemplate("first\n{{name", TemplateContext{})
	if !errors.Is(err, ErrTemplateSyntax) || TemplateErrorOf(err).Line != 2 {
		t.Fatalf("unclosed variable location: %v", err)
	}
	for _, template := range []string{"{{yaml.a b}}", "{{yaml.}}", "{{date.x}}", "{{ name }}"} {
		if _, err := RenderTemplate(template, TemplateContext{}); !errors.Is(err, ErrTemplateSyntax) {
			t.Fatalf("invalid variable %q accepted: %v", template, err)
		}
	}
	_, err = RenderTemplate("---\nname: {{nmae}}\n---\n", TemplateContext{})
	if !errors.Is(err, ErrTemplateSyntax) || TemplateErrorOf(err).Line != 2 {
		t.Fatalf("unknown YAML token location: %v", err)
	}
	if _, err := RenderTemplate(strings.Repeat("a", MaxText+1), TemplateContext{}); !errors.Is(err, ErrExceeded) {
		t.Fatalf("oversized source accepted: %v", err)
	}
	if _, err := RenderTemplate("{{selection}}!", TemplateContext{Selection: strings.Repeat("a", MaxText)}); !errors.Is(err, ErrExceeded) {
		t.Fatalf("oversized result accepted: %v", err)
	}
	_, err = InspectTemplate("---\nowner: {{yaml.owner}}\n---\n")
	if !errors.Is(err, ErrTemplateSyntax) {
		t.Fatalf("inspection accepted invalid YAML position: %v", err)
	}
}

func TestExtractTemplateFields(t *testing.T) {
	source := "---\nowner: \"Команда: \\\"А\\\" #1\"\ncount: 42\nactive: true\nday: 2026-12-20\ntags: [one, two]\nempty:\nblank: \"\"\nnested:\n  key: value\ncomplexList:\n  - a\n  - b: c\n---\n# Заметка\n"
	fields, err := ExtractTemplateFields(source, []string{
		"owner", "count", "active", "day", "tags", "empty", "blank", "nested", "complexList", "missing", "owner",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 10 {
		t.Fatalf("field count = %d: %+v", len(fields), fields)
	}
	byKey := map[string]TemplateField{}
	for _, field := range fields {
		byKey[field.Key] = field
	}
	if field := byKey["owner"]; !field.Available || field.Value != "Команда: \"А\" #1" {
		t.Fatalf("quoted owner: %+v", field)
	}
	for key, want := range map[string]string{"count": "42", "active": "true", "day": "2026-12-20", "tags": "one, two"} {
		if field := byKey[key]; !field.Available || field.Value != want {
			t.Fatalf("%s field: %+v", key, field)
		}
	}
	if field := byKey["blank"]; !field.Available || field.Value != "" {
		t.Fatalf("explicit empty string: %+v", field)
	}
	if field := byKey["empty"]; field.Available || field.Reason != "empty" {
		t.Fatalf("null field: %+v", field)
	}
	for _, key := range []string{"nested", "complexList"} {
		if field := byKey[key]; field.Available || field.Reason != "complex" {
			t.Fatalf("%s field: %+v", key, field)
		}
	}
	if field := byKey["missing"]; field.Available || field.Reason != "missing" {
		t.Fatalf("missing field: %+v", field)
	}

	for name, invalid := range map[string]string{
		"invalid":   "---\nowner: [\n---\n",
		"duplicate": "---\nowner: A\nowner: B\n---\n",
	} {
		fields, err := ExtractTemplateFields(invalid, []string{"owner"})
		if err != nil || len(fields) != 1 || fields[0].Available || fields[0].Reason != "invalid" {
			t.Fatalf("%s source: %+v, %v", name, fields, err)
		}
	}
	fields, err = ExtractTemplateFields("# Без заголовка\n", []string{"owner"})
	if err != nil || len(fields) != 1 || fields[0].Reason != "missing" {
		t.Fatalf("missing header: %+v, %v", fields, err)
	}
	if _, err := ExtractTemplateFields(strings.Repeat("a", MaxText+1), []string{"owner"}); !errors.Is(err, ErrExceeded) {
		t.Fatalf("oversized source accepted: %v", err)
	}

	inspection, err := InspectTemplate("{{yaml.owner}} and {{date}}")
	if err != nil || len(inspection.YAMLKeys) != 1 || inspection.YAMLKeys[0] != "owner" || !inspection.UsesDate {
		t.Fatalf("body YAML variable not requested: %+v, %v", inspection, err)
	}
}
