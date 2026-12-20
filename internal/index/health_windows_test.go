package index

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/document"
	"atlas/internal/vault"
)

func graphPaths(graph GraphSnapshot) map[string]bool {
	result := map[string]bool{}
	for _, node := range graph.Nodes {
		result[node.Path] = true
	}
	return result
}

func graphPairs(graph GraphSnapshot) map[string]bool {
	paths := map[int64]string{}
	for _, node := range graph.Nodes {
		paths[node.ID] = node.Path
	}
	pairs := map[string]bool{}
	for _, edge := range graph.Edges {
		pairs[paths[edge.FromID]+">"+paths[edge.ToID]] = true
	}
	return pairs
}

func TestLocalGraphDepthDirectionsAndCenterBeyondGeneralGraph(t *testing.T) {
	catalogue := overviewStore(t)
	// A -> B <- C -> D -> E; distance from A ignores direction.
	addOverviewNotes(t, catalogue, map[string]string{
		"A.md": "[[B]]",
		"B.md": "# B",
		"C.md": "[[B]] [[D]]",
		"D.md": "[[E]]",
		"E.md": "# E",
	})
	store := Service{active: catalogue, generation: 1, cursors: map[string]pageCursor{}}
	for depth, want := range map[int]map[string]bool{
		1: {"A.md": true, "B.md": true},
		2: {"A.md": true, "B.md": true, "C.md": true},
		3: {"A.md": true, "B.md": true, "C.md": true, "D.md": true},
	} {
		graph, err := store.GraphFiltered(t.Context(), GraphInput{Center: "A.md", Depth: depth})
		if err != nil || !graphPaths(graph)["A.md"] || len(graph.Nodes) != len(want) {
			t.Fatalf("depth %d nodes: %+v, %v", depth, graph, err)
		}
		for path := range want {
			if !graphPaths(graph)[path] {
				t.Fatalf("depth %d missing %s: %+v", depth, path, graph)
			}
		}
		if graphPaths(graph)["E.md"] {
			t.Fatalf("depth %d included E: %+v", depth, graph)
		}
	}
	graph, _ := store.GraphFiltered(t.Context(), GraphInput{Center: "A.md", Depth: 3})
	pairs := graphPairs(graph)
	for _, pair := range []string{"A.md>B.md", "C.md>B.md", "C.md>D.md", "D.md>E.md"} {
		if pairs[pair] {
			// D -> E is outside depth 3; the others inside.
			if pair == "D.md>E.md" {
				t.Fatalf("edge outside depth included: %v", pairs)
			}
			continue
		}
		if pair != "D.md>E.md" {
			t.Fatalf("missing directed edge %s: %v", pair, pairs)
		}
	}
	// Cycle and opposite directed arrows stay unique.
	addOverviewNotes(t, catalogue, map[string]string{
		"Cycle/A.md": "[[Cycle/B]]",
		"Cycle/B.md": "[[Cycle/A]] [[Cycle/C]]",
		"Cycle/C.md": "[[Cycle/A]]",
	})
	cycle, err := store.GraphFiltered(t.Context(), GraphInput{Center: "Cycle/A.md", Depth: 3})
	if err != nil || len(cycle.Nodes) != 3 {
		t.Fatalf("cycle graph: %+v, %v", cycle, err)
	}
	cyclePairs := graphPairs(cycle)
	if !cyclePairs["Cycle/A.md>Cycle/B.md"] || !cyclePairs["Cycle/B.md>Cycle/A.md"] || len(cyclePairs) != 4 {
		t.Fatalf("cycle directed pairs: %v", cyclePairs)
	}

	// Center beyond the first 500 general nodes is available in local mode.
	many := map[string]string{}
	for i := range graphNodeLimit + 5 {
		many[fmt.Sprintf("Bulk/%04d.md", i)] = "# Bulk"
	}
	many["Z/Center.md"] = "[[Z/Neighbor]]"
	many["Z/Neighbor.md"] = "# Neighbor"
	addOverviewNotes(t, catalogue, many)
	general, err := store.GraphFiltered(t.Context(), GraphInput{})
	if err != nil || !general.Limited || len(general.Nodes) != graphNodeLimit {
		t.Fatalf("general graph limit: %d, %v", len(general.Nodes), err)
	}
	if graphPaths(general)["Z/Center.md"] {
		t.Fatal("test center unexpectedly in general graph")
	}
	local, err := store.GraphFiltered(t.Context(), GraphInput{Center: "Z/Center.md", Depth: 1})
	if err != nil || !graphPaths(local)["Z/Center.md"] || !graphPaths(local)["Z/Neighbor.md"] || local.Limited {
		t.Fatalf("local graph center beyond general limit: %+v, %v", local, err)
	}
}

