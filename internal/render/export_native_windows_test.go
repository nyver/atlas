package render

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"
)

func nativeExportHTML() string {
	img := image.NewRGBA(image.Rect(0, 0, 16, 10))
	img.SetRGBA(0, 0, color.RGBA{40, 120, 200, 255})
	var imageData bytes.Buffer
	_ = png.Encode(&imageData, img)
	var body strings.Builder
	body.WriteString("<!doctype html><html lang=\"ru\"><head><meta charset=\"utf-8\"><title>Проверка PDF</title><style>")
	body.WriteString(`@page { size: A4; margin: 14mm; } body { font-family: "Segoe UI", sans-serif; } img { max-width: 100%; height: auto; } table { border-collapse: collapse; width: 100%; } td, th { border: 1px solid #888; padding: 4px; } pre { white-space: pre-wrap; }`)
	body.WriteString("</style></head><body><h1>Первая страница с кириллицей</h1><p>Начальная строка документа.</p>")
	body.WriteString(`<img src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(imageData.Bytes()) + `" alt="Схема">`)
	body.WriteString(`<table><thead><tr><th>Колонка</th><th>Значение</th></tr></thead><tbody>`)
	for index := 0; index < 120; index++ {
		body.WriteString("<tr><td>Строка таблицы " + strings.Repeat("широкое значение ", 3) + "</td><td>" + strings.Repeat("текст ", 12) + "</td></tr>")
	}
	body.WriteString("</tbody></table><pre><code>")
	for index := 0; index < 80; index++ {
		body.WriteString("const строка = \"длинный блок кода для проверки переноса\";\n")
	}
	body.WriteString("</code></pre><h2>Последняя строка документа</h2><p>Финальный абзац для последней страницы.</p></body></html>")
	return body.String()
}

func TestNativeExportWorkerMultipagePDF(t *testing.T) {
	exe := os.Getenv("ATLAS_TEST_NATIVE_RENDER")
	if exe == "" {
		t.Skip("requires path to compiled Atlas with WebView2 and export worker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	reply, err := callExportWorkerFrom(ctx, exe, "pdf", []byte(nativeExportHTML()))
	if err != nil {
		t.Fatalf("native export worker: %v", err)
	}
	if reply.Code != "" {
		t.Fatalf("native export worker code: %s", reply.Code)
	}
	pdf, err := base64.StdEncoding.DecodeString(reply.PDF)
	if err != nil || len(pdf) < 5 || string(pdf[:5]) != "%PDF-" {
		t.Fatalf("invalid PDF reply: %v", err)
	}
	openPage := func(page int) (Picture, int, error) {
		payload, err := buildPDFPayload(pdf, page)
		if err != nil {
			return Picture{}, 0, err
		}
		reply, err := callBrowserFrom(ctx, exe, browserRequest{"atlas-pdf", "pdf", string(payload), "default", 1})
		if err != nil {
			return Picture{}, 0, err
		}
		return decodePDFReply(reply)
	}
	first, pages, err := openPage(1)
	if err != nil || pages < 2 || first.Width < 1 {
		t.Fatalf("reopen first PDF page: pages=%d, width=%d, err=%v", pages, first.Width, err)
	}
	last, lastPages, err := openPage(pages)
	if err != nil || lastPages != pages || last.Width < 1 || last.Height < 1 {
		t.Fatalf("reopen last PDF page %d/%d: %v", pages, lastPages, err)
	}
}
