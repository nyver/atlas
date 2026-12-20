package exporter

import (
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// TestWritePlaywrightSiteFixture regenerates the committed static site fixture
// used by the Playwright offline search test. It runs only when the target
// directory is supplied explicitly so ordinary go test runs stay hermetic.
func TestWritePlaywrightSiteFixture(t *testing.T) {
	target := os.Getenv("ATLAS_WRITE_PLAYWRIGHT_FIXTURE")
	if target == "" {
		t.Skip("set ATLAS_WRITE_PLAYWRIGHT_FIXTURE to regenerate frontend/tests/fixtures/site")
	}
	if !filepath.IsAbs(target) {
		absolute, err := filepath.Abs(target)
		if err != nil {
			t.Fatal(err)
		}
		target = absolute
	}
	root, profile := t.TempDir(), t.TempDir()
	writeFile(t, root, "Раздел/Первая.md", `# Первая заметка

## Кириллический раздел

Здесь есть фраза для поиска и <b>разметка</b> в тексте.

[[Раздел/Вторая|Вторая заметка]]
`)
	writeFile(t, root, "Раздел/Вторая.md", `# Вторая заметка

## Цели

Уникальное слово цель и ссылка [[Раздел/Первая|Первая заметка]].
`)
	service := newTestService(t, root, profile, newFakeRenderer(), nil)
	parent := t.TempDir()
	destID := registerFolderDest(t, service, parent)
	start, err := service.BeginSiteExport(SiteSelection{IncludeDirs: []string{"Раздел"}}, destID)
	if err != nil {
		t.Fatal(err)
	}
	finished := awaitTask(t, service, start.ID)
	if finished.State != StateCompleted || finished.Plan == nil || !finished.Plan.CanConfirm {
		t.Fatalf("fixture site prepare: %+v", finished)
	}
	confirm, err := service.Confirm(finished.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitTask(t, service, confirm.ID)
	if done.State != StateCompleted || done.Result == nil {
		t.Fatalf("fixture site write: %+v", done)
	}
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	source := done.Result.Path
	err = filepath.WalkDir(source, func(filename string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, filename)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0700)
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return err
		}
		data, err := os.ReadFile(filename)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestWritePlaywrightNoteFixture regenerates the committed standalone HTML
// fixture used by the offline single-note Playwright test.
func TestWritePlaywrightNoteFixture(t *testing.T) {
	target := os.Getenv("ATLAS_WRITE_PLAYWRIGHT_NOTE_FIXTURE")
	if target == "" {
		t.Skip("set ATLAS_WRITE_PLAYWRIGHT_NOTE_FIXTURE to regenerate frontend/tests/fixtures/note.html")
	}
	if !filepath.IsAbs(target) {
		absolute, err := filepath.Abs(target)
		if err != nil {
			t.Fatal(err)
		}
		target = absolute
	}
	root, profile := t.TempDir(), t.TempDir()
	writeBytes(t, root, "pic.png", makePNG(t, 8, 6, color.RGBA{40, 120, 200, 255}))
	writeFile(t, root, "Заметка.md", `# Перенесённая заметка

## Раздел назначения

Текст раздела и [переход к разделу](#раздел-назначения).

| Колонка | Значение |
|---|---|
| A | 1 |

![План](pic.png)<!--atlas-image {"width":240,"caption":"Подпись плана"}-->

[[Другая заметка|Соседняя подпись]] и [внешний](https://example.org/secret).

<script>window.__noteExecuted = true</script>
`)
	writeFile(t, root, "Другая заметка.md", "# Другая\n")
	parent := t.TempDir()
	service := newTestService(t, root, profile, newFakeRenderer(), nil)
	destID := registerFileDest(t, service, filepath.Join(parent, "note.html"))
	_, prepared, _ := prepareNote(t, service, root, profile, "Заметка.md", FormatHTML, destID, false)
	if prepared.State != StateCompleted || prepared.Plan == nil || !prepared.Plan.CanConfirm {
		t.Fatalf("note fixture prepare: %+v", prepared)
	}
	confirm, err := service.Confirm(prepared.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitTask(t, service, confirm.ID)
	if done.State != StateCompleted || done.Result == nil {
		t.Fatalf("note fixture write: %+v", done)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, outputBytes(t, done.Result.Path), 0600); err != nil {
		t.Fatal(err)
	}
}