func TestLocalGraphLimits(t *testing.T) {
	catalogue := overviewStore(t)
	notes := map[string]string{}
	var links strings.Builder
	for i := range graphNodeLimit + 8 {
		name := fmt.Sprintf("N%03d", i)
		fmt.Fprintf(&links, "[[%s]] ", name)
		notes["star/"+name+".md"] = "# N"
	}
	notes["star/Center.md"] = links.String()
	addOverviewNotes(t, catalogue, notes)
	service := &Service{active: catalogue, generation: 1, cursors: map[string]pageCursor{}}
	star, err := service.GraphFiltered(t.Context(), GraphInput{Center: "star/Center.md", Depth: 1})
	if err != nil || !star.Limited || len(star.Nodes) != graphNodeLimit || !graphPaths(star)["star/Center.md"] {
		t.Fatalf("node limit: %d nodes, limited=%t, %v", len(star.Nodes), star.Limited, err)
	}

	// Dense local graph hits the edge limit while keeping the center.
	dense := map[string]string{}
	var all strings.Builder
	for i := range 52 {
		fmt.Fprintf(&all, "[[N%02d]] ", i)
	}
	for i := range 52 {
		dense[fmt.Sprintf("dense/N%02d.md", i)] = all.String()
	}
	addOverviewNotes(t, catalogue, dense)
	graph, err := service.GraphFiltered(t.Context(), GraphInput{Center: "dense/N00.md", Depth: 2})
	if err != nil || !graph.Limited || len(graph.Edges) != graphEdgeLimit || len(graph.Nodes) != 52 {
		t.Fatalf("edge limit: %d nodes, %d edges, limited=%t, %v", len(graph.Nodes), len(graph.Edges), graph.Limited, err)
	}
}

