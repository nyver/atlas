package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSearchBridgeRevalidatesSourceRevision(t *testing.T) {
	root, home := fixture(t), t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "Контроль.md"), []byte("неподконтрольнаяфраза"), 0600); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(root, "Выход"), outside)
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "Контроль.md"), []byte("неподконтрольнаяфраза"), 0600); err != nil {
		t.Fatal(err)
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	deadline := time.Now().Add(8 * time.Second)
	for {
		status := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
		if !status.Running {
			if !status.Available || status.Code != "" {
				t.Fatalf("Index failed: %+v", status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("index did not become ready")
		}
		time.Sleep(25 * time.Millisecond)
	}
	req := SearchRequest{SessionRef: ref, Query: "event_id", Limit: 30, RequestID: uuid.NewString()}
	blocked := req
	blocked.Query = "неподконтрольнаяфраза"
	if outsideResults := require(t, a.Search(blocked)); len(outsideResults.Items) != 0 {
		t.Fatalf("Excluded file reached search: %+v", outsideResults.Items)
	}
	matches := require(t, a.Search(req))
	if len(matches.Items) != 1 || matches.Items[0].Line != 13 || matches.RequestID != req.RequestID {
		t.Fatalf("Unexpected results: %+v", matches)
	}
	hit := matches.Items[0]
	filename := filepath.Join(root, filepath.FromSlash(hit.Path))
	content, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	moved := strings.Replace(string(content), "## Контракт", "\n\n## Контракт", 1)
	if err := os.WriteFile(filename, []byte(moved), 0600); err != nil {
		t.Fatal(err)
	}
	jump := OpenIndexedRequest{FileRequest: FileRequest{ref, hit.FileID}, Revision: hit.Revision,
		Query: req.Query, Line: hit.Line, SearchResult: true}
	openedHit := require(t, a.OpenIndexed(jump))
	if !openedHit.Changed || openedHit.Line != 15 {
		t.Fatalf("Changed source was not rechecked: %+v", openedHit)
	}
	if err := os.WriteFile(filename, []byte(strings.ReplaceAll(moved, "event_id", "removed")), 0600); err != nil {
		t.Fatal(err)
	}
	result := a.OpenIndexed(jump)
	if result.OK || result.Error == nil || result.Error.Code != "SOURCE_CHANGED" {
		t.Fatalf("Missing occurrence was not reported: %+v", result)
	}
}
