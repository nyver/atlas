package exporter

import (
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
)

func TestNoteExportPrivacySafeHTMLAndFormats(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, root, "Публичные/Заметка.md", `---
owner: YAML-secret-123
title: Открытая заметка
---
# Открытая заметка

Абзац с [разделом](#раздел-два) и [[Приватные/Тайна]] и [[Публичные/Сосед|Соседняя]] и [внешний](https://example.com/a?x=1) и ![План](план.png)<!--atlas-image {"width":320,"caption":"Подпись плана"}-->.

## Раздел два

- пункт один
- пункт два

| Колонка | Значение |
|---|---|
| a | b |

`+"```go\nfmt.Println(\"код <b>\")\n```"+`

<script>alert('xss')</script>
<!-- скрытый комментарий -->

![[код.png]]

![[схема.mmd]]

![Вставка](../Приватные/секрет.png)

![[../Приватные/диаграмма.mmd]]

Сырой текст с <b>html</b> и [плохая](javascript:alert(1)).
`)
	writeFile(t, root, "Публичные/Сосед.md", "# Сосед\n")
	writeFile(t, root, "Публичные/схема.mmd", "flowchart LR\nA-->B\n")
	writeBytes(t, root, "Публичные/код.png", makePNG(t, 4, 3, color.RGBA{10, 20, 30, 255}))
	writeBytes(t, root, "Публичные/план.png", makePNG(t, 5, 2, color.RGBA{200, 20, 30, 255}))
	writeFile(t, root, "Приватные/Тайна.md", "# Тайна\nсекрет-текст\n")
	writeFile(t, root, "Приватные/диаграмма.mmd", "flowchart LR\nPRIVATE-->SECRET\n")
	writeBytes(t, root, "Приватные/секрет.png", makePNG(t, 2, 2, color.RGBA{1, 2, 3, 255}))
	addPrivateFolder(t, root, profile, "Приватные")

	renderer := newFakeRenderer()
	service := newTestService(t, root, profile, renderer, nil)
	target := filepath.Join(outDir, "note.html")
	destID := registerFileDest(t, service, target)
	_, finished, _ := prepareNote(t, service, root, profile, "Публичные/Заметка.md", FormatHTML, destID, true)
	if finished.State != StateCompleted || finished.Err != nil || finished.Plan == nil {
		t.Fatalf("prepare failed: %+v", finished)
	}
	plan := finished.Plan
	if !plan.CanConfirm || plan.State != PlanReady || len(plan.Issues) != 0 {
		t.Fatalf("unexpected plan state: %+v", plan)
	}
	if !plan.Summary.Unsaved || len(plan.Summary.Warnings) == 0 || plan.Summary.Warnings[0].Code != "unsaved" ||
		len(plan.Summary.Documents) != 1 || !plan.Summary.Documents[0].Unsaved {
		t.Fatalf("unsaved warning missing: %+v", plan.Summary)
	}
	privateExclusions := 0
	for _, exclusion := range plan.Summary.Exclusions {
		if exclusion.Code == ExclusionPrivate {
			privateExclusions++
			if !strings.HasPrefix(exclusion.Target, "Приватные/") {
				t.Fatalf("unexpected private exclusion: %+v", exclusion)
			}
		}
	}
	if privateExclusions < 3 {
		t.Fatalf("private image/diagram/link exclusions missing: %+v", plan.Summary.Exclusions)
	}
	if strings.Contains(fmt.Sprint(plan.Summary.Exclusions), "PRIVATE-->SECRET") {
		t.Fatal("private diagram source leaked into exclusions")
	}
	assetKinds := map[string]int{}
	for _, asset := range plan.Summary.Assets {
		assetKinds[asset.Kind]++
	}
	if assetKinds["image"] < 2 || assetKinds["mermaid"] != 1 {
		t.Fatalf("assets summary incomplete: %+v", plan.Summary.Assets)
	}
	if renderer.count("flowchart") != 1 {
		t.Fatalf("diagram not rendered once: %v", renderer.calls)
	}

	// Confirm writes the prepared HTML and repeated confirmation is idempotent.
	writeTask, err := service.Confirm(plan.ID)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	done := awaitTask(t, service, writeTask.ID)
	if done.State != StateCompleted || done.Result == nil || done.Result.Path != target {
		t.Fatalf("write task: %+v", done)
	}
	info, statErr := os.Stat(target)
	if statErr != nil {
		t.Fatal(statErr)
	}
	firstWrite := info.ModTime()
	repeat, err := service.Confirm(plan.ID)
	if err != nil || repeat.ID != writeTask.ID {
		t.Fatalf("repeat confirm returned different task: %+v, %v", repeat, err)
	}
	again := awaitTask(t, service, repeat.ID)
	if again.State != StateCompleted || again.Result.Path != target {
		t.Fatalf("repeated task: %+v", again)
	}
	info2, _ := os.Stat(target)
	if !info2.ModTime().Equal(firstWrite) {
		t.Fatal("repeated confirmation rewrote the output")
	}
	html := string(outputBytes(t, target))
	for _, forbidden := range []string{"YAML-secret-123", "скрытый комментарий", "секрет.png", "Приватные/Тайна", "javascript:", "example.com/a", "https://example.com", "<script", "секрет-текст"} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("output leaked or kept active content %q", forbidden)
		}
	}
	for _, required := range []string{
		"<table>", "<thead>", "<li>пункт один</li>", `<code class="language-go">`,
		`fmt.Println(&#34;код &lt;b&gt;&#34;)`, "&lt;script&gt;alert(&#39;xss&#39;)&lt;/script&gt;",
		"&lt;b&gt;html&lt;/b&gt;", "Соседняя", "внешний", "Изображение недоступно", "Ссылка недоступна",
		`width="320"`, "Подпись плана", "data:image/png;base64,", `id="раздел-два"`,
		"Content-Security-Policy", "default-src 'none'",
	} {
		if !strings.Contains(html, required) {
			t.Fatalf("output missing %q", required)
		}
	}
	if strings.Count(html, "data:image/png;base64,") < 2 {
		t.Fatalf("embedded images missing: count=%d", strings.Count(html, "data:image/png;base64,"))
	}
	if !strings.Contains(html, `href="#`) {
		t.Fatal("local heading anchor link is not active")
	}
	if strings.Contains(html, `href="http`) || strings.Contains(html, `src="http`) {
		t.Fatal("active external address found in standalone HTML")
	}
	if strings.Contains(html, "file://") || strings.Contains(html, filepath.ToSlash(root)) {
		t.Fatal("output references source files")
	}

	// Direct selection of a private note is refused with the privacy error.
	start, err := service.BeginNoteExport("Приватные/Тайна.md", NoteRequest{Format: FormatPrint})
	if err != nil {
		t.Fatalf("begin private note: %v", err)
	}
	privateTask := awaitTask(t, service, start.ID)
	if privateTask.State != StateFailed || !errors.Is(privateTask.Err, ErrPrivateTarget) {
		t.Fatalf("private note was not refused: %+v", privateTask)
	}
}

