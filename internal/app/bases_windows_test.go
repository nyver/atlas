package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/bases"
	"atlas/internal/testutil"
	"github.com/google/uuid"
)

func fcdApp(t *testing.T) (*App, SessionRef, string) {
	t.Helper()
	root, home := t.TempDir(), testutil.TempProfile(t)
	if err := os.CopyFS(root, os.DirFS("../../tests/fixtures/fcd")); err != nil {
		t.Fatal(err)
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	waitOverviewIndex(t, a, ref)
	return a, ref, root
}

func TestBasesBridgePageParseKeysAndScope(t *testing.T) {
	a, ref, _ := fcdApp(t)
	text := "FROM \"Systems/FCD\"\nWHERE type = \"microservice\"\n  AND status = \"production\"\nSELECT name, language, database, rps, rps * 60 AS rpm\nORDER BY rps DESC\nTOTALS COUNT(*), SUM(rps), AVG(rps)"
	parsed := require(t, a.ParseBases(BasesParseRequest{Text: text}))
	if parsed.View.Type != "TABLE" || !strings.Contains(parsed.Text, "rps * 60 AS rpm") || len(parsed.Columns) != 5 {
		t.Fatalf("parse response: %+v", parsed)
	}
	fromDefinition := require(t, a.ParseBases(BasesParseRequest{Definition: &parsed.Definition}))
	if fromDefinition.Text != parsed.Text {
		t.Fatalf("definition roundtrip changed text:\n%s\n%s", parsed.Text, fromDefinition.Text)
	}
	if bad := a.ParseBases(BasesParseRequest{Text: "FROM \"/abs\" SELECT name"}); bad.OK || bad.Error.Code != bases.CodeScope {
		t.Fatalf("absolute scope accepted: %+v", bad)
	}
	if bad := a.ParseBases(BasesParseRequest{Text: "FROM \"Systems/FCD\" WHERE rps = \"x\" SELECT name; SELECT name"}); bad.OK || bad.Error.Code != bases.CodeSyntax {
		t.Fatalf("syntax error not reported: %+v", bad)
	}
	keys := require(t, a.BasesKeys(BasesKeysRequest{SessionRef: ref, Folder: "Systems/FCD"}))
	joined := strings.Join(keys, ",")
	for _, key := range []string{"database", "language", "name", "review_on", "rps", "status", "type"} {
		if !strings.Contains(joined, key) {
			t.Fatalf("keys missing %q: %v", key, keys)
		}
	}
	if bad := a.BasesKeys(BasesKeysRequest{SessionRef: ref, Folder: "Systems/../FCD"}); bad.Error == nil || bad.Error.Code != bases.CodeScope {
		t.Fatalf("traversal keys accepted: %+v", bad)
	}
	page := require(t, a.BasesPage(BasesPageRequest{OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}, Query: text}))
	if len(page.Rows) != 2 || page.Rows[0].Path != "Systems/FCD/data-loader.md" || page.Rows[1].Path != "Systems/FCD/composite-builder.md" {
		t.Fatalf("FCD rows: %+v", page.Rows)
	}
	if page.Rows[0].FileID == "" || page.Partial || page.Generation == 0 || page.Rows[0].Revision == "" {
		t.Fatalf("registered targets/generation missing: %+v partial=%v generation=%d", page.Rows[0], page.Partial, page.Generation)
	}
	if page.Rows[0].Values[4].Text != "2400000" || page.Totals[0].Value.Text != "2" || page.Totals[1].Value.Text != "55000" || page.Totals[2].Value.Text != "27500" {
		t.Fatalf("formula/totals: %+v", page)
	}
	// The whole-vault scope works and a vanished folder gives a scope error,
	// never expanding to the rest of the vault.
	rootPage := require(t, a.BasesPage(BasesPageRequest{OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}, Query: `FROM "." WHERE name = "legacy-loader" SELECT name`}))
	if len(rootPage.Rows) != 1 || rootPage.Rows[0].Path != "Systems/FCD-old/legacy-loader.md" {
		t.Fatalf("root rows: %+v", rootPage.Rows)
	}
	missing := a.BasesPage(BasesPageRequest{OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}, Query: `FROM "Systems/Нет" SELECT name`})
	if missing.OK || missing.Error == nil || missing.Error.Code != bases.CodeScope {
		t.Fatalf("missing folder: %+v", missing)
	}
	if bad := a.BasesPage(BasesPageRequest{OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}, Query: `FROM "." SELECT name`, Cursor: "not-a-cursor"}); bad.Error == nil || bad.Error.Code != "INVALID_OPERATION" {
		t.Fatalf("bad cursor: %+v", bad)
	}
	// Closed session is rejected.
	require(t, a.CloseVault(ref))
	if closed := a.BasesPage(BasesPageRequest{OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}, Query: `FROM "." SELECT name`}); closed.OK || closed.Error == nil || closed.Error.Code != "SESSION_CLOSED" {
		t.Fatalf("closed session accepted: %+v", closed)
	}
}

