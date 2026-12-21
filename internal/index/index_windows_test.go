package index

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func indexedFixture(t *testing.T, training bool) (*vault.Workspace, string) {
	t.Helper()
	root, home := t.TempDir(), testutil.TempProfile(t)
	if training {
		if err := os.CopyFS(root, os.DirFS("../../tests/fixtures/training")); err != nil {
			t.Fatal(err)
		}
	}
	workspace, err := vault.Open(root, "fixture", home)
	if err != nil {
		t.Fatal(err)
	}
	return workspace, home
}

func waitIndex(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if check() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("index did not reach expected state")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func ready(t *testing.T, s *Service) {
	t.Helper()
	waitIndex(t, func() bool {
		status, _ := s.Status("")
		if status.State == "error" {
			t.Fatalf("index failed: %+v", status)
		}
		return !status.Running && status.Available
	})
}

func writeNote(t *testing.T, workspace *vault.Workspace, name, text string) {
	t.Helper()
	filename := filepath.Join(workspace.RootPath, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func hits(t *testing.T, s *Service, query string) []Hit {
	t.Helper()
	page, err := s.Search(t.Context(), SearchInput{Raw: query, Limit: 30})
	if err != nil {
		t.Fatal(err)
	}
	return page.Items
}

type countingSource struct {
	vault.IndexSource
	scans atomic.Int64
}

func (s *countingSource) Enumerate(ctx context.Context, relative string, watch func(string), visit func(vault.IndexEntry) error) error {
	if relative == "." {
		s.scans.Add(1)
	}
	return s.IndexSource.Enumerate(ctx, relative, watch, visit)
}

func TestSaveUpdatesIndexWithoutFullScan(t *testing.T) {
	w, home := indexedFixture(t, true)
	source := &countingSource{IndexSource: w.IndexSource()}
	service := Start(t.Context(), "save", home, source, nil)
	t.Cleanup(service.Close)
	ready(t, service)
	const filename = "Заметки/Финансовый календарь.md"
	node, err := w.Lookup(filename)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := w.Read(node.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, token := range []string{"a8firstterm", "a8secondterm", "a8thirdterm"} {
		receipt, err := w.Save(t.Context(), vault.SaveInput{
			FileID: doc.FileID, ExpectedRevision: doc.Revision, Text: doc.Text + "\n" + token + "\n",
			EditSeq: i + 1, OperationID: uuid.NewString(),
		})
		if err != nil {
			t.Fatal(err)
		}
		service.Notify(filename)
		waitIndex(t, func() bool {
			items := hits(t, service, token)
			return len(items) == 1 && items[0].Revision == receipt.Revision
		})
		doc, err = w.Read(node.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	ready(t, service)
	if count := source.scans.Load(); count != 1 {
		t.Fatalf("ordinary saves started %d additional full scans", count-1)
	}
}

func TestT05TrainingSearchAndRebuild(t *testing.T) {
	w, home := indexedFixture(t, true)
	s := Start(t.Context(), "training", home, w.IndexSource(), nil)
	t.Cleanup(s.Close)
	ready(t, s)
	cases := []struct {
		query, path string
		line        int
	}{
		{"pfin-events", "Заметки/Финансовый календарь.md", 9},
		{"event_id", "Заметки/Финансовый календарь.md", 13},
		{"\"Запрос окна\"", "Схемы/Запрос.puml", 2},
		{"tag:kafka Kafka", "Заметки/Уведомления.md", 0},
		{"status:Принято \"7 дней\"", "Заметки/ADR-007.md", 7},
		{"path:Схемы Alerting", "Схемы/Поток.mmd", 3},
		{"Контур", "Вложения/Контур.svg", 1},
	}
	checkQueries := func(count int) {
		t.Helper()
		for _, test := range cases[:count] {
			items := hits(t, s, test.query)
			match := false
			for _, item := range items[:min(3, len(items))] {
				if item.Path == test.path && (test.line == 0 || item.Line == test.line) && item.TotalMatchingSections >= 1 {
					match = true
				}
			}
			if !match {
				t.Fatalf("%q did not find %q at %d: %+v", test.query, test.path, test.line, items)
			}
		}
	}
	checkQueries(len(cases))
	if items := hits(t, s, "path:Схемы Alerting"); len(items) == 0 || !strings.HasPrefix(items[0].Path, "Схемы/") {
		t.Fatalf("path scope did not apply: %+v", items)
	}
	if items := hits(t, s, "tag:kafka type:md"); len(items) != 1 || items[0].Title != "Уведомления" {
		t.Fatalf("filter-only query: %+v", items)
	}
	page, err := s.Search(t.Context(), SearchInput{Raw: "Alerting", Limit: 1})
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("paging failed: %+v, %v", page, err)
	}
	filename := "Заметки/Финансовый календарь.md"
	data, err := os.ReadFile(filepath.Join(w.RootPath, filename))
	if err != nil {
		t.Fatal(err)
	}
	writeNote(t, w, filename, strings.ReplaceAll(string(data), "event_id", "новый_идентификатор"))
	// No direct Notify: this update must arrive from the real Windows watcher.
	waitIndex(t, func() bool { return len(hits(t, s, "новый_идентификатор")) == 1 })
	if items := hits(t, s, "event_id"); len(items) != 0 {
		t.Fatalf("stale term: %+v", items)
	}
	if _, err := s.Search(t.Context(), SearchInput{Raw: "Alerting", Cursor: page.NextCursor, Limit: 1}); !errors.Is(err, ErrCursor) {
		t.Fatalf("old cursor accepted: %v", err)
	}
	if err := os.Remove(filepath.Join(w.RootPath, "Заметки/ADR-007.md")); err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool { return len(hits(t, s, "status:Принято")) == 0 })
	ready(t, s)
	rebuild, err := s.Rebuild()
	if err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool {
		status, err := s.Status(rebuild.JobID)
		return err == nil && !status.Running
	})
	ready(t, s)
	if items := hits(t, s, "новый_идентификатор"); len(items) != 1 || items[0].Path != filename || items[0].Line != 13 {
		t.Fatalf("rebuild did not preserve source: %+v", items)
	}
	if err := s.active.integrity(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "index-active.json")); err != nil {
		t.Fatal(err)
	}
}

func TestT06AmbiguousResolvedAndMissing(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "Первая/Имя.md", "# Раздел\n\n# Раздел\n")
	writeNote(t, w, "Вторая/Имя.md", "# Другая заметка")
	writeNote(t, w, "Третья/Источник.md", "# Источник\n\n[[Имя]]\n\n`[[Ложная]]`")
	s := Start(t.Context(), "links", home, w.IndexSource(), nil)
	t.Cleanup(s.Close)
	ready(t, s)
	verify := func(target, state string, count int) {
		t.Helper()
		waitIndex(t, func() bool {
			result, err := s.Resolve(t.Context(), "Третья/Источник.md", target, true)
			if err != nil {
				t.Fatal(err)
			}
			return result.State == state && len(result.Candidates) == count
		})
	}
	verify("Имя", "ambiguous", 2)
	verify("Первая/Имя#Раздел", "ambiguous", 2)
	verify("Первая/Имя#Пропал", "missing_anchor", 1)
	if err := os.Remove(filepath.Join(w.RootPath, "Вторая/Имя.md")); err != nil {
		t.Fatal(err)
	}
	verify("Имя", "resolved", 1)
	info, err := s.Info(t.Context(), "Первая/Имя.md")
	if err != nil || len(info.Backlinks) != 1 || info.Backlinks[0].Line != 3 || info.Backlinks[0].Path != "Третья/Источник.md" {
		t.Fatalf("Unexpected backlinks: %+v %v", info, err)
	}
	if err := os.Remove(filepath.Join(w.RootPath, "Первая/Имя.md")); err != nil {
		t.Fatal(err)
	}
	verify("Имя", "missing", 0)
	info, err = s.Info(t.Context(), "Третья/Источник.md")
	if err != nil || len(info.Problems) != 1 || info.Problems[0].Target != "Имя" {
		t.Fatalf("Unexpected link problem: %+v %v", info, err)
	}
}

type branchSource struct {
	vault.IndexSource
	unreadable atomic.Bool
}

func (s *branchSource) Enumerate(ctx context.Context, relative string, watch func(string), visit func(vault.IndexEntry) error) error {
	if relative == "Ветка" && s.unreadable.Load() {
		return fs.ErrPermission
	}
	return s.IndexSource.Enumerate(ctx, relative, watch, visit)
}

func TestT07OverflowUnreadableBranchAndAlias(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "Ветка/Файл.md", "---\naliases: [Старый]\n---\n# Цель\n\nособаяфраза")
	writeNote(t, w, "Индекс.md", "[[Старый]]\n[[Новый]]")
	source := &branchSource{IndexSource: w.IndexSource()}
	s := Start(t.Context(), "first", home, source, nil)
	t.Cleanup(s.Close)
	ready(t, s)
	t.Run("overflow and stale", func(t *testing.T) {
		source.unreadable.Store(true)
		s.mu.Lock()
		for n := 0; n < queueLimit; n++ {
			name := time.Unix(int64(n), 0).UTC().Format("150405") + ".md"
			s.pending[name] = name
		}
		s.mu.Unlock()
		if s.Notify("Следующий.md") {
			t.Fatal("queue overflow must require a rescan")
		}
		waitIndex(t, func() bool { return len(hits(t, s, "особаяфраза")) == 0 })
		var count int
		if err := s.active.reader.QueryRow("SELECT count(*) FROM files WHERE state='stale' AND path=?", "Ветка/Файл.md").Scan(&count); err != nil || count != 1 {
			t.Fatalf("unreadable file lost from index: %d, %v", count, err)
		}
	})
	source.unreadable.Store(false)
	from, to := "Ветка/Файл.md", "Ветка/Переименован.md"
	if err := os.Rename(filepath.Join(w.RootPath, from), filepath.Join(w.RootPath, to)); err != nil {
		t.Fatal(err)
	}
	writeNote(t, w, to, "---\naliases: [Новый]\n---\n# Цель\n\nособаяфраза")
	s.requestReconcile()
	waitIndex(t, func() bool {
		newer, _ := s.Resolve(t.Context(), "Индекс.md", "Новый", true)
		older, _ := s.Resolve(t.Context(), "Индекс.md", "Старый", true)
		return older.State == "missing" && newer.State == "resolved" && len(newer.Candidates) == 1 && newer.Candidates[0].Path == to
	})
	other, otherHome := indexedFixture(t, false)
	writeNote(t, other, "Профиль.md", "другой-профиль-999")
	s.Close()
	s2 := Start(t.Context(), "second", otherHome, other.IndexSource(), nil)
	t.Cleanup(s2.Close)
	ready(t, s2)
	if got := hits(t, s2, "особаяфраза"); len(got) != 0 {
		t.Fatalf("old session leaked into search: %+v", got)
	}
	if got := hits(t, s2, "другой-профиль-999"); len(got) != 1 {
		t.Fatalf("second profile not indexed: %+v", got)
	}
}

