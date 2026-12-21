package index

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/bases"
	"atlas/internal/document"
	"atlas/internal/testutil"
	"atlas/internal/vault"
)

func copyFCD(t *testing.T) (*vault.Workspace, string) {
	t.Helper()
	root, home := t.TempDir(), testutil.TempProfile(t)
	if err := os.CopyFS(root, os.DirFS("../../tests/fixtures/fcd")); err != nil {
		t.Fatal(err)
	}
	workspace, err := vault.Open(root, "fcd-test", home)
	if err != nil {
		t.Fatal(err)
	}
	return workspace, home
}

func TestBasesFCDRegistryAndBoundaries(t *testing.T) {
	w, home := copyFCD(t)
	writeNote(t, w, "Systems/FCD/Sub/data-loader.md", "---\nname: nested-loader\ntype: microservice\nlanguage: Go\ndatabase: PostgreSQL\nrps: 50000\nstatus: production\n---\n# Nested\n")
	writeNote(t, w, "Systems/FCD-old/legacy-loader.md", "---\nname: legacy-loader\ntype: microservice\nlanguage: Java\ndatabase: PostgreSQL\nrps: 100000\nstatus: production\n---\n# Legacy\n")
	s := Start(t.Context(), "bases", home, w.IndexSource(), nil)
	t.Cleanup(s.Close)
	ready(t, s)

	query, err := bases.Parse("FROM \"Systems/FCD\"\nWHERE type = \"microservice\"\n  AND status = \"production\"\nSELECT name, language, database, rps\nORDER BY rps DESC")
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.BasesPage(t.Context(), query, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 3 || page.Partial {
		t.Fatalf("rows: %+v partial=%v", page.Rows, page.Partial)
	}
	got := []string{page.Rows[0].Path, page.Rows[1].Path, page.Rows[2].Path}
	want := []string{"Systems/FCD/Sub/data-loader.md", "Systems/FCD/data-loader.md", "Systems/FCD/composite-builder.md"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("paths/order: %v want %v", got, want)
	}
	if page.Rows[1].Values[3].Text != "40000" || page.Generation == 0 || page.Columns[0].Key != "name" {
		t.Fatalf("typed values: %+v generation=%d", page.Rows[1], page.Generation)
	}
	// A similarly prefixed neighbouring folder is not included by FROM "Systems/FCD".
	for _, row := range page.Rows {
		if strings.HasPrefix(row.Path, "Systems/FCD-old") {
			t.Fatalf("neighbour prefix leaked: %q", row.Path)
		}
	}
	rootQuery, _ := bases.Parse(`FROM "." WHERE name = "legacy-loader" SELECT name, rps`)
	rootPage, err := s.BasesPage(t.Context(), rootQuery, "", "")
	if err != nil || len(rootPage.Rows) != 1 || rootPage.Rows[0].Path != "Systems/FCD-old/legacy-loader.md" {
		t.Fatalf("root scope: %+v %v", rootPage.Rows, err)
	}
	// Non-existent scopes simply produce no rows at SQL level; Workspace rejects them in the app.
	missing, _ := bases.Parse(`FROM "Systems/Нет" SELECT name`)
	missingPage, err := s.BasesPage(t.Context(), missing, "", "")
	if err != nil || len(missingPage.Rows) != 0 {
		t.Fatalf("missing scope: %+v %v", missingPage.Rows, err)
	}
	// Discovery keys are isolated by the same folder boundary.
	keys, err := s.BasesKeys(t.Context(), "Systems/FCD")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, key := range keys {
		if key == "review_on" {
			found = true
		}
	}
	if !found {
		t.Fatalf("keys missing review_on: %v", keys)
	}
	oldKeys, err := s.BasesKeys(t.Context(), "Systems/FCD-old")
	if err != nil || len(oldKeys) == 0 {
		t.Fatalf("old keys: %v %v", oldKeys, err)
	}
	for _, key := range oldKeys {
		if key == "review_on" {
			t.Fatalf("keys leaked from neighbour folder: %v", oldKeys)
		}
	}
}

func TestBasesQueriesUseCommittedIndexAndStaleCursor(t *testing.T) {
	w, home := copyFCD(t)
	s := Start(t.Context(), "bases-update", home, w.IndexSource(), nil)
	t.Cleanup(s.Close)
	ready(t, s)
	// Create 150 notes so the table has two pages.
	for i := 0; i < 150; i++ {
		name := "Bulk/Note-" + string(rune('A'+i/26)) + string(rune('A'+i%26)) + ".md"
		writeNote(t, w, name, "---\nname: bulk\ntype: microservice\nstatus: production\nrps: 1\nreview_on: 2028-02-29\n---\n")
	}
	s.Reconcile()
	waitIndex(t, func() bool {
		q, _ := bases.Parse(`FROM "Bulk" SELECT name TOTALS COUNT(*)`)
		page, err := s.BasesPage(t.Context(), q, "", "")
		return err == nil && len(page.Totals) == 1 && page.Totals[0].Value.Text == "150"
	})
	query, _ := bases.Parse(`FROM "Bulk" SELECT name, rps ORDER BY name DESC TOTALS COUNT(*)`)
	first, err := s.BasesPage(t.Context(), query, "", "")
	if err != nil || !first.HasMore || first.NextCursor == "" || len(first.Rows) != 100 || first.Totals[0].Value.Text != "150" {
		t.Fatalf("first page: %+v %v", first, err)
	}
	second, err := s.BasesPage(t.Context(), query, first.NextCursor, "")
	if err != nil || second.HasMore || len(second.Rows) != 50 || second.Totals[0].Value.Text != "150" || second.Generation != first.Generation {
		t.Fatalf("second page: %+v %v", second, err)
	}
	// External edit changes the saved row and invalidates the old cursor.
	writeNote(t, w, "Bulk/Note-AA.md", "---\nname: changed\ntype: microservice\nstatus: production\nrps: 9\nreview_on: 2028-02-29\n---\n")
	waitIndex(t, func() bool {
		page, err := s.BasesPage(t.Context(), query, "", "")
		return err == nil && len(page.Rows) == 100 && page.Rows[0].Values[0].Text == "changed"
	})
	if _, err := s.BasesPage(t.Context(), query, first.NextCursor, ""); !errors.Is(err, ErrCursor) {
		t.Fatalf("stale cursor accepted: %v", err)
	}
}

func TestBasePropertiesAtomicReplacementRollbackAndRemoval(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "bases.sqlite")
	catalogue, err := openStore(t.Context(), filename)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = catalogue.close() })
	first := document.Parse("Note.md", "md", []byte("---\ntype: service\nrps: 40000\nowner: team\n---\n# Note\noldterm"))
	first.Revision = "sha256:first"
	if err := catalogue.apply(t.Context(), []change{{path: first.Path, snapshot: &first}}, 1, false); err != nil {
		t.Fatal(err)
	}
	countRows := func() (count int) {
		t.Helper()
		if err := catalogue.reader.QueryRow("SELECT count(*) FROM base_properties").Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if count := countRows(); count != 3 {
		t.Fatalf("initial properties: %d", count)
	}
	// Update one key, rename owner to team_owner, add a list and remove type.
	second := document.Parse("Note.md", "md", []byte("---\nrps: 42000\nteam_owner: team\ntags: [a, b]\n---\n# Note\nnewterm"))
	second.Revision = "sha256:second"
	if err := catalogue.apply(t.Context(), []change{{path: second.Path, snapshot: &second}}, 2, true); err != nil {
		t.Fatal(err)
	}
	rows, err := catalogue.reader.Query("SELECT key,kind,value FROM base_properties ORDER BY key")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for rows.Next() {
		var key, kind, value string
		if err := rows.Scan(&key, &kind, &value); err != nil {
			t.Fatal(err)
		}
		got[key] = kind + ":" + value
	}
	rows.Close()
	if len(got) != 3 || got["rps"] != "number:42000" || got["team_owner"] != "string:team" ||
		got["tags"] != `list:[{"kind":"string","text":"a"},{"kind":"string","text":"b"}]` {
		t.Fatalf("updated properties: %+v", got)
	}
	// A snapshot with an invalid property kind must roll back the whole transaction:
	// files, chunks/FTS, tags, links and base_properties keep the previous revision.
	broken := second
	broken.Revision = "sha256:broken"
	broken.BaseProperties = map[string]document.PropertyValue{"rps": {Kind: "bogus", Text: "1"}}
	broken.Text = "# Note\nrollbackterm"
	if err := catalogue.apply(t.Context(), []change{{path: broken.Path, snapshot: &broken}}, 3, true); err == nil {
		t.Fatal("invalid property kind was accepted")
	}
	var revision string
	if err := catalogue.reader.QueryRow("SELECT revision FROM files WHERE path=?", broken.Path).Scan(&revision); err != nil || revision != "sha256:second" {
		t.Fatalf("file revision after rollback: %q %v", revision, err)
	}
	if count := countRows(); count != 3 {
		t.Fatalf("properties after rollback: %d", count)
	}
	var body string
	if err := catalogue.reader.QueryRow("SELECT body FROM chunks WHERE file_id=(SELECT id FROM files WHERE path=?) AND ordinal=0", broken.Path).Scan(&body); err != nil || !strings.Contains(body, "newterm") {
		t.Fatalf("chunk body after rollback: %q %v", body, err)
	}
	// Deleting the file cascades through base_properties.
	if err := catalogue.apply(t.Context(), []change{{path: broken.Path, state: "delete"}}, 4, true); err != nil {
		t.Fatal(err)
	}
	if count := countRows(); count != 0 {
		t.Fatalf("properties after delete: %d", count)
	}
}

