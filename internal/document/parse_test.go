package document

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrainingCoordinates(t *testing.T) {
	name := "Заметки/Финансовый календарь.md"
	data, err := os.ReadFile(filepath.Join("../../tests/fixtures/training", name))
	if err != nil {
		t.Fatal(err)
	}
	doc := Parse(name, "md", data)
	if doc.Title != "Финансовый календарь" || len(doc.Meta.Tags) != 1 || doc.Meta.Tags[0] != "calendar" ||
		len(doc.Headings) != 3 || doc.Headings[1].Line != 8 || len(doc.Links) != 1 ||
		doc.Links[0].Raw != "Уведомления" || doc.Links[0].Line != 13 {
		t.Fatalf("Unexpected metadata or coordinates: %+v", doc)
	}
}

func TestLinksIgnoreCodeAndHTML(t *testing.T) {
	raw := "---\r\nstatus: Принято\r\n---\r\n# Заголовок\r\n\r\n" +
		"[[Есть|Текст]] ![[Картинка.png|250]] [Перейти](Нота.md#секция)\r\n" +
		"`[[Код]]` \\[[Экранирована]] <!-- [[Комментарий]] -->\r\n\r\n" +
		"```markdown\r\n[[Блок]]\r\n```\r\n"
	doc := Parse("Тест.md", "md", []byte("\ufeff"+raw))
	if len(doc.Links) != 3 {
		t.Fatalf("Expected three links: %+v", doc.Links)
	}
	for _, link := range doc.Links {
		if link.Line != 6 {
			t.Fatalf("Expected line 6: %+v", link)
		}
	}
	if doc.Links[0].Label != "Текст" || doc.Links[1].Relation != "embed" || doc.Links[2].Raw != "Нота.md#секция" {
		t.Fatalf("Unexpected links: %+v", doc.Links)
	}
}

func TestInvalidPropertiesKeepMarkdown(t *testing.T) {
	for _, header := range []string{"title: !custom Запрещено", "title: *missing", "вложение: [", "title: &name X\naliases: [*name]"} {
		doc := Parse("Note.md", "md", []byte("---\n"+header+"\n---\n# Доступный текст\n[[Цель]]"))
		if !doc.Meta.Invalid || doc.Title != "Доступный текст" || len(doc.Links) != 1 {
			t.Fatalf("Invalid YAML hid body: %+v", doc)
		}
	}
}
