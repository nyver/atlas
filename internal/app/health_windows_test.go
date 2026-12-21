package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"github.com/google/uuid"
)

func writeAppFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		filename := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func hitPaths(hits []SearchHit) []string {
	paths := make([]string, len(hits))
	for i, hit := range hits {
		paths[i] = hit.Path
	}
	return paths
}

func TestSavedSearchBridgeMatchesManualSearchAndPersists(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		"Команда/План.md":      "---\ntags: [go, релиз]\nstatus: готов\n---\n# План работ\n\nплан работ уникальнаяфраза\n",
		"Команда/Другой.md":    "---\ntags: [go]\nstatus: готов\n---\n# Другой\n\nпланы и план работ\n",
		"Личное/План работ.md": "---\ntags: [go/web]\nstatus: готов\n---\n# Личное\n\nплан работ\n",
	})
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	waitOverviewIndex(t, a, ref)
	rootPage := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: opened.RootID, Limit: 50}))
	folderID := ""
	for _, item := range rootPage.Items {
		if item.Path == "Команда" {
			folderID = item.ID
		}
	}
	if folderID == "" {
		t.Fatal("folder missing")
	}
	nav := require(t, a.NavigationSettings(ref))
	type searchCase struct {
		name      string
		query     string
		namesOnly bool
		exactTag  string
		scopeID   string
		scopePath string
	}
	cases := []searchCase{
		{name: "Фильтры", query: "tag:go status:готов type:md"},
		{name: "Кавычки", query: `"план работ"`, scopeID: folderID},
		{name: "Конечный пробел", query: "пла "},
		{name: "Имена", query: "план", namesOnly: true},
		{name: "Точный тег", query: "", exactTag: "go"},
	}
	for _, item := range cases {
		view := require(t, a.SaveNamedSearch(SaveSearchRequest{
			SessionRef: ref, Revision: nav.Revision, Name: item.name, Query: item.query,
			NamesOnly: item.namesOnly, ExactTag: item.exactTag, ScopeID: item.scopeID,
		}))
		nav = view
		saved := view.Searches[len(view.Searches)-1]
		if saved.Name != item.name || saved.Query != item.query || saved.NamesOnly != item.namesOnly ||
			saved.ExactTag != item.exactTag || !saved.ScopeAvailable {
			t.Fatalf("saved search view: %+v", saved)
		}
		scope := ""
		if saved.ScopePath != "" {
			if saved.ScopeID == "" {
				t.Fatalf("available scope has no id: %+v", saved)
			}
			scope = saved.ScopeID
		}
		manual := require(t, a.Search(SearchRequest{
			SessionRef: ref, RequestID: uuid.NewString(), Query: saved.Query, NamesOnly: saved.NamesOnly,
			ExactTag: saved.ExactTag, ScopeID: scope, Limit: 30,
		}))
		savedRun := require(t, a.Search(SearchRequest{
			SessionRef: ref, RequestID: uuid.NewString(), Query: item.query, NamesOnly: item.namesOnly,
			ExactTag: item.exactTag, ScopeID: scope, Limit: 30,
		}))
		if strings.Join(hitPaths(manual.Items), "|") != strings.Join(hitPaths(savedRun.Items), "|") {
			t.Fatalf("saved and manual differ for %s: %v vs %v", item.name, hitPaths(manual.Items), hitPaths(savedRun.Items))
		}
	}
	if len(nav.Searches) != len(cases) {
		t.Fatalf("saved list: %+v", nav.Searches)
	}
	first := nav.Searches[0]
	if got := a.SaveNamedSearch(SaveSearchRequest{
		SessionRef: ref, Revision: nav.Revision, Name: "фильтры", Query: first.Query, ScopeID: opened.RootID,
	}); got.OK || got.Error == nil || got.Error.Code != "SEARCH_NAME_TAKEN" {
		t.Fatalf("duplicate name: %+v", got)
	}
	if got := a.SaveNamedSearch(SaveSearchRequest{
		SessionRef: ref, Revision: nav.Revision, Name: "Плохой", Query: `"незакрыто`, ScopeID: opened.RootID,
	}); got.OK || got.Error == nil || got.Error.Code != "INVALID_QUERY" {
		t.Fatalf("invalid query: %+v", got)
	}
	if got := a.SaveNamedSearch(SaveSearchRequest{
		SessionRef: ref, Revision: nav.Revision, Name: "", Query: "x", ScopeID: opened.RootID,
	}); got.OK || got.Error == nil || got.Error.Code != "INVALID_SEARCH_NAME" {
		t.Fatalf("empty name: %+v", got)
	}
	if got := a.SaveNamedSearch(SaveSearchRequest{
		SessionRef: ref, Revision: nav.Revision, Name: "Чужая", Query: "x", ScopeID: uuid.NewString(),
	}); got.OK || got.Error == nil || got.Error.Code != "FILE_MISSING" {
		t.Fatalf("foreign folder: %+v", got)
	}
	renamed := require(t, a.SaveNamedSearch(SaveSearchRequest{
		SessionRef: ref, Revision: nav.Revision, ID: first.ID, Name: "Новое имя", Query: first.Query, ScopeID: opened.RootID,
	}))
	if len(renamed.Searches) != len(cases) || renamed.Searches[0].Name != "Новое имя" {
		t.Fatalf("rename: %+v", renamed)
	}

	// Favorites resolve file IDs, tolerate a moved file, and can be removed by path.
	searchHit := require(t, a.Search(SearchRequest{
		SessionRef: ref, RequestID: uuid.NewString(), Query: `"план работ"`, ScopeID: folderID, Limit: 30,
	})).Items[0]
	favorited := require(t, a.SetFavorite(FavoriteRequest{
		SessionRef: ref, Revision: renamed.Revision, FileID: searchHit.FileID, Favorite: true,
	}))
	if len(favorited.Favorites) != 1 || favorited.Favorites[0] != searchHit.Path {
		t.Fatalf("favorite view: %+v", favorited)
	}
	repeated := require(t, a.SetFavorite(FavoriteRequest{
		SessionRef: ref, Revision: favorited.Revision, FileID: searchHit.FileID, Favorite: true,
	}))
	if len(repeated.Favorites) != 1 {
		t.Fatalf("favorite duplicated: %+v", repeated)
	}
	favoritePage := require(t, a.FavoritesPage(CollectionRequest{
		OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()},
	}))
	if len(favoritePage.Items) != 1 || !favoritePage.Items[0].Available || favoritePage.Items[0].FileID != searchHit.FileID {
		t.Fatalf("favorite page: %+v", favoritePage)
	}
	// Remove the source file externally: the favorite path remains listed as unavailable.
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(searchHit.Path))); err != nil {
		t.Fatal(err)
	}
	a.current.index.Notify(searchHit.Path)
	waitOverviewIndex(t, a, ref)
	pageAfter := require(t, a.FavoritesPage(CollectionRequest{
		OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()},
	}))
	if len(pageAfter.Items) != 1 || pageAfter.Items[0].Available || pageAfter.Items[0].Path != searchHit.Path {
		t.Fatalf("unavailable favorite: %+v", pageAfter)
	}
	removed := require(t, a.SetFavorite(FavoriteRequest{
		SessionRef: ref, Revision: repeated.Revision, Path: searchHit.Path, Favorite: false,
	}))
	if len(removed.Favorites) != 0 {
		t.Fatalf("favorite removal: %+v", removed)
	}
	// Persist across close/reopen and keep other profiles isolated.
	require(t, a.CloseVault(ref))
	reopened := require(t, a.OpenRecent(RecentRequest{opened.VaultID})).Session
	ref = SessionRef{reopened.SessionID}
	waitOverviewIndex(t, a, ref)
	restored := require(t, a.NavigationSettings(ref))
	if len(restored.Searches) != len(renamed.Searches) || restored.Searches[0].Name != "Новое имя" {
		t.Fatalf("persisted navigation: %+v", restored)
	}
	otherRoot := t.TempDir()
	writeAppFiles(t, otherRoot, map[string]string{"Other.md": "# Other\n"})
	a.dialogs.(*testDialogs).directory = otherRoot
	other := require(t, a.ChooseVault(ChooseRequest{})).Session
	otherNav := require(t, a.NavigationSettings(SessionRef{other.SessionID}))
	if len(otherNav.Searches) != 0 || len(otherNav.Favorites) != 0 {
		t.Fatalf("other vault saw profile navigation: %+v", otherNav)
	}
}