func createV1Database(t *testing.T, filename string, withRows bool) {
	t.Helper()
	db, err := sql.Open("sqlite", filename)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	if withRows {
		if _, err := db.Exec(`INSERT INTO files(path,path_key,norm_path,name_key,basename_key,kind,extension,title,status_key,
			bytes,mtime_ns,revision,meta_json,state,seen_generation,error_code)
			VALUES('Old.md','old.md','old.md','old.md','old','md','md','Old','',10,1,'sha256:old','{}','ready',1,NULL)`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO chunks(file_id,ordinal,title,heading,path,body,first_line,last_line,chunk_hash)
			VALUES(1,0,'Old','','Old.md','oldbody',1,1,'h')`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLegacyV1IndexBuildsSeparateV2Generation(t *testing.T) {
	w, home := copyFCD(t)
	createV1Database(t, filepath.Join(home, "index.sqlite"), true)
	s := Start(t.Context(), "legacy", home, w.IndexSource(), nil)
	t.Cleanup(s.Close)
	ready(t, s)
	var pointer databasePointer
	if err := vault.ReadJSON(filepath.Join(home, "index-active.json"), &pointer); err != nil {
		t.Fatal(err)
	}
	if pointer.Active == "index.sqlite" || pointer.Previous != "index.sqlite" {
		t.Fatalf("pointer after migration: %+v", pointer)
	}
	oldDB, err := sql.Open("sqlite", filepath.Join(home, "index.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	var oldVersion, oldFiles int
	var oldRevision string
	if err := oldDB.QueryRow("PRAGMA user_version").Scan(&oldVersion); err != nil || oldVersion != 1 {
		t.Fatalf("v1 user_version=%d err=%v", oldVersion, err)
	}
	if err := oldDB.QueryRow("SELECT count(*),coalesce(max(revision),'') FROM files").Scan(&oldFiles, &oldRevision); err != nil || oldFiles != 1 || oldRevision != "sha256:old" {
		t.Fatalf("v1 data changed: %d %q %v", oldFiles, oldRevision, err)
	}
	oldDB.Close()
	// The new generation has v2 schema and FCD properties.
	db, err := sql.Open("sqlite", filepath.Join(home, pointer.Active))
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 2 {
		t.Fatalf("v2 user_version=%d err=%v", version, err)
	}
	db.Close()
	query, _ := bases.Parse(`FROM "Systems/FCD" WHERE type = "microservice" AND status = "production" SELECT name ORDER BY rps DESC`)
	page, err := s.BasesPage(t.Context(), query, "", "")
	if err != nil || len(page.Rows) != 2 || page.Rows[0].Values[0].Text != "data-loader" {
		t.Fatalf("bases after migration: %+v %v", page.Rows, err)
	}
	if items := hits(t, s, "oldbody"); len(items) != 0 {
		t.Fatalf("stale v1 content survived migration: %+v", items)
	}
}

func TestLegacyEmptyV1IsUpgradedAndUnknownSchemaRefused(t *testing.T) {
	w, home := copyFCD(t)
	createV1Database(t, filepath.Join(home, "index.sqlite"), false)
	s := Start(t.Context(), "legacy-empty", home, w.IndexSource(), nil)
	ready(t, s)
	status, _ := s.Status("")
	if !status.Available || status.Code != "" || status.Generation == 0 {
		t.Fatalf("empty v1 status: %+v", status)
	}
	s.Close()

	otherRoot, otherHome := t.TempDir(), testutil.TempProfile(t)
	workspace, err := vault.Open(otherRoot, "unknown-schema", otherHome)
	if err != nil {
		t.Fatal(err)
	}
	unknownPath := filepath.Join(otherHome, "index.sqlite")
	db, err := sql.Open("sqlite", unknownPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version=99"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	before, _ := os.ReadFile(unknownPath)
	unknown := Start(t.Context(), "unknown", otherHome, workspace.IndexSource(), nil)
	waitIndex(t, func() bool {
		status, _ := unknown.Status("")
		return !status.Running && status.State == "error"
	})
	status, _ = unknown.Status("")
	if status.Code != "INDEX_SCHEMA" || status.Available {
		t.Fatalf("unknown schema status: %+v", status)
	}
	if _, err := unknown.Rebuild(); !errors.Is(err, ErrSchema) {
		t.Fatalf("unknown schema rebuild not refused: %v", err)
	}
	unknown.Close()
	after, _ := os.ReadFile(unknownPath)
	if string(after) != string(before) {
		t.Fatal("unknown schema database was modified")
	}
}

func TestBasesReadDuringLegacyRebuildIsUnavailableOrUpgrading(t *testing.T) {
	w, home := copyFCD(t)
	createV1Database(t, filepath.Join(home, "index.sqlite"), true)
	s := Start(t.Context(), "legacy-upgrade", home, w.IndexSource(), nil)
	t.Cleanup(s.Close)
	// Immediately after start the v1 generation may still be active; any Bases
	// read must report upgrade in progress rather than v1 data, and after ready
	// must return v2 rows.
	q, _ := bases.Parse(`FROM "Systems/FCD" SELECT name`)
	deadline := t.Context()
	_ = deadline
	for i := 0; i < 200; i++ {
		page, err := s.BasesPage(t.Context(), q, "", "")
		if errors.Is(err, ErrUpgrade) {
			continue
		}
		if err == nil && len(page.Rows) > 0 {
			return
		}
		if err != nil && !errors.Is(err, ErrBusy) && !errors.Is(err, ErrDisabled) {
			t.Fatalf("unexpected pre-upgrade error: %v", err)
		}
		waitIndex(t, func() bool {
			status, _ := s.Status("")
			return !status.Running
		})
		page, err = s.BasesPage(t.Context(), q, "", "")
		if err != nil || len(page.Rows) == 0 {
			t.Fatalf("bases after upgrade: %+v %v", page, err)
		}
		return
	}
	t.Fatal("upgrade never settled")
}
