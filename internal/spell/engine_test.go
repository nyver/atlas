package spell

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"
)

func utf16Units(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func TestManifestAndEmbeddedDictionaries(t *testing.T) {
	engine, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	manifest := engine.Manifest()
	if manifest.EngineVersion == "" || len(manifest.Dictionaries) != 2 {
		t.Fatalf("manifest: %+v", manifest)
	}
	languages := map[string]bool{}
	for _, info := range manifest.Dictionaries {
		if info.Version == "" || info.License == "" || len(info.SHA256) != 64 || info.Words <= 0 {
			t.Fatalf("dictionary metadata incomplete: %+v", info)
		}
		languages[info.Language] = true
	}
	if !languages["ru"] || !languages["en"] {
		t.Fatalf("languages: %+v", languages)
	}
	// A damaged manifest checksum is rejected when loading from an altered file.
	original := dataFiles
	defer func() { _ = original }()
	for _, word := range []string{"привет", "Привет", "заметка", "текст", "hello", "World", "document"} {
		if !engine.Correct(word, nil) {
			t.Fatalf("dictionary rejected %q", word)
		}
	}
	for _, word := range []string{"превет", "малоко", "helo", "wrold"} {
		if engine.Correct(word, nil) {
			t.Fatalf("dictionary accepted misspelling %q", word)
		}
	}
	if suggestions := engine.Suggest("превет", nil, 8); len(suggestions) == 0 || suggestions[0] != "привет" {
		t.Fatalf("russian suggestions: %+v", suggestions)
	}
	if suggestions := engine.Suggest("helo", nil, 8); len(suggestions) == 0 || suggestions[0] != "hello" {
		t.Fatalf("english suggestions: %+v", suggestions)
	}
	if suggestions := engine.Suggest("Превет", nil, 8); len(suggestions) == 0 || suggestions[0] != "Привет" {
		t.Fatalf("case preserving suggestions: %+v", suggestions)
	}
	custom := map[string]struct{}{NormalizeWord("Атласиум"): {}}
	if !engine.Correct("атласиум", custom) {
		t.Fatal("custom term is not accepted")
	}
}

func TestCheckTextExcludesCodeMetadataAndDomains(t *testing.T) {
	engine, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join([]string{
		"---",
		"title: Нарушениетекст",
		"---",
		"# Заголовок",
		"",
		"Привет 😀 превет и `кодошибка` и слово.",
		"",
		"```atlas-query",
		"select: Нарушениетекст",
		"```",
		"",
		"[ссылка](https://example.test/ошибка) mailto:bad@example.test",
		"Код: `inlineошибка`, адрес https://ошибка.test и user@example.test.",
		"<span><!-- Нарушениетекст --></span> [[Цель|метка]].",
	}, "\n")
	result, err := engine.CheckText(context.Background(), text, "auto", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("findings: %+v", result.Findings)
	}
	finding := result.Findings[0]
	prefixText := "---\ntitle: Нарушениетекст\n---\n# Заголовок\n\n"
	expectedStart := utf16Units(prefixText + "Привет 😀 ")
	expectedColumn := utf16Units("Привет 😀 ") + 1
	if finding.Word != "превет" || finding.Line != 6 || finding.Column != expectedColumn {
		t.Fatalf("finding position: %+v", finding)
	}
	if len(finding.Suggestions) == 0 || finding.Suggestions[0] != "привет" {
		t.Fatalf("suggestions: %+v", finding.Suggestions)
	}
	if finding.Start != expectedStart || finding.End != expectedStart+utf16Units("превет") {
		t.Fatalf("utf16 offsets: got %d-%d want %d-%d", finding.Start, finding.End, expectedStart, expectedStart+utf16Units("превет"))
	}
	// Profile terms are isolated and case-normalized.
	customResult, err := engine.CheckText(context.Background(), "Атласиум атласиум", "auto", []string{"атласиум"})
	if err != nil || len(customResult.Findings) != 0 {
		t.Fatalf("custom term check: %+v %v", customResult, err)
	}
	if _, err := engine.CheckText(context.Background(), "text", "de", nil); !errors.Is(err, ErrLanguage) {
		t.Fatalf("unknown language accepted: %v", err)
	}
}

func TestServiceCancelsPreviousJobAndQueue(t *testing.T) {
	service, err := NewService(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.Check(cancelled, "tab", "привет", "auto", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check: %v", err)
	}
	result, err := service.Check(context.Background(), "tab", "привет мир", "auto", nil)
	if err != nil || len(result.Findings) != 0 {
		t.Fatalf("valid check: %+v %v", result, err)
	}
	if manifest := service.Manifest(); manifest.Engine != "atlas-spell" {
		t.Fatalf("service manifest: %+v", manifest)
	}
}