func TestProblemsCenterValidationAndStaleCoordinates(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		"A/Source.md":    "# Source\n[[Missing]]\n[[Ambiguous]]\n[Web](https://example.test)\n",
		"B/Ambiguous.md": "# First\n",
		"C/Ambiguous.md": "# Second\n",
		"Anchor.md":      "[[Anchor#gone]]\n",
	})
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitOverviewIndex(t, a, ref)
	req := OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}
	all := require(t, a.LinkProblems(ProblemsRequest{OverviewRequest: req}))
	if len(all.Items) < 3 {
		t.Fatalf("problems missing: %+v", all)
	}
	states := map[string]int{}
	var source, ambiguous ProblemItemView
	for _, item := range all.Items {
		states[item.State]++
		if strings.Contains(item.Target, "https://") || item.State == "blocked" {
			t.Fatalf("external link in problem center: %+v", item)
		}
		if item.Path == "A/Source.md" && item.State == "missing" {
			source = item
		}
		if item.Path == "A/Source.md" && item.State == "ambiguous" {
			ambiguous = item
		}
	}
	if states["missing"] == 0 || states["missing_anchor"] == 0 || states["ambiguous"] == 0 {
		t.Fatalf("problem states: %v", states)
	}
	// Ambiguous section/candidates are returned by the normal resolver.
	resolved := require(t, a.ResolveDocumentLink(ResolveDocumentRequest{
		LinkRequest: LinkRequest{SessionRef: ref, FromID: ambiguous.FileID, Target: ambiguous.Target}, Wiki: ambiguous.Wiki,
	}))
	if resolved.State != "ambiguous" || len(resolved.Candidates) != 2 {
		t.Fatalf("ambiguous candidates: %+v", resolved)
	}
	// A changed source rejects the old line before it can be opened.
	filename := filepath.Join(root, "A", "Source.md")
	if err := os.WriteFile(filename, []byte("\n\n# Source\n[[Missing]]\n[[Ambiguous]]\n[Web](https://example.test)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opened := a.OpenIndexed(OpenIndexedRequest{
		FileRequest: FileRequest{ref, source.FileID}, Revision: source.Revision, Line: source.Line,
	})
	if opened.OK || opened.Error == nil || opened.Error.Code != "SOURCE_CHANGED" {
		t.Fatalf("stale problem coordinates opened: %+v", opened)
	}
	// Deleting a source removes it from a refreshed page and marks missing data.
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	a.current.index.Notify("A/Source.md")
	waitOverviewIndex(t, a, ref)
	after := require(t, a.LinkProblems(ProblemsRequest{OverviewRequest: req}))
	for _, item := range after.Items {
		if item.FileID == source.FileID {
			t.Fatalf("deleted source still listed: %+v", item)
		}
	}
}

