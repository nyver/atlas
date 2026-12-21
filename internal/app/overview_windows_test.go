package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"github.com/google/uuid"
)

func waitOverviewIndex(t *testing.T, a *App, ref SessionRef) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		status := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
		if !status.Running {
			if !status.Available || status.Code != "" {
				t.Fatalf("index unavailable: %+v", status)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("index did not become ready")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestOverviewBridgeChecksScopeAndSources(t *testing.T) {
	root := fixture(t)
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	waitOverviewIndex(t, a, ref)
	req := OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}
	graph := require(t, a.KnowledgeGraph(GraphRequest{OverviewRequest: req}))
	if len(graph.Nodes) < 2 || len(graph.Edges) == 0 {
		t.Fatalf("missing graph data: %+v", graph)
	}
	details := require(t, a.Backlinks(NoteDetailsRequest{req, opened.InitialFileID}))
	if len(details.Outgoing) == 0 || details.Revision == "" {
		t.Fatalf("missing note details: %+v", details)
	}
	if a.KnowledgeGraph(GraphRequest{OverviewRequest: req, ScopeID: opened.InitialFileID}).OK ||
		a.Backlinks(NoteDetailsRequest{req, uuid.NewString()}).OK ||
		a.TagCloud(TagCloudRequest{req, uuid.NewString()}).OK {
		t.Fatal("invalid node scope or cursor accepted")
	}
	path := filepath.Join(root, filepath.FromSlash(graph.Nodes[0].Path))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	deleted := require(t, a.KnowledgeGraph(GraphRequest{OverviewRequest: req}))
	for _, node := range deleted.Nodes {
		if node.FileID == graph.Nodes[0].FileID {
			t.Fatal("unavailable source still appears in graph")
		}
	}
	require(t, a.CloseVault(ref))
	reopened := require(t, a.ChooseVault(ChooseRequest{})).Session
	if a.TagCloud(TagCloudRequest{OverviewRequest: req}).OK {
		t.Fatal("closed workspace request accepted")
	}
	req.SessionID = reopened.SessionID
	waitOverviewIndex(t, a, req.SessionRef)
	require(t, a.TagCloud(TagCloudRequest{OverviewRequest: req}))

	disabled := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(disabled) })
	session := require(t, disabled.ChooseVault(ChooseRequest{})).Session
	req.SessionID = session.SessionID
	if got := disabled.KnowledgeGraph(GraphRequest{OverviewRequest: req}); got.Error == nil || got.Error.Code != "INDEX_UNAVAILABLE" {
		t.Fatalf("unexpected disabled graph status: %+v", got)
	}
}

func TestOverviewBridgeCancelAndRetry(t *testing.T) {
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: fixture(t)}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	req := OverviewRequest{SessionRef{session.SessionID}, uuid.NewString()}
	waitOverviewIndex(t, a, req.SessionRef)
	started, completed := make(chan struct{}), make(chan Result[Done], 1)
	go func() {
		completed <- runOverview(a, req, func(ctx context.Context, _ *active) (Done, error) {
			close(started)
			<-ctx.Done()
			return Done{}, ctx.Err()
		})
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("overview read did not start")
	}
	require(t, a.CancelOverview(req))
	require(t, a.CancelOverview(req))
	select {
	case got := <-completed:
		if got.OK || got.Error == nil || got.Error.Code != "SESSION_CLOSED" {
			t.Fatalf("cancellation result: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("overview read did not cancel")
	}
	require(t, a.KnowledgeGraph(GraphRequest{OverviewRequest: req}))
}

func TestExactTagSearchRevalidatesSource(t *testing.T) {
	root := fixture(t)
	filename := filepath.Join(root, "tagged.md")
	if err := os.WriteFile(filename, []byte("---\ntags: ['##my tag']\n---\n# Tagged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitOverviewIndex(t, a, ref)
	search := require(t, a.Search(SearchRequest{SessionRef: ref, RequestID: uuid.NewString(), ExactTag: "#my tag", Limit: 30}))
	if len(search.Items) != 1 || search.Items[0].Path != "tagged.md" {
		t.Fatalf("unexpected tag search results: %+v", search)
	}
	hit := search.Items[0]
	if err := os.WriteFile(filename, []byte("# Tagged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got := a.OpenIndexed(OpenIndexedRequest{
		FileRequest: FileRequest{ref, hit.FileID}, Revision: hit.Revision, ExactTag: "#my tag",
		SearchResult: true, Line: hit.Line,
	})
	if got.OK || got.Error == nil || got.Error.Code != "SOURCE_CHANGED" {
		t.Fatalf("result with removed tag re-opened: %+v", got)
	}
}

func TestOverviewBridgeLinkPaging(t *testing.T) {
	root := fixture(t)
	filename := filepath.Join(root, "many.md")
	if err := os.WriteFile(filename, []byte(strings.Repeat("[[absent]]\n", 201)), 0600); err != nil {
		t.Fatal(err)
	}
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	req := OverviewRequest{SessionRef{session.SessionID}, uuid.NewString()}
	waitOverviewIndex(t, a, req.SessionRef)
	graph := require(t, a.KnowledgeGraph(GraphRequest{OverviewRequest: req}))
	for _, node := range graph.Nodes {
		if node.Path != "many.md" {
			continue
		}
		details := require(t, a.Backlinks(NoteDetailsRequest{req, node.FileID}))
		next := require(t, a.NoteLinksPage(NoteLinkRequest{
			NoteDetailsRequest: NoteDetailsRequest{req, node.FileID}, Revision: details.Revision, Cursor: details.OutgoingCursor,
		}))
		if len(next.Items) != 1 || next.Items[0].Line != 201 || next.Items[0].FileID != node.FileID || next.NextCursor != "" {
			t.Fatalf("unexpected page: %+v", next)
		}
		return
	}
	t.Fatal("document missing from graph")
}
