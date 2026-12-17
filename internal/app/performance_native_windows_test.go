//go:build atlas_native_test && production

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"runtime/pprof"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/index"
	"atlas/internal/render"
	"atlas/tests/fixtures/load"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winoptions "github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

type PerformanceSample struct {
	Operation string  `json:"operation"`
	Millis    float64 `json:"ms"`
	Error     string  `json:"error,omitempty"`
	Warmup    bool    `json:"warmup"`
}

type performanceResult struct {
	Samples  []PerformanceSample `json:"samples"`
	External int                 `json:"external"`
	Error    string              `json:"error,omitempty"`
}

type PerformanceAudit struct {
	done     chan performanceResult
	start    time.Time
	coldOnly bool
	progress *os.File
	mu       sync.Mutex
	samples  []PerformanceSample
}

func (a *PerformanceAudit) StartupMillis() float64 {
	return float64(time.Since(a.start)) / float64(time.Millisecond)
}
func (a *PerformanceAudit) ColdOnly() bool { return a.coldOnly }
func (a *PerformanceAudit) Record(sample PerformanceSample) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.samples = append(a.samples, sample)
	return json.NewEncoder(a.progress).Encode(sample)
}

func (a *PerformanceAudit) Finish(external int, failure string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	select {
	case a.done <- performanceResult{Samples: slices.Clone(a.samples), External: external, Error: failure}:
	default:
	}
}

func TestA8WebViewPerformance(t *testing.T) {
	output := os.Getenv("ATLAS_A8_REPORT")
	if output == "" {
		t.Skip("set ATLAS_A8_REPORT to collect native timings")
	}
	parent := t.TempDir()
	root := filepath.Join(parent, "corpus")
	manifest, err := load.Generate(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	driver, err := os.ReadFile(filepath.Join("testdata", "performance-native.js"))
	if err != nil {
		t.Fatal(err)
	}
	frontend, err := filepath.Abs("../../frontend/dist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(frontend, "index.html")); err != nil {
		t.Fatal(err)
	}

	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	var assistantRequests atomic.Int64
	home := filepath.Join(parent, "local")
	a := New(ctx, home, &testDialogs{directory: root}, true)
	defer Shutdown(a)
	a.assistantTransport = modelTransportFunc(func(*http.Request) (*http.Response, error) {
		assistantRequests.Add(1)
		return nil, errors.New("unexpected model request")
	})
	cpu, err := os.Create(output + ".cpu.pprof")
	if err != nil {
		t.Fatal(err)
	}
	if err := pprof.StartCPUProfile(cpu); err != nil {
		_ = cpu.Close()
		t.Fatal(err)
	}
	defer func() {
		pprof.StopCPUProfile()
		if err := cpu.Close(); err != nil {
			t.Error(err)
		}
	}()
	progress, err := os.Create(output + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := progress.Close(); err != nil {
			t.Error(err)
		}
	}()
	audit := &PerformanceAudit{done: make(chan performanceResult, 1), start: time.Now(),
		coldOnly: os.Getenv("ATLAS_A8_COLD_ONLY") == "1", progress: progress}
	result := make(chan performanceResult, 1)
	var once sync.Once
	err = wails.Run(&options.App{
		Title: "Атлас · Замеры A8", Width: 1440, Height: 940,
		AssetServer: &assetserver.Options{Assets: os.DirFS(frontend)},
		Bind:        []interface{}{a, audit},
		Windows:     &winoptions.Options{WebviewUserDataPath: filepath.Join(home, "webview")},
		OnStartup: func(wailsContext context.Context) {
			SetIndexPublisher(a, func(event index.Event) { runtime.EventsEmit(wailsContext, event.Topic, event) })
			go func() {
				select {
				case finished := <-audit.done:
					result <- finished
				case <-ctx.Done():
					audit.mu.Lock()
					result <- performanceResult{Samples: slices.Clone(audit.samples), Error: ctx.Err().Error()}
					audit.mu.Unlock()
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
	var measured performanceResult
	select {
	case measured = <-result:
	default:
		t.Fatal("performance window closed before the run finished")
	}
	summary := map[string]any{}
	for _, name := range []string{"tree", "index", "open", "search", "save", "context"} {
		var values []float64
		errors := 0
		for _, sample := range measured.Samples {
			if sample.Operation != name {
				continue
			}
			if sample.Error != "" {
				errors++
			}
			if !sample.Warmup && sample.Error == "" {
				values = append(values, sample.Millis)
			}
		}
		slices.Sort(values)
		if len(values) != 0 {
			n := len(values)
			summary[name] = map[string]any{"count": n, "median": (values[(n-1)/2] + values[n/2]) / 2,
				"p95": values[(95*n+99)/100-1], "max": values[n-1], "errors": errors}
		} else if errors != 0 {
			summary[name] = map[string]any{"count": 0, "errors": errors}
		}
	}
	browserVersion, _ := render.BrowserVersion("svg")
	payload, err := json.MarshalIndent(map[string]any{
		"seed": load.Seed, "manifestSHA256": manifest, "logicalProcessors": goruntime.NumCPU(),
		"os": fmt.Sprint(windows.RtlGetVersion().BuildNumber), "go": goruntime.Version(), "webview2": browserVersion,
		"results": measured, "summary": summary, "assistantHTTP": assistantRequests.Load(),
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, payload, 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s", payload[:min(len(payload), 350)])
	if measured.Error != "" || measured.External != 0 || assistantRequests.Load() != 0 {
		t.Fatalf("native performance run failed: %s (%d external resources, %d model requests)", measured.Error, measured.External, assistantRequests.Load())
	}
}