type gatedSource struct {
	vault.IndexSource
	pause   atomic.Bool
	waiting chan struct{}
}

func (s *gatedSource) Enumerate(ctx context.Context, relative string, watch func(string), visit func(vault.IndexEntry) error) error {
	if relative == "." && s.pause.Swap(false) {
		s.waiting <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
	return s.IndexSource.Enumerate(ctx, relative, watch, visit)
}

func TestCancelRebuildPreservesReader(t *testing.T) {
	w, home := indexedFixture(t, true)
	source := &gatedSource{IndexSource: w.IndexSource(), waiting: make(chan struct{}, 1)}
	terminal := make(chan Status, 16)
	s := Start(t.Context(), "cancel", home, source, func(event Event) {
		if !event.Data.Running {
			select {
			case terminal <- event.Data:
			default:
			}
		}
	})
	t.Cleanup(s.Close)
	ready(t, s)
	source.pause.Store(true)
	job, err := s.Rebuild()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-source.waiting:
	case <-time.After(5 * time.Second):
		t.Fatal("rebuild did not reach scan")
	}
	if items := hits(t, s, "event_id"); len(items) != 1 {
		t.Fatalf("previous index unavailable during rebuild: %+v", items)
	}
	if err := s.Cancel(job.JobID); err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool {
		select {
		case status := <-terminal:
			if status.JobID != job.JobID {
				return false
			}
			if status.State != "cancelled" || !status.Available {
				t.Fatalf("incorrect cancelled state: %+v", status)
			}
			return true
		default:
			return false
		}
	})
	if items := hits(t, s, "event_id"); len(items) != 1 {
		t.Fatalf("previous index unavailable after cancel: %+v", items)
	}
	if _, err := os.Stat(filepath.Join(home, "index-active.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("cancel published a generation: %v", err)
	}
}