func TestPrivacyReviewBlocksExport(t *testing.T) {
	root, profile := t.TempDir(), testutil.TempProfile(t)
	writeFile(t, root, "Личное/тайна.md", "# Тайна\n")
	writeFile(t, root, "Открытая.md", "# Открытая\n")
	addPrivateFolder(t, root, profile, "Личное")
	if err := os.RemoveAll(filepath.Join(root, "Личное")); err != nil {
		t.Fatal(err)
	}
	renderer := newFakeRenderer()
	service := newTestService(t, root, profile, renderer, nil)
	start, err := service.BeginNoteExport("Открытая.md", NoteRequest{Format: FormatPrint})
	if err != nil {
		t.Fatal(err)
	}
	finished := awaitTask(t, service, start.ID)
	if finished.State != StateFailed || !errors.Is(finished.Err, vault.ErrPrivacyReview) {
		t.Fatalf("privacy review did not block export: %+v", finished)
	}
}

func TestRetryReusesAdjacentRenderedImages(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\n![[good.mmd]]\n\n![[bad.mmd]]\n")
	writeFile(t, root, "good.mmd", "flowchart LR\nGOOD-->OK\n")
	writeFile(t, root, "bad.mmd", "flowchart LR\nBAD-->WAIT\n")
	renderer := newFakeRenderer()
	renderer.failOnce["WAIT"] = true
	service := newTestService(t, root, profile, renderer, nil)
	destID := registerFileDest(t, service, filepath.Join(outDir, "retry.html"))
	_, first, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, destID, false)
	if first.State != StateCompleted || first.Plan == nil || first.Plan.CanConfirm || len(first.Plan.Issues) != 1 {
		t.Fatalf("first plan should need review: %+v", first)
	}
	if first.Plan.Issues[0].Status != "pending" || first.Plan.State != PlanNeedsReview {
		t.Fatalf("pending issue state: %+v", first.Plan)
	}
	if _, err := service.Confirm(first.Plan.ID); !errors.Is(err, ErrIssuesPending) {
		t.Fatalf("pending plan confirmed: %v", err)
	}
	if renderer.count("GOOD") != 1 || renderer.count("WAIT") != 1 {
		t.Fatalf("unexpected render calls before retry: %v", renderer.calls)
	}
	retry, err := service.RetryPlan(first.Plan.ID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	retried := awaitTask(t, service, retry.ID)
	if retried.State != StateCompleted || retried.Plan == nil || retried.Plan.ID == first.Plan.ID {
		t.Fatalf("retry result: %+v", retried)
	}
	if !retried.Plan.CanConfirm || len(retried.Plan.Issues) != 0 {
		t.Fatalf("retry did not resolve issue: %+v", retried.Plan)
	}
	if renderer.count("GOOD") != 1 {
		t.Fatalf("adjacent successful diagram was re-rendered: %v", renderer.calls)
	}
	if renderer.count("WAIT") != 2 {
		t.Fatalf("failed diagram was not retried once: %v", renderer.calls)
	}
	if _, err := service.Confirm(first.Plan.ID); !errors.Is(err, ErrPlanUnavailable) {
		t.Fatalf("old plan after retry was still confirmable: %v", err)
	}
	task, err := service.Confirm(retried.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitTask(t, service, task.ID)
	if done.State != StateCompleted {
		t.Fatalf("confirm retried plan: %+v", done)
	}
}

func TestSkipRequiresNewPlanAndKeepsOtherIllustrations(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\n![[good.mmd]]\n\n![[bad.mmd]]\n\n![[missing.png]]\n")
	writeFile(t, root, "good.mmd", "flowchart LR\nGOOD-->OK\n")
	writeFile(t, root, "bad.mmd", "flowchart LR\nBAD-->FAIL\n")
	renderer := newFakeRenderer()
	renderer.fail["FAIL"] = true
	service := newTestService(t, root, profile, renderer, nil)
	target := filepath.Join(outDir, "skip.html")
	destID := registerFileDest(t, service, target)
	_, first, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, destID, false)
	if first.Plan == nil || len(first.Plan.Issues) != 2 || first.Plan.CanConfirm {
		t.Fatalf("expected two pending issues: %+v", first)
	}
	ids := []string{first.Plan.Issues[0].ID, first.Plan.Issues[1].ID}
	beforeCalls := len(renderer.calls)
	skipped, err := service.SkipIssues(first.Plan.ID, ids)
	if err != nil {
		t.Fatalf("skip issues: %v", err)
	}
	if skipped.ID == first.Plan.ID || !skipped.CanConfirm || skipped.State != PlanReady {
		t.Fatalf("skip should create a new confirmable plan: %+v", skipped)
	}
	for _, issue := range skipped.Issues {
		if issue.Status != "skipped" {
			t.Fatalf("issue not skipped: %+v", issue)
		}
	}
	if len(renderer.calls) != beforeCalls {
		t.Fatal("skipping re-rendered illustrations")
	}
	if _, err := service.Confirm(first.Plan.ID); !errors.Is(err, ErrPlanUnavailable) {
		t.Fatalf("old plan still confirmable after skip: %v", err)
	}
	task, err := service.Confirm(skipped.ID)
	if err != nil {
		t.Fatalf("confirm skipped plan: %v", err)
	}
	done := awaitTask(t, service, task.ID)
	if done.State != StateCompleted {
		t.Fatalf("skipped write: %+v", done)
	}
	html := string(outputBytes(t, target))
	if !strings.Contains(html, "Схема недоступна") || !strings.Contains(html, "Изображение недоступно") {
		t.Fatalf("skipped illustrations missing neutral marks: %s", html)
	}
	if strings.Count(html, "data:image/png;base64,") != 1 {
		t.Fatalf("neighbouring illustration was not preserved: %d", strings.Count(html, "data:image/png;base64,"))
	}
}

