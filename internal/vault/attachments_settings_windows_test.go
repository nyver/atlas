package vault

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAttachmentSettingsDefaultsIsolationAndReset(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	legacy := `{"schemaVersion":1,"assistant":{"mode":"LOCAL_ONLY"},"notes":{"dailyMask":"Daily/YYYY/MM/YYYY-MM-DD.md","captureDestination":"inbox"}}`
	putFile(t, filepath.Join(first, "config.json"), legacy)

	got, err := ReadAttachmentSettings(first)
	if err != nil || got.Folder != Attachments || got.Template != DefaultAttachmentTemplate ||
		!slices.Equal(got.Folders, []string{Attachments}) {
		t.Fatalf("legacy defaults: %+v, %v", got, err)
	}
	other, err := ReadAttachmentSettings(second)
	if err != nil || other.Folder != Attachments || other.Template != DefaultAttachmentTemplate {
		t.Fatalf("second profile defaults: %+v, %v", other, err)
	}

	custom := AttachmentSettings{Folder: "Материалы/Фото", Template: "{note}-{name}-{date}-{id}"}
	if err := WriteAttachmentSettings(first, custom); err != nil {
		t.Fatal(err)
	}
	got, err = ReadAttachmentSettings(first)
	if err != nil || got.Folder != "Материалы/Фото" || got.Template != "{note}-{name}-{date}-{id}" ||
		!slices.Equal(got.Folders, []string{Attachments, "Материалы/Фото"}) {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	fields, err := ReadConfig(first)
	if err != nil || !strings.Contains(string(fields["notes"]), "Daily") ||
		!strings.Contains(string(fields["assistant"]), "LOCAL_ONLY") {
		t.Fatalf("other profile sections changed: %+v, %v", fields, err)
	}
	isolated, err := ReadAttachmentSettings(second)
	if err != nil || isolated.Folder != Attachments {
		t.Fatalf("second profile was modified: %+v, %v", isolated, err)
	}
	if _, err := os.Stat(filepath.Join(first, "Материалы")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("saving settings created folders: %v", err)
	}

	// A second saved destination becomes history and remains after reset.
	if err := WriteAttachmentSettings(first, AttachmentSettings{Folder: "Архив", Template: "{date}-{id}"}); err != nil {
		t.Fatal(err)
	}
	got, err = ReadAttachmentSettings(first)
	if err != nil || !slices.Equal(got.Folders, []string{Attachments, "Архив", "Материалы/Фото"}) {
		t.Fatalf("folder history: %+v, %v", got, err)
	}
	reset, err := ResetAttachmentSettings(first)
	if err != nil || reset.Folder != Attachments || reset.Template != DefaultAttachmentTemplate ||
		!slices.Equal(reset.Folders, []string{Attachments, "Архив", "Материалы/Фото"}) {
		t.Fatalf("reset: %+v, %v", reset, err)
	}
}

func TestAttachmentTemplateExpansionAndValidation(t *testing.T) {
	now := time.Date(2026, 12, 20, 15, 4, 5, 0, time.Local)
	id := "111111112222"
	got, err := ExpandAttachmentTemplate("{note}-{name}-{date}-{id}", "Заметки/Отчёт.md", "Схема (итог) #1.pdf", now, id)
	if err != nil || got != "Отчёт-Схема (итог) #1-2026-12-20-111111112222" {
		t.Fatalf("expansion: %q, %v", got, err)
	}
	if got, err := ExpandAttachmentTemplate("{name}-{name}", "Запись.md", "", now, id); err != nil || got != "clipboard-clipboard" {
		t.Fatalf("clipboard fallback: %q, %v", got, err)
	}
	for _, template := range []string{
		"", "a/b", `a\b`, "a:b", "prefix-{unknown}", "{date", "date}", "{date}.", "name ",
		strings.Repeat("a", 200),
	} {
		if _, err := ExpandAttachmentTemplate(template, "Запись.md", "file.bin", now, id); !errors.Is(err, ErrAttachmentSettings) {
			t.Fatalf("invalid template %q accepted: %v", template, err)
		}
	}
	if _, err := ExpandAttachmentTemplate("{note}", "CON.md", "file.bin", now, id); !errors.Is(err, ErrAttachmentSettings) {
		t.Fatalf("reserved expanded name accepted: %v", err)
	}

	for _, settings := range []AttachmentSettings{
		{Folder: "../outside", Template: "{id}"},
		{Folder: "/absolute", Template: "{id}"},
		{Folder: "safe/../outside", Template: "{id}"},
		{Folder: ".git/hooks", Template: "{id}"},
		{Folder: "Templates", Template: "{id}"},
		{Folder: "CON", Template: "{id}"},
		{Folder: "ok", Template: "{bad}"},
	} {
		home := t.TempDir()
		before, _ := ReadAttachmentSettings(home)
		if err := WriteAttachmentSettings(home, settings); !errors.Is(err, ErrAttachmentSettings) {
			t.Fatalf("invalid settings %+v accepted: %v", settings, err)
		}
		after, err := ReadAttachmentSettings(home)
		if err != nil || after.Folder != before.Folder || after.Template != before.Template {
			t.Fatalf("invalid write changed profile: %+v, %v", after, err)
		}
	}
	home := t.TempDir()
	putFile(t, filepath.Join(home, "config.json"), `{"schemaVersion":1,"attachments":{"folder":"../bad","template":"{id}"}}`)
	if _, err := ReadAttachmentSettings(home); !errors.Is(err, ErrConfig) {
		t.Fatalf("corrupt attachment profile accepted: %v", err)
	}
}

func TestAttachmentSettingsExampleUsesSameCode(t *testing.T) {
	settings := AttachmentSettings{Folder: "Материалы/Фото", Template: "{note}-{name}-{date}-{id}"}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)
	example, err := ExampleAttachmentName(settings, "снимок.png", now, "abcdef012345")
	if err != nil || example != "Материалы/Фото/Заметка-снимок-2026-01-02-abcdef012345.png" {
		t.Fatalf("example: %q, %v", example, err)
	}
}
