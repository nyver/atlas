package vault

import (
	"os"
	"strings"
	"testing"
)

func TestDocumentationTemplateExample(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(readme), "\r\n", "\n")
	section := strings.Index(text, "### Templates")
	if section < 0 {
		t.Fatal("README is missing the Templates section")
	}
	rest := text[section:]
	start := strings.Index(rest, "```markdown\n")
	if start < 0 {
		t.Fatal("README template example is missing")
	}
	rest = rest[start+len("```markdown\n"):]
	end := strings.Index(rest, "\n```")
	if end < 0 {
		t.Fatal("README template example has no closing fence")
	}
	source := rest[:end+1]
	inspection, err := InspectTemplate(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(inspection.YAMLKeys) != 1 || inspection.YAMLKeys[0] != "owner" || !inspection.UsesSelection ||
		!inspection.UsesDate || !inspection.UsesName || !inspection.UsesFolder {
		t.Fatalf("documented variables: %+v", inspection)
	}
	fields, err := ExtractTemplateFields("---\nowner: Олег\n---\n# Источник\n", inspection.YAMLKeys)
	if err != nil || len(fields) != 1 || !fields[0].Available || fields[0].Value != "Олег" {
		t.Fatalf("documented YAML extraction: %+v, %v", fields, err)
	}
	rendered, err := RenderTemplate(source, TemplateContext{
		Date: "2026-12-20", Name: "Очередь", Folder: "Проекты/API",
		Selection: "см. {{name}}\nисходный текст", YAML: map[string]string{"owner": "Олег"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "---\nowner: \"Олег\"\ncreated: \"2026-12-20\"\n---\n# Очередь\n\nПапка проекта — Проекты/API\n\n## Контекст\n\nсм. {{name}}\nисходный текст\n"
	if rendered != want {
		t.Fatalf("documented example rendered:\n%s\nwant:\n%s", rendered, want)
	}
	mapping, ok := yamlMapping(rendered)
	if !ok {
		t.Fatalf("documented example produced invalid YAML:\n%s", rendered)
	}
	for key, expected := range map[string]string{"owner": "Олег", "created": "2026-12-20"} {
		node, present := mappingValue(mapping, key)
		if !present || node.Value != expected {
			t.Fatalf("documented YAML property %s = %+v, present=%v", key, node, present)
		}
	}
}
