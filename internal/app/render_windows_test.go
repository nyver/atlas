package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"atlas/internal/render"
	"github.com/google/uuid"
)

func TestPreviewDoesNotBlockFacadeAndStopsOnSessionSwitch(t *testing.T) {
	picker := &testDialogs{directory: fixture(t)}
	a := New(t.Context(), t.TempDir(), picker, false)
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
	a := New(t.Context(), t.TempDir(), &testDialogs{directory: fixture(t)}, false)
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
