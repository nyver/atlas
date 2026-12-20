package vault

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestBuiltinTemplatesAndCustomCopy(t *testing.T) {
	w, _ := workspace(t, "base")
	list, err := w.ListTemplates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 5 {
		t.Fatalf("builtin template count = %d: %+v", len(list), list)
	}
	required := map[string][]string{
		"ADR":        {"Контекст", "Решение", "Последствия"},
		"RFC":        {"Предложение", "Альтернативы"},
		"HLD":        {"Компоненты", "Интерфейсы"},
		"Интервью":   {"Вопросы", "Ответ"},
		"Постмортем": {"Влияние", "Хронология", "Причины", "Меры"},
	}
	for _, info := range list {
		if info.Source != "builtin" || info.Path != "" || info.Revision == "" {
			t.Fatalf("builtin metadata: %+v", info)
		}
		sections, ok := required[info.Title]
		if !ok {
			t.Fatalf("unexpected builtin: %+v", info)
		}
		source, err := w.ReadTemplate(info.ID)
		if err != nil {
			t.Fatalf("read %s: %v", info.ID, err)
		}
		if !strings.Contains(source.Text, "{{name}}") {
			t.Fatalf("template %s lost name variable", info.Title)
		}
		for _, section := range sections {
			if !strings.Contains(source.Text, section) {
				t.Fatalf("template %s missing section %s", info.Title, section)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Templates")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("listing templates changed the vault: %v", err)
	}

	first, err := w.CopyTemplate(t.Context(), CopyTemplateInput{TemplateID: "builtin:adr", OperationID: uuid.NewString()})
	if err != nil || first.Node.Path != "Templates/ADR.md" {
		t.Fatalf("first copy: %+v, %v", first, err)
	}
	original := readDisk(t, w, first.Node)
	for _, token := range []string{"{{name}}", "{{date}}", "{{selection}}"} {
		if !strings.Contains(original, token) {
			t.Fatalf("copy lost variable %s", token)
		}
	}
	second, err := w.CopyTemplate(t.Context(), CopyTemplateInput{TemplateID: "builtin:adr", OperationID: uuid.NewString()})
	if err != nil || second.Node.Path != "Templates/ADR (2).md" || readDisk(t, w, first.Node) != original {
		t.Fatalf("free copy name: %+v, %v", second, err)
	}
	if _, err := w.CopyTemplate(t.Context(), CopyTemplateInput{
		TemplateID: "builtin:adr", Name: "ADR.md", OperationID: uuid.NewString(),
	}); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("explicit occupied copy name accepted: %v", err)
	}
	if readDisk(t, w, first.Node) != original {
		t.Fatal("occupied copy overwrote existing template")
	}

	customText := "---\nowner: \"{{yaml.owner}}\"\n---\n# {{name}}\n\nМой вариант\n"
	putFile(t, filepath.Join(w.RootPath, "Templates", "ADR.md"), customText)
	putFile(t, filepath.Join(w.RootPath, "Templates", "Заметка.txt"), "ignored")
	if err := os.Mkdir(filepath.Join(w.RootPath, "Templates", "Вложенная"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w.RootPath, "Templates", "Вложенная", "Вложенный.md"), "ignored")
	list, err = w.ListTemplates(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 7 {
		t.Fatalf("custom list = %d: %+v", len(list), list)
	}
	var custom TemplateInfo
	for _, item := range list[:5] {
		if item.Source != "builtin" {
			t.Fatalf("builtin source changed: %+v", item)
		}
	}
	for _, item := range list[5:] {
		if item.Source != "file" || item.Path != "Templates/ADR.md" && item.Path != "Templates/ADR (2).md" {
			t.Fatalf("custom metadata: %+v", item)
		}
		if item.Path == "Templates/ADR.md" {
			custom = item
		}
	}
	if custom.ID == "" || custom.Revision == "" {
		t.Fatalf("custom template not detected: %+v", list)
	}
	source, err := w.ReadTemplate(custom.ID)
	if err != nil || source.Text != strings.ReplaceAll(customText, "\r\n", "\n") ||
		source.Info.Path != "Templates/ADR.md" || source.Info.Source != "file" {
		t.Fatalf("latest custom source: %+v, %v", source, err)
	}
	if source.Info.ID == list[0].ID {
		t.Fatal("custom and builtin IDs are not distinct")
	}
}
