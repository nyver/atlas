package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func TestSearchBridgeRevalidatesSourceRevision(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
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
	svgResults := require(t, a.Search(SearchRequest{SessionRef: ref, Query: "Контур.svg", NamesOnly: true, Limit: 30, RequestID: uuid.NewString()}))
	if len(svgResults.Items) != 1 {
		t.Fatalf("Unexpected SVG search results: %+v", svgResults.Items)
	}
	svg := require(t, a.OpenIndexed(OpenIndexedRequest{FileRequest: FileRequest{ref, svgResults.Items[0].FileID}, Revision: svgResults.Items[0].Revision}))
	raw, rev, err := a.current.vault.ReadSVG(svg.Node.ID, svgResults.Items[0].Revision)
	if err != nil || rev == "" || !strings.Contains(string(raw), "<svg") {
		t.Fatalf("Could not read the indexed SVG: %v", err)
	}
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

func TestVisualResolutionWithoutIndex(t *testing.T) {
	root, home, outside := fixture(t), testutil.TempProfile(t), t.TempDir()
	for _, rel := range []string{"Поток.mmd", "Заметки/Поток.mmd", "Заметки/Чужой.svg"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	junction(t, filepath.Join(root, "Заметки", "Выход"), outside)
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	s := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{s.SessionID}
	from := require(t, a.ResolveLink(LinkRequest{ref, s.InitialFileID, "Заметки/ADR-007.md"}))
	resolve := func(ref SessionRef, target string) Result[vault.Node] {
		return a.ResolveVisual(VisualRequest{LinkRequest: LinkRequest{ref, from.ID, target}, Wiki: true})
	}
	if adjacent := require(t, resolve(ref, "Поток.mmd")); adjacent.Path != "Заметки/Поток.mmd" {
		t.Fatal(adjacent)
	}
	if err := os.Remove(filepath.Join(root, "Заметки", "Поток.mmd")); err != nil {
		t.Fatal(err)
	}
	if fromRoot := require(t, resolve(ref, "Поток.mmd")); fromRoot.Path != "Поток.mmd" {
		t.Fatal(fromRoot)
	}
	svg := require(t, resolve(ref, "Вложения/Контур.svg"))
	_, rev, err := a.current.vault.ReadSVG(svg.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, svg.Path), []byte("<svg/>"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.current.vault.ReadSVG(svg.ID, rev); !errors.Is(err, vault.ErrConflict) {
		t.Fatalf("Old revision returned content: %v", err)
	}
	for _, res := range []Result[vault.Node]{resolve(ref, "Выход/Поток.mmd"), resolve(ref, "../../Чужой.svg"), resolve(SessionRef{uuid.NewString()}, "Поток.mmd")} {
		if res.OK {
			t.Fatal("Unexpected visual resource")
		}
	}
}
