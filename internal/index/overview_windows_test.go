package index

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/document"
	"atlas/internal/search"
	"atlas/internal/vault"
	"atlas/tests/fixtures/load"
)

func overviewStore(t *testing.T) *store {
	t.Helper()
	catalogue, err := openStore(t.Context(), filepath.Join(t.TempDir(), "overview.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := catalogue.close(); err != nil {
			t.Error(err)
		}
	})
	return catalogue
}

func addOverviewNotes(t *testing.T, catalogue *store, notes map[string]string) {
	t.Helper()
	items := make([]change, 0, len(notes))
	for filename, body := range notes {
		snapshot := document.Parse(filename, document.Kind(filename), []byte(body))
		snapshot.Revision = "fixture"
		items = append(items, change{path: filename, snapshot: &snapshot})
	}
	if err := catalogue.apply(t.Context(), items, 1, true); err != nil {
		t.Fatal(err)
	}
}

func TestGraphSnapshot(t *testing.T) {
	catalogue := overviewStore(t)
	addOverviewNotes(t, catalogue, map[string]string{
		"A/Same.md":           "# Same\n[[B/Same]] [[B/Same]] [[B/Target#gone]] [[#Same]] [[Missing]] ![[a.png]] [External](https://example.test)",
		"B/Same.md":           "# Same\n[[A/Same]]",
		"B/Target.md":         "# Target",
		"B/Isolated.markdown": "# Isolated",
		"C/Source.md":         "[[Same]]",
		"A/a.png":             "",
		"BB/Outside.md":       "# Outside",
	})
	graph, err := catalogue.graph(t.Context(), "")
	if err != nil || len(graph.Nodes) != 6 || len(graph.Edges) != 3 || graph.Limited {
		t.Fatalf("graph: %+v, %v", graph, err)
	}
	paths := map[int64]string{}
	for _, node := range graph.Nodes {
		paths[node.ID] = node.Path
	}
	pairs := map[string]bool{}
	for _, edge := range graph.Edges {
		pairs[paths[edge.FromID]+">"+paths[edge.ToID]] = true
	}
	for _, want := range []string{"A/Same.md>B/Same.md", "B/Same.md>A/Same.md", "A/Same.md>B/Target.md"} {
		if !pairs[want] {
			t.Errorf("missing edge %s in %v", want, pairs)
		}
	}
	folder, err := catalogue.graph(t.Context(), "b")
	if err != nil || len(folder.Nodes) != 3 || len(folder.Edges) != 0 {
		t.Fatalf("folder graph: %+v, %v", folder, err)
	}
	explainOverview(t, catalogue, graphNodesAll, graphNodeLimit+1)
	explainOverview(t, catalogue, graphNodesInFolder, "b/", "b0", graphNodeLimit+1)
	explainOverview(t, catalogue, graphEdges, "[1,2,3]", graphEdgeLimit+1)
}