func TestBasesSaveCellBridgeValidatesAndUpdatesIndex(t *testing.T) {
	a, ref, root := fcdApp(t)
	query := `FROM "Systems/FCD" WHERE type = "microservice" SELECT name, rps, rps * 60 AS rpm TOTALS SUM(rps)`
	page := require(t, a.BasesPage(BasesPageRequest{OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}, Query: query}))
	var target bases.OutputRow
	for _, row := range page.Rows {
		if row.Path == "Systems/FCD/data-loader.md" {
			target = row
		}
	}
	if target.FileID == "" {
		t.Fatalf("target not found: %+v", page.Rows)
	}
	// Computed formula is read-only; unknown session/key/malformed value are rejected.
	for _, bad := range []BasesCellRequest{
		{SessionRef: ref, OperationID: uuid.NewString(), Query: query, FileID: target.FileID, ExpectedRevision: target.Revision, Key: "rpm", Kind: "number", Value: "1"},
		{SessionRef: SessionRef{uuid.NewString()}, OperationID: uuid.NewString(), Query: query, FileID: target.FileID, ExpectedRevision: target.Revision, Key: "rps", Kind: "number", Value: "1"},
		{SessionRef: ref, OperationID: uuid.NewString(), Query: query, FileID: target.FileID, ExpectedRevision: target.Revision, Key: "rps", Kind: "number", Value: "NaN"},
		{SessionRef: ref, OperationID: uuid.NewString(), Query: query, FileID: uuid.NewString(), ExpectedRevision: target.Revision, Key: "rps", Kind: "number", Value: "42000"},
	} {
		if got := a.SaveBasesCell(bad); got.OK || got.Error == nil {
			t.Fatalf("invalid cell save accepted: %+v -> %+v", bad, got)
		}
	}
	operationID := uuid.NewString()
	req := BasesCellRequest{SessionRef: ref, OperationID: operationID, Query: query, FileID: target.FileID,
		ExpectedRevision: target.Revision, Key: "rps", Kind: "number", Value: "42000"}
	receipt := require(t, a.SaveBasesCell(req))
	if receipt.Revision == target.Revision || receipt.Revision == "" || receipt.FileID == "" {
		t.Fatalf("save receipt: %+v", receipt)
	}
	raw, err := os.ReadFile(filepath.Join(root, "Systems", "FCD", "data-loader.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "rps: 42000\r\n") && !strings.Contains(string(raw), "rps: 42000\n") {
		t.Fatalf("file not updated: %q", raw)
	}
	if !strings.Contains(string(raw), "status: production") || !strings.Contains(string(raw), "# Data Loader") {
		t.Fatalf("unrelated content changed: %q", raw)
	}
	// Replaying the same operation is idempotent and returns the same receipt.
	replay := require(t, a.SaveBasesCell(req))
	if replay.Revision != receipt.Revision {
		t.Fatalf("replay receipt changed: %+v vs %+v", replay, receipt)
	}
	// The index catches up and the refreshed page shows new values and totals.
	deadline := time.Now().Add(8 * time.Second)
	for {
		updated := require(t, a.BasesPage(BasesPageRequest{OverviewRequest: OverviewRequest{SessionRef: ref, RequestID: uuid.NewString()}, Query: query}))
		var loader *bases.OutputRow
		for index := range updated.Rows {
			if updated.Rows[index].Path == "Systems/FCD/data-loader.md" {
				loader = &updated.Rows[index]
			}
		}
		if len(updated.Rows) == 3 && loader != nil && loader.Values[1].Text == "42000" && updated.Totals[0].Value.Text == "65000" {
			if loader.Values[2].Text != "2520000" {
				t.Fatalf("formula not recalculated: %+v", *loader)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("index did not reflect property save: %+v", updated.Rows)
		}
		time.Sleep(30 * time.Millisecond)
	}
	// A fresh operation using the old revision conflicts and leaves the file.
	conflict := a.SaveBasesCell(BasesCellRequest{SessionRef: ref, OperationID: uuid.NewString(), Query: query,
		FileID: target.FileID, ExpectedRevision: target.Revision, Key: "rps", Kind: "number", Value: "1"})
	if conflict.OK || conflict.Error == nil || conflict.Error.Code != "REVISION_CONFLICT" {
		t.Fatalf("stale revision result: %+v", conflict)
	}
	if !strings.Contains(string(propertyReadFile(t, root, "Systems/FCD/data-loader.md")), "rps: 42000") {
		t.Fatal("conflicting save changed file")
	}
}

func propertyReadFile(t *testing.T, root, relative string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