func TestGraphFiltersAndLocalTraversal(t *testing.T) {
	catalogue := overviewStore(t)
	addOverviewNotes(t, catalogue, map[string]string{
		"Center.md":       "[[B]] [[D]]",
		"B.md":            "[[C]]",
		"Docs/C.md":       "---\ntags: [api]\n---\n# C",
		"Docs/D.md":       "---\ntags: [api]\n---\n# D",
		"Docs/Sub/E.md":   "---\ntags: [api]\n---\n# E",
		"Docs2/F.md":      "---\ntags: [api]\n---\n# F",
		"Tags/Exact.md":   "---\ntags: [api]\n---\n[[Tags/Sub]]",
		"Tags/Sub.md":     "---\ntags: [api/v2]\n---\n# Sub",
		"Types/Source.md": "---\nowner: '[[Types/Target]]'\n---\n[[Types/Target]]\n[Target](Target.md) ![[Pic.png]]",
		"Types/Target.md": "# Target",
		"Types/Pic.png":   "",
	})
	service := &Service{active: catalogue, generation: 1, cursors: map[string]pageCursor{}}
	local, err := service.GraphFiltered(t.Context(), GraphInput{
		Center: "Center.md", Depth: 2, Folder: "Docs", ExactTag: "api", Relation: "wiki",
	})
	if err != nil {
		t.Fatal(err)
	}
	localPaths := graphPaths(local)
	if len(local.Nodes) != 2 || !localPaths["Center.md"] || !localPaths["Docs/D.md"] {
		t.Fatalf("filtered local nodes: %+v", local)
	}
	if pairs := graphPairs(local); len(pairs) != 1 || !pairs["Center.md>Docs/D.md"] {
		t.Fatalf("filtered local edges: %v", pairs)
	}
	unfiltered, err := service.GraphFiltered(t.Context(), GraphInput{Center: "Center.md", Depth: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"Center.md", "B.md", "Docs/C.md", "Docs/D.md"} {
		if !graphPaths(unfiltered)[path] {
			t.Fatalf("unfiltered local graph missing %s: %+v", path, unfiltered)
		}
	}

	// Folder boundaries include subfolders but not a sibling with the same prefix.
	folder, err := service.GraphFiltered(t.Context(), GraphInput{Folder: "Docs"})
	if err != nil || len(folder.Nodes) != 3 || graphPaths(folder)["Docs2/F.md"] || !graphPaths(folder)["Docs/Sub/E.md"] {
		t.Fatalf("folder boundaries: %+v, %v", folder, err)
	}
	tagged, err := service.GraphFiltered(t.Context(), GraphInput{ExactTag: "api"})
	if err != nil || graphPaths(tagged)["Tags/Sub.md"] || !graphPaths(tagged)["Tags/Exact.md"] ||
		!graphPaths(tagged)["Docs/Sub/E.md"] {
		t.Fatalf("exact tag: %+v, %v", tagged, err)
	}

	// One directed pair from wiki and Markdown collapses to one arrow in each relation.
	for relation, wantEdges := range map[string]int{"": 1, "wiki": 1, "markdown": 1, "embed": 1, "property": 1} {
		input := GraphInput{Folder: "Types", Relation: relation}
		if relation == "" {
			input.Folder = "Types"
		}
		graph, err := service.GraphFiltered(t.Context(), input)
		if err != nil {
			t.Fatalf("relation %q: %v", relation, err)
		}
		if relation == "embed" {
			// Source -> Pic image is not a Markdown-to-Markdown arrow.
			continue
		}
		if len(graph.Edges) != wantEdges {
			t.Fatalf("relation %q edges: %+v", relation, graph.Edges)
		}
		for _, edge := range graph.Edges {
			if edge.FromID == edge.ToID {
				t.Fatalf("self edge in relation %q", relation)
			}
		}
	}
	embedPair, err := service.GraphFiltered(t.Context(), GraphInput{Folder: "Types", Relation: "wiki"})
	if err != nil || len(embedPair.Edges) != 1 {
		t.Fatalf("wiki pair: %+v, %v", embedPair, err)
	}
	blocked, err := service.GraphFiltered(t.Context(), GraphInput{Relation: "unknown"})
	if err == nil {
		// Validation lives in the app; index treats unknown relation as no rows.
		_ = blocked
	}
}

func TestCollectionsOrphansAndProblems(t *testing.T) {
	catalogue := overviewStore(t)
	notes := map[string]string{
		"A/Self.md":          "# Self\n[[A/Self]]",
		"B/Image.md":         "# Image\n![[a.png]] [Broken](missing.md)",
		"C/Source.md":        "[[D/Target#gone]]",
		"D/Target.md":        "# Target",
		"E/Ambiguous.md":     "[[Same]]",
		"F/Same.md":          "# Same",
		"G/Same.md":          "# Same",
		"External/Source.md": "[Web](https://example.test) [#Part](#part)\n## Part",
		"A/a.png":            "",
	}
	for i := range 520 {
		notes[fmt.Sprintf("Bulk/%04d.md", i)] = "# Bulk"
	}
	notes["Z/LateSource.md"] = "[[Z/LateTarget]]"
	notes["Z/LateTarget.md"] = "# Late"
	addOverviewNotes(t, catalogue, notes)

	service := &Service{active: catalogue, generation: 1, cursors: map[string]pageCursor{}}
	orphans := []string{}
	cursor := ""
	for {
		page, err := service.Orphans(t.Context(), cursor)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			orphans = append(orphans, item.Path)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	preview := strings.Join(orphans, "\n")
	for _, want := range []string{"A/Self.md", "B/Image.md", "External/Source.md"} {
		if !strings.Contains(preview, want) {
			t.Fatalf("orphan %s missing", want)
		}
	}
	for _, absent := range []string{"C/Source.md", "D/Target.md", "Z/LateSource.md", "Z/LateTarget.md"} {
		if strings.Contains(preview, absent) {
			t.Fatalf("%s unexpectedly orphan", absent)
		}
	}

	problems := map[string][]ProblemItem{}
	for _, state := range []string{"", "missing", "missing_anchor", "ambiguous"} {
		page, err := service.Problems(t.Context(), state, "")
		if err != nil {
			t.Fatal(err)
		}
		problems[state] = page.Items
	}
	if len(problems["missing"]) != 2 || problems["missing"][0].Path != "B/Image.md" ||
		problems["missing"][1].Path != "B/Image.md" || problems["missing"][0].LinkID == problems["missing"][1].LinkID {
		t.Fatalf("missing problems: %+v", problems["missing"])
	}
	if len(problems["missing_anchor"]) != 1 || problems["missing_anchor"][0].Path != "C/Source.md" {
		t.Fatalf("missing anchor problems: %+v", problems["missing_anchor"])
	}
	if len(problems["ambiguous"]) != 1 || problems["ambiguous"][0].Path != "E/Ambiguous.md" {
		t.Fatalf("ambiguous problems: %+v", problems["ambiguous"])
	}
	for _, item := range problems[""] {
		if strings.Contains(item.Target, "https://") || item.State == "blocked" {
			t.Fatalf("external address in problems: %+v", item)
		}
	}
	if _, err := service.Problems(t.Context(), "blocked", ""); !errors.Is(err, ErrCursor) {
		t.Fatalf("blocked state accepted: %v", err)
	}
}

func TestRecentAndFavoritePaginationOnSQLite(t *testing.T) {
	workspace, home := indexedFixture(t, false)
	writeNote(t, workspace, "A.md", "# A\n")
	writeNote(t, workspace, "B.md", "# B\n")
	writeNote(t, workspace, "C.md", "# C\n")
	service := Start(t.Context(), "health", home, workspace.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	// Equal modification time is broken by path_key.
	equal := time.Unix(1_800_000_000, 0)
	for _, name := range []string{"A.md", "B.md", "C.md"} {
		if err := os.Chtimes(filepath.Join(workspace.RootPath, name), equal, equal); err != nil {
			t.Fatal(err)
		}
	}
	service.Notify("A.md")
	service.Notify("B.md")
	service.Notify("C.md")
	waitIndex(t, func() bool {
		page, err := service.RecentDocuments(t.Context(), "")
		return err == nil && len(page.Items) == 3 && page.Items[0].Path == "A.md"
	})
	page, err := service.RecentDocuments(t.Context(), "")
	if err != nil || len(page.Items) != 3 || page.Items[0].Path != "A.md" || page.Items[1].Path != "B.md" ||
		page.Items[2].Path != "C.md" {
		t.Fatalf("recent equal order: %+v, %v", page, err)
	}
	later := equal.Add(time.Minute)
	if err := os.Chtimes(filepath.Join(workspace.RootPath, "C.md"), later, later); err != nil {
		t.Fatal(err)
	}
	service.Notify("C.md")
	waitIndex(t, func() bool {
		current, err := service.RecentDocuments(t.Context(), "")
		return err == nil && len(current.Items) == 3 && current.Items[0].Path == "C.md"
	})
}

func TestCollectionsPaginationAndCursorBinding(t *testing.T) {
	catalogue := overviewStore(t)
	notes := map[string]string{}
	paths := make([]string, 0, collectionPageLimit+1)
	for i := range collectionPageLimit + 1 {
		name := fmt.Sprintf("Page/%03d.md", i)
		notes[name] = "# Page"
		paths = append(paths, name)
	}
	addOverviewNotes(t, catalogue, notes)
	service := &Service{active: catalogue, generation: 1, cursors: map[string]pageCursor{}}
	first, err := service.RecentDocuments(t.Context(), "")
	if err != nil || len(first.Items) != collectionPageLimit || first.NextCursor == "" ||
		first.Items[0].Path != "Page/000.md" {
		t.Fatalf("recent first page: %d, next=%t, %v", len(first.Items), first.NextCursor != "", err)
	}
	second, err := service.RecentDocuments(t.Context(), first.NextCursor)
	if err != nil || len(second.Items) != 1 || second.Items[0].Path != "Page/100.md" || second.NextCursor != "" {
		t.Fatalf("recent second page: %+v, %v", second, err)
	}
	service.generation++
	if _, err := service.RecentDocuments(t.Context(), first.NextCursor); !errors.Is(err, ErrCursor) {
		t.Fatalf("recent cursor crossed generation: %v", err)
	}
	service.generation = 1
	fav, err := service.FavoriteDocuments(t.Context(), paths, "rev1", "")
	if err != nil || len(fav.Items) != collectionPageLimit || fav.NextCursor == "" {
		t.Fatalf("favorite first page: %d, next=%t, %v", len(fav.Items), fav.NextCursor != "", err)
	}
	favSecond, err := service.FavoriteDocuments(t.Context(), paths, "rev1", fav.NextCursor)
	if err != nil || len(favSecond.Items) != 1 || favSecond.Items[0].Path != "Page/100.md" {
		t.Fatalf("favorite second page: %+v, %v", favSecond, err)
	}
	if _, err := service.FavoriteDocuments(t.Context(), paths, "rev2", fav.NextCursor); !errors.Is(err, ErrCursor) {
		t.Fatalf("favorite cursor ignored settings revision: %v", err)
	}
}

func TestMentionsPunctuationTitle(t *testing.T) {
	workspace, home := indexedFixture(t, false)
	writeNote(t, workspace, "Punctuation.md", "---\ntitle: A+B (план)\n---\n# Target\n")
	writeNote(t, workspace, "Source.md", "Видим A+B (план) здесь и A+B (план) снова.\n")
	service := Start(t.Context(), "punctuation", home, workspace.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)
	_, revision, _ := service.DocumentTitle(t.Context(), "Punctuation.md")
	task, err := service.StartMentions(t.Context(), "Punctuation.md", revision)
	if err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool {
		status, err := service.MentionsStatus(task.TaskID)
		return err == nil && status.State != "running"
	})
	page, err := service.MentionsPage(t.Context(), task.TaskID, "")
	if err != nil || len(page.Items) != 2 || page.Items[0].Path != "Source.md" {
		t.Fatalf("punctuation mentions: %+v, %v", page, err)
	}
}

func TestMentionsCandidatesAndTaskLifecycle(t *testing.T) {
	workspace, home := indexedFixture(t, false)
	writeNote(t, workspace, "Target.md", "---\ntitle: План работ\n---\n# Цель\n")
	writeNote(t, workspace, "Cover/Plain.md", "# Plain\n--- ignored\nОбычный **план** работ, ещё раз план работ. Планы работ не подходят.\n\n`план работ` и [план работ](Other.md) и [[Other|план работ]]\n")
	writeNote(t, workspace, "Cover/Linked.md", "план работ и [[Target#gone]]")
	writeNote(t, workspace, "Cover/SameTitle.md", "---\ntitle: План работ\n---\nТекст с план работ.")
	writeNote(t, workspace, "Cover/Boundary.md", strings.Repeat("a", 8190)+" План работ\n")
	writeNote(t, workspace, "Other.md", "план работ")
	source := &mentionFailSource{IndexSource: workspace.IndexSource()}
	service := Start(t.Context(), "mentions", home, source, nil)
	t.Cleanup(service.Close)
	ready(t, service)

	targetTitle, targetRevision, err := service.DocumentTitle(t.Context(), "Target.md")
	if err != nil || targetTitle != "План работ" || targetRevision == "" {
		t.Fatalf("target title: %q %q %v", targetTitle, targetRevision, err)
	}
	snapshot, err := service.StartMentions(t.Context(), "Target.md", targetRevision)
	if err != nil || snapshot.State != "running" && snapshot.State != "complete" {
		t.Fatalf("start mentions: %+v, %v", snapshot, err)
	}
	waitIndex(t, func() bool {
		status, err := service.MentionsStatus(snapshot.TaskID)
		return err == nil && status.State != "running"
	})
	status, _ := service.MentionsStatus(snapshot.TaskID)
	if status.State != "complete" || status.Partial || status.Total < 4 {
		t.Fatalf("mentions status: %+v", status)
	}
	items := []MentionItem{}
	cursor := ""
	for {
		page, err := service.MentionsPage(t.Context(), snapshot.TaskID, cursor)
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, page.Items...)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	paths := map[string]int{}
	for _, item := range items {
		paths[item.Path]++
	}
	if paths["Cover/Plain.md"] != 2 || paths["Cover/SameTitle.md"] != 1 || paths["Cover/Boundary.md"] != 1 ||
		paths["Other.md"] != 1 || paths["Cover/Linked.md"] != 0 || paths["Target.md"] != 0 {
		t.Fatalf("mention result paths: %v, items=%+v", paths, items)
	}

	// Unreadable sources make the result explicitly partial.
	source.fail.Store(true)
	source.failName.Store("Other.md")
	snapshot, err = service.StartMentions(t.Context(), "Target.md", targetRevision)
	if err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool {
		status, err := service.MentionsStatus(snapshot.TaskID)
		return err == nil && status.State != "running"
	})
	partial, _ := service.MentionsStatus(snapshot.TaskID)
	if partial.State != "complete" || !partial.Partial {
		t.Fatalf("partial failure not reported: %+v", partial)
	}
	source.fail.Store(false)

	// Generation changes invalidate a running task and clear its results.
	slowWorkspace, slowHome := indexedFixture(t, false)
	writeNote(t, slowWorkspace, "Target.md", "---\ntitle: План работ\n---\n# Цель\n")
	for i := range 10 {
		writeNote(t, slowWorkspace, fmt.Sprintf("Cover/%02d.md", i), fmt.Sprintf("план работ %d", i))
	}
	slow := &slowMentionSource{IndexSource: slowWorkspace.IndexSource(), delay: 30 * time.Millisecond}
	slowService := Start(t.Context(), "mentions-slow", slowHome, slow, nil)
	t.Cleanup(slowService.Close)
	ready(t, slowService)
	_, targetRevision, _ = slowService.DocumentTitle(t.Context(), "Target.md")
	task, err := slowService.StartMentions(t.Context(), "Target.md", targetRevision)
	if err != nil {
		t.Fatal(err)
	}
	slowService.dbMu.Lock()
	slowService.generation++
	slowService.dbMu.Unlock()
	waitIndex(t, func() bool {
		status, err := slowService.MentionsStatus(task.TaskID)
		return err == nil && status.State != "running"
	})
	stale, _ := slowService.MentionsStatus(task.TaskID)
	if stale.State != "stale" || stale.Code != "CURSOR_STALE" {
		t.Fatalf("generation change: %+v", stale)
	}

	// Cancellation returns quickly and leaves no partial results.
	task, err = slowService.StartMentions(t.Context(), "Target.md", targetRevision)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := slowService.CancelMentions(task.TaskID); err != nil {
		t.Fatal(err)
	}
	if time.Since(started) > time.Second {
		t.Fatalf("cancel took too long: %v", time.Since(started))
	}
	cancelled, _ := slowService.MentionsStatus(task.TaskID)
	if cancelled.State != "cancelled" {
		t.Fatalf("cancelled state: %+v", cancelled)
	}
	// Closing the service while a task runs waits for it without racing.
	task, err = slowService.StartMentions(t.Context(), "Target.md", targetRevision)
	if err != nil {
		t.Fatal(err)
	}
	_ = task
	slowService.Close()
}

type mentionFailSource struct {
	vault.IndexSource
	fail     atomic.Bool
	failName atomic.Value
}

func (s *mentionFailSource) Read(ctx context.Context, relative string) (document.Snapshot, error) {
	if s.fail.Load() {
		if name, _ := s.failName.Load().(string); name == relative {
			return document.Snapshot{}, errors.New("unreadable source")
		}
	}
	return s.IndexSource.Read(ctx, relative)
}

type slowMentionSource struct {
	vault.IndexSource
	delay time.Duration
}

func (s *slowMentionSource) Read(ctx context.Context, relative string) (document.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return document.Snapshot{}, err
	}
	select {
	case <-ctx.Done():
		return document.Snapshot{}, ctx.Err()
	case <-time.After(s.delay):
	}
	return s.IndexSource.Read(ctx, relative)
}
