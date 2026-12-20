package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func nativeTestPDF(pages int, encrypt, active bool, scriptURL string) []byte {
	objects := make([]string, 0, pages+4)
	add := func(value string) int {
		objects = append(objects, value)
		return len(objects)
	}
	catalog := add("")
	tree := add("")
	font := add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	pageIDs := make([]int, pages)
	for index := range pageIDs {
		pageIDs[index] = add("")
	}
	annotation := 0
	if active {
		annotation = add("<< /Type /Annot /Subtype /Link /Rect [0 0 200 200] /A << /S /URI /URI (" + scriptURL + ") >> >>")
	}
	for index, id := range pageIDs {
		content := fmt.Sprintf("BT /F1 24 Tf 20 100 Td (Page %d) Tj ET", index+1)
		stream := add(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
		suffix := ""
		if annotation > 0 {
			suffix = fmt.Sprintf(" /Annots [%d 0 R]", annotation)
		}
		actions := ""
		if active {
			actions = fmt.Sprintf(" /AA << /O << /S /JavaScript /JS (fetch('%s'); this.print()) >> >>", scriptURL)
		}
		objects[id-1] = fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R%s%s >>",
			tree, font, stream, suffix, actions)
	}
	openAction := ""
	if active {
		openAction = fmt.Sprintf(" /OpenAction << /S /JavaScript /JS (fetch('%s'); app.launchURL('%s')) >>", scriptURL, scriptURL)
	}
	objects[catalog-1] = fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R%s >>", tree, openAction)
	kids := ""
	for _, id := range pageIDs {
		kids += fmt.Sprintf("%d 0 R ", id)
	}
	objects[tree-1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, pages)
	var output bytes.Buffer
	output.WriteString("%PDF-1.4\n")
	offsets := make([]int, 0, len(objects)+1)
	offsets = append(offsets, 0)
	for index, object := range objects {
		offsets = append(offsets, output.Len())
		fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xref := output.Len()
	fmt.Fprintf(&output, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for index := 1; index <= len(objects); index++ {
		fmt.Fprintf(&output, "%010d 00000 n \n", offsets[index])
	}
	encryption := ""
	if encrypt {
		encryption = ` /Encrypt << /Filter /Standard /V 1 /R 2 /O <` + string(bytes.Repeat([]byte("11"), 32)) +
			`> /U <` + string(bytes.Repeat([]byte("22"), 32)) + `> /P -1 >> /ID [<` +
			string(bytes.Repeat([]byte("33"), 16)) + `><` + string(bytes.Repeat([]byte("44"), 16)) + `>]`
	}
	fmt.Fprintf(&output, "trailer\n<< /Size %d /Root %d 0 R%s >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, catalog, encryption, xref)
	return output.Bytes()
}

func TestWebView2Worker(t *testing.T) {
	exe := os.Getenv("ATLAS_TEST_NATIVE_RENDER")
	if exe == "" {
		t.Skip("requires path to compiled Atlas with WebView2 render assets")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer server.Close()
	get := func(engine, source string) (Picture, error) {
		callCtx, stop := context.WithTimeout(ctx, Timeout)
		defer stop()
		reply, err := callBrowserFrom(callCtx, exe, browserRequest{"render", engine, source, "default", 1})
		if err != nil {
			return Picture{}, err
		}
		return decodeBrowserReply(reply, source)
	}
	if reply, err := callBrowserFrom(ctx, exe, browserRequest{"probe", "probe", server.URL, "default", 1}); err != nil || reply.Code != "isolated" {
		t.Fatalf("Isolation probe failed: %v, %q", err, reply.Code)
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="32"><image href="` + server.URL + `"/><rect width="64" height="32" fill="#5447bd"/></svg>`
	assertSVG := func() {
		if png, err := get("svg", svg); err != nil || png.Width != 64 || png.Height != 32 {
			t.Fatalf("SVG render: %v, %d×%d", err, png.Width, png.Height)
		}
	}
	assertSVG()
	if png, err := get("mermaid", "flowchart LR\n A[Начало] --> B[Конец]"); err != nil || png.Width == 0 {
		t.Fatalf("Mermaid render: %v", err)
	}
	sequence := "sequenceDiagram\n participant A as Учёт\n participant D as БД учёта\n participant R as Отправитель\n participant B as Брокер\n participant H as История\n A->>D: Запись события\n R->>D: Прочитать событие\n R->>B: Передать снимок\n B-->>R: Подтвердить приём\n B->>H: Доставить снимок\n H-->>B: Подтвердить фиксацию"
	if png, err := get("mermaid", sequence); err != nil || png.Width == 0 || png.Height == 0 {
		t.Fatalf("Mermaid sequence render: %v", err)
	}
	if _, err := get("svg", `<svg xmlns="http://www.w3.org/2000/svg" width="20000" height="20000"/>`); !errors.Is(err, ErrLimit) {
		t.Fatalf("Oversized SVG: %v", err)
	}
	renderPDF := func(data []byte, page int) (Picture, int, error) {
		payload, err := buildPDFPayload(data, page)
		if err != nil {
			return Picture{}, 0, err
		}
		reply, err := callBrowserFrom(ctx, exe, browserRequest{"pdf", "pdf", string(payload), "default", 1})
		if err != nil {
			return Picture{}, 0, err
		}
		return decodePDFReply(reply)
	}
	twoPages := nativeTestPDF(2, false, false, "")
	if picture, pages, err := renderPDF(twoPages, 2); err != nil || pages != 2 || picture.Width < 1 || picture.Height < 1 {
		t.Fatalf("PDF page render: %v, pages=%d, %dx%d", err, pages, picture.Width, picture.Height)
	}
	if _, pages, err := renderPDF(twoPages, 99); !errors.Is(err, ErrPage) || pages != 2 {
		t.Fatalf("PDF out-of-range page: %v, pages=%d", err, pages)
	}
	if _, _, err := renderPDF([]byte("not a pdf"), 1); !errors.Is(err, ErrFormat) {
		t.Fatalf("Corrupt PDF: %v", err)
	}
	if _, _, err := renderPDF(nativeTestPDF(1, true, false, ""), 1); !errors.Is(err, ErrPassword) {
		t.Fatalf("Password PDF: %v", err)
	}
	huge := bytes.Replace(nativeTestPDF(1, false, false, ""),
		[]byte("/MediaBox [0 0 200 200]"), []byte("/MediaBox [0 0 10000 10000]"), 1)
	if _, _, err := renderPDF(huge, 1); !errors.Is(err, ErrLimit) {
		t.Fatalf("Oversized PDF page: %v", err)
	}
	if picture, pages, err := renderPDF(nativeTestPDF(1, false, true, server.URL+"/steal"), 1); err != nil || pages != 1 || picture.Width < 1 {
		t.Fatalf("Active PDF: %v, pages=%d", err, pages)
	}
	if requests.Load() != 0 {
		t.Fatalf("Active PDF made %d network requests", requests.Load())
	}
	wait, stop := context.WithTimeout(ctx, 4*time.Second)
	_, err := callBrowserFrom(wait, exe, browserRequest{"wait", "wait", "", "default", 1})
	stop()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Expected stalled worker to stop: %v", err)
	}
	assertSVG()
	if requests.Load() != 0 {
		t.Fatalf("Preview made %d network requests", requests.Load())
	}
}
