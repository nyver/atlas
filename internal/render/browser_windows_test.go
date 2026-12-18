package render

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestWebView2Worker(t *testing.T) {
	exe := os.Getenv("ATLAS_TEST_NATIVE_RENDER")
	if exe == "" {
		t.Skip("requires path to compiled Atlas with WebView2 render assets")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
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