func TestMentionsBridgePagesVerifyRevisionAndDisappearAfterLink(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		"Target.md": "# План работ\n",
		"Source.md": "# Source\n\nплан работ в тексте\n",
		"Linked.md": "# Linked\n\nплан работ [[Target]]\n",
	})
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitOverviewIndex(t, a, ref)
	rootPage := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20}))
	var targetID, sourceID string
	for _, item := range rootPage.Items {
		switch item.Path {
		case "Target.md":
			targetID = item.ID
		case "Source.md":
			sourceID = item.ID
		}
	}
	req := OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}
	details := require(t, a.Backlinks(NoteDetailsRequest{OverviewRequest: req, FileID: targetID}))
	started := require(t, a.StartMentions(StartMentionsRequest{
		SessionRef: ref, FileID: targetID, Revision: details.Revision,
	}))
	deadline := time.Now().Add(5 * time.Second)
	var status MentionSnapshotView
	for {
		status = require(t, a.MentionsStatus(MentionsStatusRequest{SessionRef: ref, TaskID: started.TaskID}))
		if status.State != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("mention task did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status.State != "complete" || status.Total != 1 {
		t.Fatalf("mention bridge status: %+v", status)
	}
	page := require(t, a.MentionsPage(MentionsPageRequest{SessionRef: ref, TaskID: started.TaskID}))
	if len(page.Items) != 1 || page.Items[0].Path != "Source.md" || page.Items[0].FileID != sourceID ||
		page.Items[0].Line != 3 || page.Items[0].Revision == "" {
		t.Fatalf("mention page: %+v", page)
	}
	// A source changed before the jump is rejected by the verified coordinates.
	sourcePath := filepath.Join(root, "Source.md")
	if err := os.WriteFile(sourcePath, []byte("# Source\n\nизменённый текст\n\nплан работ\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opened := a.OpenIndexed(OpenIndexedRequest{
		FileRequest: FileRequest{ref, page.Items[0].FileID}, Revision: page.Items[0].Revision, Line: page.Items[0].Line,
	})
	if opened.OK || opened.Error == nil || opened.Error.Code != "SOURCE_CHANGED" {
		t.Fatalf("stale mention opened: %+v", opened)
	}
	// Adding an established link removes the whole source from a new scan.
	if err := os.WriteFile(sourcePath, []byte("# Source\n\nплан работ [[Target]]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a.current.index.Notify("Source.md")
	for deadline = time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
		current := require(t, a.Backlinks(NoteDetailsRequest{OverviewRequest: req, FileID: targetID}))
		if strings.Contains(strings.Join(func() []string {
			paths := make([]string, len(current.Backlinks))
			for i, link := range current.Backlinks {
				paths[i] = link.Path
			}
			return paths
		}(), ","), "Source.md") {
			break
		}
	}
	next := require(t, a.StartMentions(StartMentionsRequest{
		SessionRef: ref, FileID: targetID, Revision: details.Revision,
	}))
	for {
		status = require(t, a.MentionsStatus(MentionsStatusRequest{SessionRef: ref, TaskID: next.TaskID}))
		if status.State != "running" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	empty := require(t, a.MentionsPage(MentionsPageRequest{SessionRef: ref, TaskID: next.TaskID}))
	if len(empty.Items) != 0 {
		t.Fatalf("linked source still mentioned target: %+v", empty)
	}
}

func TestGraphBridgeValidationAndLocalCompatibility(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		"A/Center.md":   "[[B/Neighbor]]",
		"B/Neighbor.md": "---\ntags: [api]\n---\n# Neighbor\n",
		"B/Other.md":    "---\ntags: [api/v2]\n---\n# Other\n",
	})
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitOverviewIndex(t, a, ref)
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20}))
	var aFolder, bFolder string
	for _, item := range page.Items {
		switch item.Path {
		case "A":
			aFolder = item.ID
		case "B":
			bFolder = item.ID
		}
	}
	aPage := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: aFolder, Limit: 20}))
	var centerID string
	for _, item := range aPage.Items {
		if item.Path == "A/Center.md" {
			centerID = item.ID
		}
	}
	if centerID == "" {
		t.Fatal("center missing")
	}
	req := OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}
	oldGraph := require(t, a.KnowledgeGraph(GraphRequest{OverviewRequest: req}))
	if len(oldGraph.Nodes) != 3 || len(oldGraph.Edges) != 1 {
		t.Fatalf("old graph request changed: %+v", oldGraph)
	}
	local := require(t, a.KnowledgeGraph(GraphRequest{
		OverviewRequest: req, CenterID: centerID, Depth: 1, ScopeID: bFolder, ExactTag: "api", Relation: "wiki",
	}))
	if len(local.Nodes) != 2 || local.CenterID != centerID {
		t.Fatalf("filtered local graph: %+v", local)
	}
	for _, item := range local.Nodes {
		if item.Path == "B/Other.md" {
			t.Fatalf("filtered node leaked: %+v", item)
		}
	}
	for _, bad := range []GraphRequest{
		{OverviewRequest: req, CenterID: centerID, Depth: 4},
		{OverviewRequest: req, CenterID: centerID, Depth: -1},
		{OverviewRequest: req, CenterID: centerID, Relation: "bogus"},
		{OverviewRequest: req, Depth: 1, ScopeID: bFolder},
		{OverviewRequest: req, CenterID: bFolder, ScopeID: bFolder},
		{OverviewRequest: req, CenterID: uuid.NewString()},
	} {
		if got := a.KnowledgeGraph(bad); got.OK || got.Error == nil {
			t.Fatalf("invalid graph request accepted: %+v -> %+v", bad, got)
		}
	}
}
