package app

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/render"
	"atlas/internal/testutil"
	"github.com/google/uuid"
)

func TestPreviewDoesNotBlockFacadeAndStopsOnSessionSwitch(t *testing.T) {
	picker := &testDialogs{directory: fixture(t)}
	a := New(t.Context(), testutil.TempProfile(t), picker, false)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	started, finished := make(chan struct{}), make(chan Result[render.Picture], 1)
	go func() {
		finished <- a.runPreview(ref, "job", "mermaid", func(ctx context.Context) (render.Picture, error) {
			close(started)
			<-ctx.Done()
			return render.Picture{}, nil
		})
	}()
	<-started
	switchDone := make(chan Result[OpenResponse], 1)
	go func() {
		a.ReadFile(FileRequest{ref, opened.InitialFileID})
		switchDone <- a.OpenRecent(RecentRequest{VaultID: opened.VaultID})
	}()
	select {
	case replacement := <-switchDone:
		if !replacement.OK || replacement.Value.Session.SessionID == ref.SessionID {
			t.Fatalf("Could not change active session: %+v", replacement)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Active render prevented switching sessions")
	}
	if r := <-finished; r.OK || r.Error.Code != "SESSION_CLOSED" {
		t.Fatalf("Previous session returned preview: %+v", r)
	}
}

func TestRenderRequestValidatesSessionFileRevisionAndLimits(t *testing.T) {
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: fixture(t)}, false)
	t.Cleanup(func() { Shutdown(a) })
	s := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{s.SessionID}
	doc := require(t, a.ReadFile(FileRequest{ref, s.InitialFileID}))
	base := PreviewRequest{FileRequest: FileRequest{ref, doc.FileID}, JobID: uuid.NewString(), Engine: "mermaid",
		Source: "flowchart LR\nA-->B", FirstLine: 3, Revision: doc.Revision, Theme: "default", Scale: 1}
	for _, scenario := range []struct {
		code string
		edit func(*PreviewRequest)
	}{
		{"SESSION_CLOSED", func(req *PreviewRequest) { req.SessionID = uuid.NewString() }},
		{"FILE_MISSING", func(req *PreviewRequest) { req.FileID = uuid.NewString() }},
		{"INVALID_OPERATION", func(req *PreviewRequest) { req.FileID = "other" }},
		{"INVALID_OPERATION", func(req *PreviewRequest) { req.SourceHash = "incorrect" }},
		{"REVISION_CONFLICT", func(req *PreviewRequest) { req.Revision = "old" }},
		{"LIMIT", func(req *PreviewRequest) { req.Source = strings.Repeat("a", render.MaxSource+1) }},
	} {
		request := base
		scenario.edit(&request)
		if response := a.RenderDiagram(request); response.OK || response.Error.Code != scenario.code {
			t.Fatalf("Expected %s, got %+v", scenario.code, response.Error)
		}
	}
}

func TestRenderSnippetValidatesRequest(t *testing.T) {
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: fixture(t)}, false)
	t.Cleanup(func() { Shutdown(a) })
	s := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{s.SessionID}
	base := SnippetRequest{SessionRef: ref, JobID: uuid.NewString(), Engine: "mermaid", Source: "flowchart LR\nA-->B"}
	for _, scenario := range []struct {
		code string
		edit func(*SnippetRequest)
	}{
		{"SESSION_CLOSED", func(req *SnippetRequest) { req.SessionID = uuid.NewString() }},
		{"INVALID_OPERATION", func(req *SnippetRequest) { req.JobID = "other" }},
		{"INVALID_OPERATION", func(req *SnippetRequest) { req.Engine = "plantuml" }},
		{"INVALID_OPERATION", func(req *SnippetRequest) { req.Engine = "svg" }},
		{"INVALID_OPERATION", func(req *SnippetRequest) { req.Source = "" }},
		{"UNSUPPORTED", func(req *SnippetRequest) { req.Source = "\xff\xfe" }},
		{"LIMIT", func(req *SnippetRequest) { req.Source = strings.Repeat("a", render.MaxSource+1) }},
	} {
		request := base
		scenario.edit(&request)
		if response := a.RenderSnippet(request); response.OK || response.Error.Code != scenario.code {
			t.Fatalf("Expected %s, got %+v", scenario.code, response.Error)
		}
	}
}