func TestPlanInvalidationOnSourceResourcePrivacyRendererAndCandidates(t *testing.T) {
	setup := func(t *testing.T) (string, string, *fakeRenderer, *Service, DestinationView, string) {
		root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
		writeFile(t, root, "Doc.md", "# Doc\n\nАбзац.\n\n![img](pic.png)\n\n[[other]]\n")
		writeFile(t, root, "other.md", "# Other\n")
		writeBytes(t, root, "pic.png", makePNG(t, 3, 3, color.RGBA{10, 20, 30, 255}))
		renderer := newFakeRenderer()
		service := newTestService(t, root, profile, renderer, nil)
		id, view, err := service.RegisterFileDestination(filepath.Join(outDir, "out.html"))
		if err != nil {
			t.Fatal(err)
		}
		_, finished, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, id, false)
		if finished.State != StateCompleted || finished.Plan == nil {
			t.Fatalf("prepare: %+v", finished)
		}
		return root, profile, renderer, service, view, finished.Plan.ID
	}

	t.Run("source note changed", func(t *testing.T) {
		root, _, _, service, view, planID := setup(t)
		writeFile(t, root, "Doc.md", "# Doc\n\nИзменено.\n")
		if _, err := service.Confirm(planID); !errors.Is(err, ErrPlanStale) {
			t.Fatalf("source change not invalidated: %v", err)
		}
		if _, err := os.Stat(view.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stale plan produced output: %v", err)
		}
	})
	t.Run("resource changed", func(t *testing.T) {
		root, _, _, service, view, planID := setup(t)
		writeBytes(t, root, "pic.png", makePNG(t, 4, 3, color.RGBA{90, 20, 30, 255}))
		if _, err := service.Confirm(planID); !errors.Is(err, ErrPlanStale) {
			t.Fatalf("resource change not invalidated: %v", err)
		}
		if _, err := os.Stat(view.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stale plan produced output: %v", err)
		}
	})
	t.Run("privacy folder added", func(t *testing.T) {
		root, profile, _, service, _, planID := setup(t)
		writeFile(t, root, "Личное/x.md", "# X\n")
		addPrivateFolder(t, root, profile, "Личное")
		if _, err := service.Confirm(planID); !errors.Is(err, ErrPlanStale) {
			t.Fatalf("privacy change not invalidated: %v", err)
		}
	})
	t.Run("renderer settings changed", func(t *testing.T) {
		_, _, renderer, service, _, planID := setup(t)
		renderer.setIdentity("fake-renderer-v2")
		if _, err := service.Confirm(planID); !errors.Is(err, ErrPlanStale) {
			t.Fatalf("renderer change not invalidated: %v", err)
		}
	})
	t.Run("target candidates changed", func(t *testing.T) {
		root, _, _, service, _, planID := setup(t)
		writeFile(t, root, "sub/other.md", "# Other two\n")
		if _, err := service.Confirm(planID); !errors.Is(err, ErrPlanStale) {
			t.Fatalf("candidate change not invalidated: %v", err)
		}
	})
	t.Run("plan expires", func(t *testing.T) {
		root, profile, renderer, _, _, _ := setup(t)
		now := time.Now()
		service := newTestService(t, root, profile, renderer, func(opts *Options) {
			opts.Now = func() time.Time { return now }
			opts.PlanTTL = time.Minute
		})
		id, _, err := service.RegisterFileDestination(filepath.Join(t.TempDir(), "expired.html"))
		if err != nil {
			t.Fatal(err)
		}
		_, finished, _ := prepareNote(t, service, root, profile, "Doc.html", FormatHTML, id, false)
		if finished.Plan != nil {
			t.Fatalf("unexpected plan for missing file: %+v", finished)
		}
		_, finished, _ = prepareNote(t, service, root, profile, "Doc.md", FormatHTML, id, false)
		if finished.Plan == nil {
			t.Fatalf("prepare: %+v", finished)
		}
		now = now.Add(2 * time.Minute)
		if _, err := service.Confirm(finished.Plan.ID); !errors.Is(err, ErrPlanUnavailable) {
			t.Fatalf("expired plan accepted: %v", err)
		}
	})
}
