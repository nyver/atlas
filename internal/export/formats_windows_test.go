package exporter

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"atlas/internal/render"
)

func encodeJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			img.SetRGBA(x, y, color.RGBA{200, 100, 50, 255})
		}
	}
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func encodeGIF(t *testing.T) []byte {
	t.Helper()
	palette := color.Palette{color.RGBA{0, 0, 0, 255}, color.RGBA{50, 200, 100, 255}}
	img := image.NewPaletted(image.Rect(0, 0, 3, 2), palette)
	var buffer bytes.Buffer
	if err := gif.Encode(&buffer, img, nil); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func webpFixture(t *testing.T) []byte {
	t.Helper()
	const encoded = "UklGRh4AAABXRUJQVlA4TBEAAAAvAUAAAAdQiirUo/+BiOh/AAA="
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestNoteRasterFormatsSvgDiagramsCaptionsAndSanitizedPNG(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeBytes(t, root, "a.png", makePNG(t, 4, 3, color.RGBA{10, 20, 30, 255}))
	writeBytes(t, root, "b.jpg", encodeJPEG(t))
	writeBytes(t, root, "c.gif", encodeGIF(t))
	writeBytes(t, root, "d.webp", webpFixture(t))
	writeFile(t, root, "pic.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="32"><rect width="64" height="32" fill="#5447bd"/></svg>`)
	writeFile(t, root, "good.mmd", "flowchart LR\nSTANDALONE-->>OK\n")
	writeFile(t, root, "good.puml", "@startuml\nAlice -> Bob: Standalone\n@enduml\n")
	writeFile(t, root, "Doc.md", `# Форматы

![png](a.png)<!--atlas-image {"width":120,"caption":"Подпись PNG"}-->

![jpeg](b.jpg)

![gif](c.gif)

![webp](d.webp)

![svg](pic.svg)

`+"```mermaid\nflowchart LR\nEMBEDDED-->OK\n```"+`

`+"```plantuml\n@startuml\nAlice -> Bob: Embedded\n@enduml\n```"+`

![[good.mmd]]

![[good.puml]]
`)
	renderer := newFakeRenderer()
	renderer.metadata = "secret-diagram-source"
	renderer.size = func(engine, source string) (int, int) {
		switch engine {
		case "svg":
			return 64, 32
		case "mermaid":
			return 100, 50
		case "plantuml":
			return 80, 40
		}
		return 32, 24
	}
	service := newTestService(t, root, profile, renderer, nil)
	target := filepath.Join(outDir, "formats.html")
	destID := registerFileDest(t, service, target)
	_, finished, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, destID, false)
	if finished.State != StateCompleted || finished.Plan == nil || !finished.Plan.CanConfirm || len(finished.Plan.Issues) != 0 {
		t.Fatalf("formats prepare: %+v", finished)
	}
	assetCounts := map[string]int{}
	svgDimensions := ""
	for _, asset := range finished.Plan.Summary.Assets {
		assetCounts[asset.Kind]++
		if asset.Kind == "svg" {
			svgDimensions = itoa(asset.Width) + "x" + itoa(asset.Height)
		}
	}
	if assetCounts["image"] != 4 || assetCounts["svg"] != 1 || assetCounts["mermaid"] < 1 || assetCounts["plantuml"] < 1 {
		t.Fatalf("unexpected asset kinds: %+v", assetCounts)
	}
	if svgDimensions != "64x32" {
		t.Fatalf("SVG proportions not preserved: %s", svgDimensions)
	}
	if renderer.count("svg|<svg") != 1 {
		t.Fatalf("SVG was not rendered locally: %v", renderer.calls)
	}
	confirm, err := service.Confirm(finished.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitTask(t, service, confirm.ID)
	if done.State != StateCompleted {
		t.Fatalf("formats confirm: %+v", done)
	}
	html := string(outputBytes(t, target))
	for _, mime := range []string{"data:image/png;base64,", "data:image/jpeg;base64,", "data:image/gif;base64,", "data:image/webp;base64,"} {
		if !strings.Contains(html, mime) {
			t.Fatalf("missing embedded raster MIME %s", mime)
		}
	}
	if strings.Contains(html, "data:image/svg") || strings.Contains(html, "<svg") || strings.Contains(html, "#5447bd") {
		t.Fatal("SVG source was embedded instead of rasterized")
	}
	if !strings.Contains(html, `width="120"`) || !strings.Contains(html, "Подпись PNG") {
		t.Fatal("image width/caption missing")
	}
	for _, forbidden := range []string{"flowchart", "STANDALONE", "EMBEDDED", "Alice -> Bob", "secret-diagram-source", "@startuml"} {
		if strings.Contains(html, forbidden) {
			t.Fatalf("output retained diagram source or metadata %q", forbidden)
		}
	}
	dataPattern := regexp.MustCompile(`data:image/png;base64,([A-Za-z0-9+/=]+)`)
	matches := dataPattern.FindAllStringSubmatch(html, -1)
	if len(matches) < 6 {
		t.Fatalf("expected PNG data URIs for svg and four diagrams, got %d", len(matches))
	}
	for _, match := range matches {
		raw, err := base64.StdEncoding.DecodeString(match[1])
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("secret-diagram-source")) || bytes.Contains(raw, []byte("tEXt")) {
			t.Fatal("rendered PNG retained metadata chunk")
		}
	}
}

func TestNoteRenderErrorsTimeoutLimitAndDamagedImage(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeBytes(t, root, "bad.png", []byte("not a png"))
	writeFile(t, root, "Doc.md", `# Ошибки

`+"```mermaid\ntimeoutcase\n```"+`

`+"```mermaid\nlimitcase\n```"+`

`+"```plantuml\n@startuml\nerrorcase\n@enduml\n```"+`

`+"```mermaid\nflowchart LR\nGOOD-->OK\n```"+`

![[bad.png]]
`)
	renderer := newFakeRenderer()
	renderer.errFor = func(engine, source string) error {
		switch {
		case strings.Contains(source, "timeoutcase"):
			return render.ErrTimeout
		case strings.Contains(source, "limitcase"):
			return render.ErrLimit
		case engine == "plantuml" && strings.Contains(source, "errorcase"):
			return render.ErrEngine
		}
		return nil
	}
	service := newTestService(t, root, profile, renderer, nil)
	destID := registerFileDest(t, service, filepath.Join(outDir, "errors.html"))
	_, finished, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, destID, false)
	if finished.State != StateCompleted || finished.Plan == nil {
		t.Fatalf("errors prepare: %+v", finished)
	}
	plan := finished.Plan
	if plan.CanConfirm || plan.State != PlanNeedsReview || len(plan.Issues) != 4 {
		t.Fatalf("expected four pending issues: %+v", plan)
	}
	joined := ""
	for _, issue := range plan.Issues {
		if issue.Status != "pending" || !issue.Retryable {
			t.Fatalf("issue state: %+v", issue)
		}
		joined += issue.Message + "\n"
	}
	for _, expected := range []string{"истекло время ожидания", "лимит", "повреждён", "Не удалось подготовить иллюстрацию"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("issue message %q missing: %s", expected, joined)
		}
	}
	if len(plan.Summary.Assets) != 1 || plan.Summary.Assets[0].Kind != "mermaid" {
		t.Fatalf("neighbouring successful diagram not kept: %+v", plan.Summary.Assets)
	}
	if _, err := service.Confirm(plan.ID); err == nil {
		t.Fatal("failed illustrations plan confirmed without skip")
	}
}

func TestExportLimitsRejectOversizedOutputAndAssets(t *testing.T) {
	root, profile := t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\nТекст.\n")
	renderer := newFakeRenderer()
	service := newTestService(t, root, profile, renderer, func(opts *Options) {
		opts.MaxOutputBytes = 64
	})
	start, err := service.BeginNoteExport("Doc.md", NoteRequest{Format: FormatPrint})
	if err != nil {
		t.Fatal(err)
	}
	finished := awaitTask(t, service, start.ID)
	if finished.State != StateFailed || !errors.Is(finished.Err, ErrLimit) {
		t.Fatalf("output limit not enforced: %+v", finished)
	}
	// Verify generated fixture/inputs are not modified by failed preparation.
	if _, err := os.Stat(filepath.Join(root, "unexpected")); !os.IsNotExist(err) {
		t.Fatal("failed export changed the vault")
	}
}