func TestRenderSnippetScaleBoundaries(t *testing.T) {
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: fixture(t)}, false)
	t.Cleanup(func() { Shutdown(a) })
	s := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{s.SessionID}
	base := SnippetRequest{SessionRef: ref, JobID: uuid.NewString(), Engine: "mermaid", Source: "flowchart LR\nA-->B"}
	for _, scale := range []float64{0.4, 3.1, math.NaN()} {
		request := base
		request.Scale = scale
		if response := a.RenderSnippet(request); response.OK || response.Error.Code != "INVALID_OPERATION" {
			t.Fatalf("Scale %v: expected INVALID_OPERATION, got %+v", scale, response.Error)
		}
	}
	for _, scale := range []float64{0, 0.5, 3} {
		request := base
		request.JobID = uuid.NewString()
		request.Scale = scale
		response := require(t, a.RenderSnippet(request))
		if (response.Asset == nil) == (response.Diagnostic == nil) {
			t.Fatalf("Scale %v outcome: %+v", scale, response)
		}
	}
}

func TestRendererSettingsModeAndSession(t *testing.T) {
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: fixture(t)}, false)
	t.Cleanup(func() { Shutdown(a) })
	s := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{s.SessionID}
	if got := require(t, a.RendererSettings(ref)); got.Mode != render.Bundled {
		t.Fatalf("New profile: %+v", got)
	}
	if got := require(t, a.SetRendererMode(RendererModeRequest{SessionRef: ref, Mode: render.External})); got.Mode != render.External || got.Available {
		t.Fatalf("Empty external tools: %+v", got)
	}
	if got := require(t, a.RendererSettings(ref)); got.Mode != render.External {
		t.Fatalf("Mode was not saved: %+v", got)
	}
	for _, engine := range require(t, a.Diagnostics(ref)).Engines {
		if engine.Name == "PlantUML" && (engine.Source != render.External || engine.State != "unavailable") {
			t.Fatalf("Wrong diagnostic engine: %+v", engine)
		}
	}
	if result := a.SetRendererMode(RendererModeRequest{SessionRef: ref, Mode: "unknown"}); result.OK {
		t.Fatal("Invalid mode accepted")
	}
	if got := require(t, a.SetRendererMode(RendererModeRequest{SessionRef: ref, Mode: render.Bundled})); got.Mode != render.Bundled {
		t.Fatalf("Return to bundled: %+v", got)
	}
	replacement := require(t, a.OpenRecent(RecentRequest{VaultID: s.VaultID})).Session
	if result := a.SetRendererMode(RendererModeRequest{SessionRef: ref, Mode: render.External}); result.OK || result.Error.Code != "SESSION_CLOSED" {
		t.Fatalf("Old session changed tools: %+v", result)
	}
	if got := require(t, a.RendererSettings(SessionRef{replacement.SessionID})); got.Mode != render.Bundled {
		t.Fatalf("Saved choice not restored: %+v", got)
	}
}

func TestPlantPreviewCacheAndDirtySource(t *testing.T) {
	dir := os.Getenv("ATLAS_TEST_RENDERERS")
	if dir == "" {
		t.Skip("requires prepared renderer bundle")
	}
	root, data := t.TempDir(), t.TempDir()
	tools, err := render.VerifyTools(t.Context(), root, render.Tools{Mode: render.External,
		Java: filepath.Join(dir, "java", "bin", "java.exe"), JAR: filepath.Join(dir, "plantuml.jar"),
		Graphviz: filepath.Join(dir, "graphviz", "bin", "dot.exe")})
	if err != nil {
		t.Fatal(err)
	}
	current := previewSource{root: root, cache: render.NewCache(data), tools: tools}
	request := PreviewRequest{Engine: "plantuml", Theme: "default", Scale: 1}
	source := "Alice -> Bob: Привет"
	for _, saved := range []bool{false, true, true} {
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), render.Timeout)
		pic, err := generatePreview(ctx, request, current, source, render.SourceHash(source), saved)
		cancel()
		if err != nil || pic.Width == 0 {
			t.Fatalf("Preview: %v", err)
		}
		bytes, err := current.cache.DiskBytes()
		if err != nil || (!saved && bytes != 0) || (saved && bytes == 0) {
			t.Fatalf("Cache saved=%v, bytes=%d: %v", saved, bytes, err)
		}
		t.Logf("saved=%v in %s", saved, time.Since(start))
	}
}
