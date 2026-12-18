package document

import (
	"strings"
	"testing"
)

func commandSnapshot(t *testing.T, text string) Snapshot {
	t.Helper()
	return Parse("Команды/Обзор.md", "md", []byte(text))
}

func TestCommandHeaderParsing(t *testing.T) {
	valid := "---\nname: Architecture Review\nscope: current-folder\nprovider: local\nmode: review\n---\nПроверь архитектуру папки."
	snapshot := commandSnapshot(t, valid)
	if snapshot.Command == nil || snapshot.Command.Reason != "" || snapshot.Command.Name != "Architecture Review" ||
		snapshot.Command.Scope != "current-folder" || snapshot.Command.Provider != "local" || snapshot.Command.Mode != "review" ||
		snapshot.Command.Prompt != "Проверь архитектуру папки." {
		t.Fatalf("valid command: %+v", snapshot.Command)
	}
	for _, test := range []struct {
		name, text, reason string
	}{
		{"missing field", "---\nname: X\nscope: vault\nprovider: local\n---\nТело.", "нет обязательного поля mode"},
		{"bad mode", "---\nname: X\nscope: vault\nprovider: local\nmode: hack\n---\nТело.", "неподдерживаемое значение mode"},
		{"bad scope", "---\nname: X\nscope: everywhere\nprovider: local\nmode: review\n---\nТело.", "неподдерживаемое значение scope"},
		{"bad provider", "---\nname: X\nscope: vault\nprovider: cloud\nmode: review\n---\nТело.", "неподдерживаемое значение provider"},
		{"empty prompt", "---\nname: X\nscope: vault\nprovider: local\nmode: review\n---\n", "пустой промпт"},
		{"empty name", "---\nname: \"\"\nscope: vault\nprovider: local\nmode: review\n---\nТело.", "нет обязательного поля name"},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := commandSnapshot(t, test.text)
			if snapshot.Command == nil || snapshot.Command.Reason != test.reason {
				t.Fatalf("%s: %+v", test.name, snapshot.Command)
			}
		})
	}
}

func TestOrdinaryNotesAreNotCommands(t *testing.T) {
	for _, text := range []string{
		"# Обычная заметка\n\nТекст.",
		"---\ntitle: Заметка\ntags: [a]\n---\nТекст.",
		"---\nname: Только имя\n---\nТекст.",
	} {
		if snapshot := commandSnapshot(t, text); snapshot.Command != nil {
			t.Fatalf("ordinary note became a command: %+v", snapshot.Command)
		}
	}
	// Two keys make a candidate even when invalid, so the reason is visible.
	snapshot := commandSnapshot(t, "---\nname: X\nmode: review\n---\n")
	if snapshot.Command == nil || snapshot.Command.Reason == "" {
		t.Fatalf("candidate without reason: %+v", snapshot.Command)
	}
}

func TestCommandPromptKeepsBodyOnly(t *testing.T) {
	snapshot := commandSnapshot(t, "---\nname: X\nscope: vault\nprovider: local\nmode: question\n---\nПервая строка.\n\nВторая строка.\n")
	if snapshot.Command == nil || snapshot.Command.Prompt != "Первая строка.\n\nВторая строка." {
		t.Fatalf("prompt body: %+v", snapshot.Command)
	}
	if strings.Contains(snapshot.Command.Prompt, "name:") {
		t.Fatal("frontmatter leaked into the prompt")
	}
}
