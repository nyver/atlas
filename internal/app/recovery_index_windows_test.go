package app

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"atlas/internal/index"
	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func TestT15RecoversDamagedGenerations(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	originals := snapshot(t, root)
	dialog := &testDialogs{directory: root}
	a := New(t.Context(), home, dialog, true)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	profile := RecentRequest{opened.VaultID}
	ref := SessionRef{opened.SessionID}
	wait := func(jobID string) index.Status {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			status := require(t, a.JobStatus(JobRequest{SessionRef: ref, JobID: jobID}))
			if !status.Running {
				return status
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("index operation timed out")
		return index.Status{}
	}
	event := func() SearchRequest {
		return SearchRequest{SessionRef: ref, Query: "event_id", Limit: 30, RequestID: uuid.NewString()}
	}
	verify := func() {
		t.Helper()
		if status := wait(""); !status.Available || status.Code != "" {
			t.Fatalf("index unavailable: %+v", status)
		}
		for query, path := range map[string]string{
			"pfin-events": "Заметки/Финансовый календарь.md", "event_id": "Заметки/Финансовый календарь.md",
			"\"Запрос окна\"": "Схемы/Запрос.puml", "tag:kafka Kafka": "Заметки/Уведомления.md",
			"status:Принято \"7 дней\"": "Заметки/ADR-007.md", "path:Схемы Alerting": "Схемы/Поток.mmd", "Контур": "Вложения/Контур.svg",
		} {
			req := event()
			req.Query = query
			items := require(t, a.Search(req)).Items
			found := false
			for _, item := range items[:min(3, len(items))] {
				found = found || item.Path == path
			}
			if !found {
				t.Fatalf("missing restored result %q for %q", path, query)
			}
		}
		hit := require(t, a.Search(event())).Items[0]
		jump := require(t, a.OpenIndexed(OpenIndexedRequest{
			FileRequest: FileRequest{ref, hit.FileID}, Revision: hit.Revision, SearchResult: true, Query: "event_id", Line: hit.Line,
		}))
		if jump.Line != 13 {
			t.Fatalf("unexpected restored line: %d", jump.Line)
		}
	}
	reopen := func() {
		t.Helper()
		opened = require(t, a.OpenRecent(profile)).Session
		ref = SessionRef{opened.SessionID}
	}
	verify()
	wait(require(t, a.RebuildIndex(ref)).JobID)
	require(t, a.CloseVault(ref))
	data := filepath.Join(home, "vaults", profile.VaultID)
	var pointer struct{ Active, Previous string }
	if err := vault.ReadJSON(filepath.Join(data, "index-active.json"), &pointer); err != nil {
		t.Fatal(err)
	}
	damage := func(name string) {
		t.Helper()
		path := filepath.Join(data, name)
		for _, suffix := range []string{"-wal", "-shm"} {
			if _, err := os.Stat(path + suffix); !os.IsNotExist(err) {
				t.Fatalf("test needs a closed generation: %v", err)
			}
		}
		if err := os.WriteFile(path, []byte("damaged synthetic SQLite"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	damage(pointer.Active)
	reopen()
	verify()
	require(t, a.CloseVault(ref))
	damage(pointer.Previous)
	reopen()
	if status := wait(""); status.Available || status.Code != "INDEX_CORRUPT" {
		t.Fatalf("incorrect status after loss of both generations: %+v", status)
	}
	if search := a.Search(event()); search.OK || search.Error.Code != "INDEX_CORRUPT" {
		t.Fatalf("incorrect search error after corruption: %+v", search)
	}
	require(t, a.ReadFile(FileRequest{ref, opened.InitialFileID}))
	wait(require(t, a.RebuildIndex(ref)).JobID)
	verify()
	require(t, a.CloseVault(ref))
	reopen()
	verify()
	require(t, a.CloseVault(ref))
	if !maps.Equal(originals, snapshot(t, root)) {
		t.Fatal("index recovery changed the original files")
	}
}
