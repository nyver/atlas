//go:build atlas_native_test && production

package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/index"
	"atlas/internal/testutil"
	"atlas/tests/fixtures/load"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winoptions "github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

type NativeKnowledgeAudit struct {
	root     string
	before   map[string][32]byte
	finished chan string
	t        *testing.T
}

func knowledgeHashes(root string) (map[string][32]byte, error) {
	result := make(map[string][32]byte)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		result[path] = sha256.Sum256(raw)
		return nil
	})
	return result, err
}

func (audit *NativeKnowledgeAudit) VerifyFiles() error {
	after, err := knowledgeHashes(audit.root)
	if err != nil {
		return err
	}
	if !maps.Equal(audit.before, after) {
		return errors.New("source files changed during read-only navigation")
	}
	return nil
}

func (audit *NativeKnowledgeAudit) RemoveTarget() error {
	return os.Remove(filepath.Join(audit.root, "B", "Entry.md"))
}

func (audit *NativeKnowledgeAudit) Record(name string, millis float64, bytes int) {
	audit.t.Logf("%s: %.1f ms, %d bytes", name, millis, bytes)
}

func (audit *NativeKnowledgeAudit) Finish(failure string) {
	select {
	case audit.finished <- failure:
	default:
	}
}

func TestKnowledgeOverviewWebView(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	for name, content := range map[string]string{
		"A/Entry.md":    "---\ntags: [Overview, '#overview']\n---\n# Entry\n## Section\n## Section\n[[B/Entry#Section]]\n[Outside](https://example.test)\n",
		"B/Entry.md":    "---\ntags: [overview]\n---\n# Entry\n## Section\n[[A/Entry]]\n",
		"A/Isolated.md": "# Isolated\n",
		"C/Mention.md":  "# Mention\n\nEntry упомянут без ссылки.\n",
	} {
		filename := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := knowledgeHashes(root)
	if err != nil {
		t.Fatal(err)
	}
	corpus := filepath.Join(t.TempDir(), "corpus")
	if _, err := load.Generate(t.Context(), corpus); err != nil {
		t.Fatal(err)
	}
	for i := range 500 {
		filename := filepath.Join(corpus, "Заметки", fmt.Sprintf("%03d", i/100), fmt.Sprintf("%05d.md", i))
		raw, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		header := fmt.Sprintf("---\ntags: [benchmark, tag%03d]\n---\n", i%87)
		if err := os.WriteFile(filename, append([]byte(header), raw...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	frontend, err := filepath.Abs("../../frontend/dist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(frontend, "index.html")); err != nil {
		t.Fatal("build the frontend before the native test")
	}
	driver, err := os.ReadFile(filepath.Join("testdata", "knowledge-native.js"))
	if err != nil {
		t.Fatal(err)
	}
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	picker := &assistantTestPicker{testDialogs: testDialogs{directory: root}, next: corpus}
	a := New(ctx, home, picker, true)
	defer Shutdown(a)
	var external atomic.Int64
	a.assistantTransport = modelTransportFunc(func(*http.Request) (*http.Response, error) {
		external.Add(1)
		return nil, errors.New("unexpected model request")
	})
	audit := &NativeKnowledgeAudit{root: root, before: before, finished: make(chan string, 1), t: t}
	finished := make(chan string, 1)
	var once sync.Once
	err = wails.Run(&options.App{
		Title: "Атлас · Граф и теги", Width: 1400, Height: 920,
		AssetServer: &assetserver.Options{Assets: os.DirFS(frontend)},
		Bind:        []interface{}{a, audit},
		Windows:     &winoptions.Options{WebviewUserDataPath: filepath.Join(home, "webview")},
		OnStartup: func(wailsContext context.Context) {
			SetIndexPublisher(a, func(event index.Event) { runtime.EventsEmit(wailsContext, event.Topic, event) })
			go func() {
				select {
				case failure := <-audit.finished:
					finished <- failure
				case <-ctx.Done():
					finished <- ctx.Err().Error()
				}
				runtime.Quit(wailsContext)
			}()
		},
		OnDomReady: func(wailsContext context.Context) {
			once.Do(func() { runtime.WindowExecJS(wailsContext, string(driver)) })
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case failure := <-finished:
		if failure != "" {
			t.Fatal(failure)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if external.Load() != 0 {
		t.Fatalf("unexpected external requests: %d", external.Load())
	}
}