func TestOverviewCorpusQueries(t *testing.T) {
	if os.Getenv("ATLAS_OVERVIEW_BENCH") != "1" {
		t.Skip("set ATLAS_OVERVIEW_BENCH=1 to measure the full fixture")
	}
	root, home := filepath.Join(t.TempDir(), "corpus"), t.TempDir()
	if _, err := load.Generate(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	for i := range 500 {
		filename := filepath.Join(root, "Заметки", fmt.Sprintf("%03d", i/100), fmt.Sprintf("%05d.md", i))
		raw, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		header := fmt.Sprintf("---\ntags: [benchmark, tag%03d]\n---\n", i%87)
		if i == 0 {
			header = "---\ntitle: проекта\ntags: [benchmark, tag000]\n---\n"
		}
		if err := os.WriteFile(filename, append([]byte(header), raw...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	w, err := vault.Open(root, "overview-bench", home)
	if err != nil {
		t.Fatal(err)
	}
	service := Start(t.Context(), "benchmark", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	deadline := time.Now().Add(3 * time.Minute)
	for {
		status, err := service.Status("")
		if err != nil {
			t.Fatal(err)
		}
		if !status.Running {
			if !status.Available || status.Code != "" || status.Indexed != 12000 {
				t.Fatalf("unexpected benchmark index: %+v", status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("index did not become ready")
		}
		time.Sleep(100 * time.Millisecond)
	}
	catalogue := service.active
	for _, scope := range []string{"", "Заметки/000"} {
		start := time.Now()
		graph, err := catalogue.graph(t.Context(), scope)
		if err != nil {
			t.Fatal(err)
		}
		jsonGraph, err := json.Marshal(graph)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("graph %q: %v, %d nodes, %d edges, %d bytes", scope, time.Since(start), len(graph.Nodes), len(graph.Edges), len(jsonGraph))
		if scope == "" {
			if !graph.Limited || len(graph.Nodes) != graphNodeLimit {
				t.Fatal("expected limited root graph")
			}
			explainOverview(t, catalogue, graphNodesAll, graphNodeLimit+1)
		} else {
			if graph.Limited || len(graph.Nodes) != 100 {
				t.Fatal("expected full folder graph")
			}
			key := fileKey(scope)
			explainOverview(t, catalogue, graphNodesInFolder, key+"/", key+"0", graphNodeLimit+1)
		}
		ids := make([]int64, len(graph.Nodes))
		for i, node := range graph.Nodes {
			ids[i] = node.ID
		}
		encoded, err := json.Marshal(ids)
		if err != nil {
			t.Fatal(err)
		}
		explainOverview(t, catalogue, graphEdges, string(encoded), graphEdgeLimit+1)
	}
	start := time.Now()
	tags, err := catalogue.tags(t.Context(), tagPageLimit, 0)
	if err != nil || len(tags) != tagPageLimit || tags[0] != (TagCount{"benchmark", 500}) {
		t.Fatalf("catalogue tags: %+v, %v", tags, err)
	}
	t.Logf("tag aggregation: %v, %d tags on first page", time.Since(start), len(tags))
	explainOverview(t, catalogue, tagCounts, tagPageLimit+1, 0)

	// Local graph, shared filters, collections and problems on the same 12k corpus.
	for _, depth := range []int{1, 2, 3} {
		start := time.Now()
		graph, err := service.GraphFiltered(t.Context(), GraphInput{Center: "Заметки/000/00001.md", Depth: depth})
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(graph)
		t.Logf("local graph depth %d: %v, %d nodes, %d edges, %d bytes, limited=%t",
			depth, time.Since(start), len(graph.Nodes), len(graph.Edges), len(encoded), graph.Limited)
	}
	for name, input := range map[string]GraphInput{
		"folder+tag": {Folder: "Заметки/000", ExactTag: "tag000"},
		"wiki only":  {Relation: "wiki"},
	} {
		start := time.Now()
		graph, err := service.GraphFiltered(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(graph)
		t.Logf("filtered graph %s: %v, %d nodes, %d edges, %d bytes, limited=%t",
			name, time.Since(start), len(graph.Nodes), len(graph.Edges), len(encoded), graph.Limited)
	}
	filteredNodes, filteredArgs := appendGraphFilters(graphNodeSelect(), nil, "f", "Заметки/000", "tag000")
	filteredNodes += ` ORDER BY f.path_key LIMIT ?`
	filteredArgs = append(filteredArgs, graphNodeLimit+1)
	explainOverview(t, catalogue, filteredNodes, filteredArgs...)
	explainOverview(t, catalogue, `SELECT DISTINCT c.file_id FROM search_fts JOIN chunks c ON c.id=search_fts.rowid WHERE search_fts MATCH ?`,
		search.QuoteFTS("проекта"))
	explainOverview(t, catalogue, `SELECT f.id,f.path,
		CASE WHEN length(f.title)>512 THEN substr(f.title,1,511)||'…' ELSE f.title END,
		f.revision FROM files f WHERE f.kind='md' AND f.state='ready'
		ORDER BY f.mtime_ns DESC,f.path_key,f.id LIMIT ? OFFSET ?`, collectionPageLimit+1, 0)
	start = time.Now()
	recent, err := service.RecentDocuments(t.Context(), "")
	if err != nil || len(recent.Items) != collectionPageLimit {
		t.Fatalf("recent page: %d, %v", len(recent.Items), err)
	}
	t.Logf("recent page: %v, %d items, next=%t", time.Since(start), len(recent.Items), recent.NextCursor != "")
	paths := make([]string, 0, 200)
	for i := range 200 {
		paths = append(paths, fmt.Sprintf("Заметки/%03d/%05d.md", i/100, i))
	}
	start = time.Now()
	favorites, err := service.FavoriteDocuments(t.Context(), paths, "nav1", "")
	if err != nil || len(favorites.Items) != collectionPageLimit {
		t.Fatalf("favorites page: %d, %v", len(favorites.Items), err)
	}
	t.Logf("favorites page: %v, %d items, next=%t", time.Since(start), len(favorites.Items), favorites.NextCursor != "")
	for name, read := range map[string]func() (int, string, error){
		"orphans": func() (int, string, error) {
			page, err := service.Orphans(t.Context(), "")
			return len(page.Items), page.NextCursor, err
		},
		"problems": func() (int, string, error) {
			page, err := service.Problems(t.Context(), "", "")
			return len(page.Items), page.NextCursor, err
		},
	} {
		start := time.Now()
		count, cursor, err := read()
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s page: %v, %d items, next=%t", name, time.Since(start), count, cursor != "")
	}

	// Frequent title: every corpus note contains the word проекта.
	title, revision, err := service.DocumentTitle(t.Context(), "Заметки/000/00000.md")
	if err != nil || title != "проекта" {
		t.Fatalf("frequent target title: %q %q %v", title, revision, err)
	}
	start = time.Now()
	task, err := service.StartMentions(t.Context(), "Заметки/000/00000.md", revision)
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	var status MentionSnapshot
	for {
		status, err = service.MentionsStatus(task.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if status.State != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("mention benchmark did not finish")
		}
		time.Sleep(20 * time.Millisecond)
	}
	totalItems := 0
	cursor := ""
	for {
		page, err := service.MentionsPage(t.Context(), task.TaskID, cursor)
		if err != nil {
			t.Fatal(err)
		}
		totalItems += len(page.Items)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	t.Logf("frequent mention: %v, state=%s processed=%d total=%d items=%d partial=%t limited=%t",
		time.Since(start), status.State, status.Processed, status.Total, totalItems, status.Partial, status.Limited)
	task, err = service.StartMentions(t.Context(), "Заметки/000/00000.md", revision)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	start = time.Now()
	if err := service.CancelMentions(task.TaskID); err != nil {
		t.Fatal(err)
	}
	t.Logf("mention cancel latency: %v", time.Since(start))

	// Dense local graph after adding a compact clique-like cluster inside an existing folder.
	dense := map[string]string{}
	var all strings.Builder
	for i := range 52 {
		fmt.Fprintf(&all, "[[Dense%02d]] ", i)
	}
	for i := range 52 {
		dense[fmt.Sprintf("Заметки/000/Dense%02d.md", i)] = all.String()
	}
	for name, content := range dense {
		filename := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		service.Notify(name)
	}
	waitIndex(t, func() bool {
		graph, err := service.GraphFiltered(t.Context(), GraphInput{Center: "Заметки/000/Dense00.md", Depth: 2})
		return err == nil && len(graph.Nodes) == 52
	})
	start = time.Now()
	denseGraph, err := service.GraphFiltered(t.Context(), GraphInput{Center: "Заметки/000/Dense00.md", Depth: 2})
	if err != nil || !denseGraph.Limited || len(denseGraph.Edges) != graphEdgeLimit {
		t.Fatalf("dense local graph: %+v, %v", denseGraph, err)
	}
	t.Logf("dense local graph: %v, %d nodes, %d edges, limited=%t",
		time.Since(start), len(denseGraph.Nodes), len(denseGraph.Edges), denseGraph.Limited)
	waitIndex(t, func() bool {
		status, err := service.Status("")
		return err == nil && !status.Running && status.Available
	})
	// Write cost after the change: external edit of one existing note.
	changed := filepath.Join(root, "Заметки", "010", "01000.md")
	before, err := os.ReadFile(changed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(changed, append(before, []byte("\nmeasurement change\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	generation := (awaitBenchStatus(service).Generation)
	start = time.Now()
	service.Notify("Заметки/010/01000.md")
	waitIndex(t, func() bool {
		status, err := service.Status("")
		return err == nil && status.Generation > generation
	})
	t.Logf("single note index write: %v", time.Since(start))
}

func awaitBenchStatus(service *Service) Status {
	status, _ := service.Status("")
	return status
}

func TestGraphLimits(t *testing.T) {
	catalogue := overviewStore(t)
	notes := make(map[string]string)
	for i := range graphNodeLimit + 1 {
		notes[fmt.Sprintf("Doc%04d.md", i)] = "# Document"
	}
	addOverviewNotes(t, catalogue, notes)
	graph, err := catalogue.graph(t.Context(), "")
	if err != nil || !graph.Limited || len(graph.Nodes) != graphNodeLimit || len(graph.Edges) != 0 {
		t.Fatalf("node limit: %d nodes, %d edges, limited=%t, %v", len(graph.Nodes), len(graph.Edges), graph.Limited, err)
	}
	dense := make(map[string]string)
	var links strings.Builder
	for i := range 52 {
		fmt.Fprintf(&links, "[[N%02d]] ", i)
	}
	for i := range 52 {
		dense[fmt.Sprintf("dense/N%02d.md", i)] = links.String()
	}
	addOverviewNotes(t, catalogue, dense)
	graph, err = catalogue.graph(t.Context(), "dense")
	if err != nil || !graph.Limited || len(graph.Nodes) != len(dense) || len(graph.Edges) != graphEdgeLimit {
		t.Fatalf("edge limit: %d nodes, %d edges, limited=%t, %v", len(graph.Nodes), len(graph.Edges), graph.Limited, err)
	}
}

func explainOverview(t *testing.T, catalogue *store, statement string, args ...any) {
	t.Helper()
	rows, err := catalogue.reader.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+statement, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, parent, reserved int
		var detail string
		if err := rows.Scan(&id, &parent, &reserved, &detail); err != nil {
			t.Fatal(err)
		}
		t.Log(detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestTagCloudAndExactSearch(t *testing.T) {
	catalogue := overviewStore(t)
	longTag := strings.Repeat("x", 600)
	notes := map[string]string{
		"A.md": "---\ntags: [Kafka, '#kafka', '##literal', 'with space', 'a\"b', '#', " + longTag + "]\n---\n# First",
		"B.md": "---\ntags: [kafka]\n---\n# Second",
		"C.md": "---\ntags: [kafka/client]\n---\n# Third",
	}
	for i := range tagPageLimit {
		notes[fmt.Sprintf("Extra%02d.md", i)] = fmt.Sprintf("---\ntags: [extra%02d]\n---\n# Extra", i)
	}
	addOverviewNotes(t, catalogue, notes)
	service := &Service{active: catalogue, generation: 1, cursors: map[string]pageCursor{}}
	page, err := service.Tags(t.Context(), "")
	if err != nil || len(page.Items) != tagPageLimit || page.NextCursor == "" || page.Items[0] != (TagCount{"kafka", 2}) {
		t.Fatalf("first page: %+v, %v", page, err)
	}
	last, err := service.Tags(t.Context(), page.NextCursor)
	if err != nil || len(last.Items) != 6 || last.NextCursor != "" || last.Items[0].Key <= page.Items[len(page.Items)-1].Key {
		t.Fatalf("last page: %+v, %v", last, err)
	}
	for _, item := range append(page.Items, last.Items...) {
		if item.Key == "" {
			t.Fatal("empty tag key in cloud")
		}
	}
	for _, test := range []struct {
		input SearchInput
		count int
	}{
		{SearchInput{ExactTag: "kafka"}, 2},
		{SearchInput{ExactTag: "kafka/client"}, 1},
		{SearchInput{ExactTag: "#literal"}, 1},
		{SearchInput{ExactTag: "with space"}, 1},
		{SearchInput{ExactTag: `a"b`}, 1},
		{SearchInput{ExactTag: longTag}, 1},
		{SearchInput{Raw: "tag:KAFKA"}, 2},
		{SearchInput{Raw: "tag:kafka", ExactTag: "kafka/client"}, 0},
	} {
		test.input.Limit = 10
		search, err := service.Search(t.Context(), test.input)
		if err != nil || len(search.Items) != test.count {
			t.Errorf("search %v: got %d items, %v", test.input, len(search.Items), err)
		}
	}
	service.generation++
	if _, err := service.Tags(t.Context(), page.NextCursor); !errors.Is(err, ErrCursor) {
		t.Fatalf("old cloud cursor: %v", err)
	}
}

func TestDocumentLinkPagesAndRebuild(t *testing.T) {
	w, home := indexedFixture(t, false)
	source := "---\ntags: [Kafka, '#kafka']\n---\n# Source\n## Section\n" +
		strings.Repeat("[[Target#Part|To part]]\n", linkPageLimit+1) +
		"[Absent](missing.md)\n"
	writeNote(t, w, "Source.md", source)
	writeNote(t, w, "Target.md", "# Target\n## Part\n")
	writeNote(t, w, "Empty.md", "plain")
	service := Start(t.Context(), "overview", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	info, err := service.Info(t.Context(), "Source.md")
	if err != nil || len(info.Outgoing) != linkPageLimit || info.OutgoingCursor == "" || len(info.Problems) != 1 ||
		len(info.Tags) != 1 || info.Tags[0] != "kafka" || len(info.Headings) != 2 || info.Headings[1].Line != 5 {
		t.Fatalf("source info: %d outgoing, %+v tags, %+v headings, %+v problems, %v", len(info.Outgoing), info.Tags, info.Headings, info.Problems, err)
	}
	first := info.Outgoing[0]
	if first.Line != 6 || first.Path != "Source.md" || first.Target != "Target#Part" || first.Label != "To part" || !first.Wiki ||
		first.State != "resolved" || info.Problems[0].State != "missing" {
		t.Fatalf("link fields: %+v", first)
	}
	target, err := service.Info(t.Context(), "Target.md")
	if err != nil || len(target.Backlinks) != linkPageLimit || target.Backlinks[0] != first || target.IncomingCursor == "" {
		t.Fatalf("target info: %d incoming, %v", len(target.Backlinks), err)
	}
	outgoing, err := service.Links(t.Context(), "Source.md", info.Revision, info.OutgoingCursor, false)
	if err != nil || len(outgoing.Items) != 2 || outgoing.Items[1].Target != "missing.md" || outgoing.NextCursor != "" {
		t.Fatalf("outgoing page: %+v, %v", outgoing, err)
	}
	incoming, err := service.Links(t.Context(), "Target.md", target.Revision, target.IncomingCursor, true)
	if err != nil || len(incoming.Items) != 1 || incoming.Items[0].Line != 6+linkPageLimit || incoming.NextCursor != "" {
		t.Fatalf("incoming page: %+v, %v", incoming, err)
	}
	if _, err := service.Links(t.Context(), "Target.md", target.Revision, target.IncomingCursor, false); !errors.Is(err, ErrCursor) {
		t.Fatalf("wrong cursor direction: %v", err)
	}
	empty, err := service.Info(t.Context(), "Empty.md")
	if err != nil || empty.Outgoing == nil || empty.Backlinks == nil || len(empty.Outgoing)+len(empty.Backlinks) != 0 {
		t.Fatalf("empty document: %+v, %v", empty, err)
	}
	if err := os.Rename(filepath.Join(w.RootPath, "Target.md"), filepath.Join(w.RootPath, "Renamed.md")); err != nil {
		t.Fatal(err)
	}
	service.Notify("Target.md")
	service.Notify("Renamed.md")
	waitIndex(t, func() bool {
		current, err := service.Info(t.Context(), "Source.md")
		return err == nil && len(current.Outgoing) == linkPageLimit && current.Outgoing[0].State == "missing"
	})
	if _, err := service.Links(t.Context(), "Source.md", info.Revision, info.OutgoingCursor, false); !errors.Is(err, ErrCursor) {
		t.Fatalf("old generation cursor: %v", err)
	}
	if err := os.Remove(filepath.Join(w.RootPath, "Source.md")); err != nil {
		t.Fatal(err)
	}
	service.Notify("Source.md")
	ready(t, service)
	if _, err := service.Rebuild(); err != nil {
		t.Fatal(err)
	}
	ready(t, service)
	graph, err := service.Graph(t.Context(), "")
	if err != nil || len(graph.Nodes) != 2 || len(graph.Edges) != 0 {
		t.Fatalf("rebuilt graph: %+v, %v", graph, err)
	}
	tags, err := service.Tags(t.Context(), "")
	if err != nil || len(tags.Items) != 0 {
		t.Fatalf("rebuilt tags: %+v, %v", tags, err)
	}
}
