package assistant

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func historyTestClock() func() time.Time {
	now := time.Unix(1_800_000_000, 0)
	return func() time.Time {
		now = now.Add(time.Millisecond)
		return now
	}
}

func TestHistoryProfileMigrationsPragmasAndRollback(t *testing.T) {
	t.Run("empty and legacy profile reopen", func(t *testing.T) {
		dir := t.TempDir()
		legacy := filepath.Join(dir, "index.sqlite")
		if err := os.WriteFile(legacy, []byte("legacy-index-bytes"), 0600); err != nil {
			t.Fatal(err)
		}
		identity := historyIdentity{vaultID: uuid.NewString(), rootIdentity: "root-1"}
		store, err := openHistory(historyPath(dir), identity, historyTestClock())
		if err != nil {
			t.Fatal(err)
		}
		// Each connection gets both pragmas from the DSN.
		second, err := sql.Open("sqlite", historyDSN(historyPath(dir)))
		if err != nil {
			t.Fatal(err)
		}
		defer second.Close()
		var foreign, timeout int
		if err := second.QueryRow("PRAGMA foreign_keys").Scan(&foreign); err != nil || foreign != 1 {
			t.Fatalf("foreign_keys=%d err=%v", foreign, err)
		}
		if err := second.QueryRow("PRAGMA busy_timeout").Scan(&timeout); err != nil || timeout != 3000 {
			t.Fatalf("busy_timeout=%d err=%v", timeout, err)
		}
		chat, err := store.CreateChat(t.Context(), "Первый чат")
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		again, err := openHistory(historyPath(dir), identity, historyTestClock())
		if err != nil {
			t.Fatal(err)
		}
		got, err := again.GetChat(t.Context(), chat.ID)
		if err != nil || got.Title != "Первый чат" || got.Version != chat.Version {
			t.Fatalf("reopened chat=%+v err=%v", got, err)
		}
		if err := again.Close(); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(legacy); err != nil || string(data) != "legacy-index-bytes" {
			t.Fatalf("legacy profile file changed: %q %v", data, err)
		}
	})

	t.Run("failed migration rolls back", func(t *testing.T) {
		dir := t.TempDir()
		identity := historyIdentity{vaultID: uuid.NewString(), rootIdentity: "root-2"}
		hooks := &historyHooks{beforeMigrationCommit: func() error { return errors.New("synthetic migration failure") }}
		if _, err := openHistory(historyPath(dir), identity, nil, withHistoryHooks(hooks)); err == nil {
			t.Fatal("migration unexpectedly committed")
		}
		db, err := sql.Open("sqlite", historyDSN(historyPath(dir)))
		if err != nil {
			t.Fatal(err)
		}
		var version, objects int
		if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT count(*) FROM sqlite_master").Scan(&objects); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		if version != 0 || objects != 0 {
			t.Fatalf("failed migration left version=%d objects=%d", version, objects)
		}
		// A subsequent open completes the migration normally.
		store, err := openHistory(historyPath(dir), identity, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("unknown version and foreign identity refuse without changing bytes", func(t *testing.T) {
		dir := t.TempDir()
		identity := historyIdentity{vaultID: uuid.NewString(), rootIdentity: "root-3"}
		store, err := openHistory(historyPath(dir), identity, historyTestClock())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.CreateChat(t.Context(), "Сохранённый чат"); err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := openHistory(historyPath(dir), historyIdentity{vaultID: uuid.NewString(), rootIdentity: "root-3"}, nil); !errors.Is(err, ErrHistoryIdentity) {
			t.Fatalf("foreign vault: %v", err)
		}
		if _, err := openHistory(historyPath(dir), historyIdentity{vaultID: identity.vaultID, rootIdentity: "other-root"}, nil); !errors.Is(err, ErrHistoryIdentity) {
			t.Fatalf("changed root: %v", err)
		}
		db, err := sql.Open("sqlite", historyDSN(historyPath(dir)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("PRAGMA user_version=99"); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		// Force a checkpointed database so byte comparisons are deterministic.
		raw, err := os.ReadFile(historyPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		before := sha256.Sum256(raw)
		if _, err := openHistory(historyPath(dir), identity, nil); !errors.Is(err, ErrHistorySchema) {
			t.Fatalf("unknown version: %v", err)
		}
		raw, err = os.ReadFile(historyPath(dir))
		if err != nil {
			t.Fatal(err)
		}
		if sha256.Sum256(raw) != before {
			t.Fatal("unknown version open modified the database bytes")
		}
		if _, err := openHistory(historyPath(dir), identity, nil); !errors.Is(err, ErrHistorySchema) {
			t.Fatal("reopening newer schema did not refuse")
		}
	})
}

func TestHistoryChatsPaginationFTSAndDeletion(t *testing.T) {
	dir := t.TempDir()
	identity := historyIdentity{vaultID: uuid.NewString(), rootIdentity: "root-pages"}
	store, err := openHistory(historyPath(dir), identity, historyTestClock())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	// index.sqlite is independent and may be removed without affecting history.
	if err := os.WriteFile(filepath.Join(dir, "index.sqlite"), []byte("index"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := store.CreateChat(ctx, "Первый чат")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.CreateChat(ctx, "Второй чат")
	if err != nil {
		t.Fatal(err)
	}
	third, err := store.CreateChat(ctx, "Третий чат")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.RenameChat(ctx, first.ID, "Архив квантов", first.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RenameChat(ctx, first.ID, "Не должно примениться", first.Version); !errors.Is(err, ErrHistoryConflict) {
		t.Fatalf("stale rename: %v", err)
	}
	pinned, err := store.SetChatPinned(ctx, first.ID, true, 0)
	if err != nil || !pinned.Pinned {
		t.Fatalf("pin chat=%+v err=%v", pinned, err)
	}
	page1, err := store.ListChats(ctx, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Chats) != 2 || page1.Chats[0].ID != first.ID || page1.NextCursor == "" {
		t.Fatalf("first chat page=%+v", page1)
	}
	page2, err := store.ListChats(ctx, page1.NextCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Chats) != 1 || page2.NextCursor != "" {
		t.Fatalf("second chat page=%+v", page2)
	}
	seen := map[string]bool{page1.Chats[0].ID: true, page1.Chats[1].ID: true, page2.Chats[0].ID: true}
	if !seen[second.ID] || !seen[third.ID] {
		t.Fatalf("pagination lost chats: %+v %+v", page1, page2)
	}
	// Insert five exchanges with Cyrillic and special characters.
	var requestIDs []string
	for i := 0; i < 5; i++ {
		requestID := uuid.NewString()
		requestIDs = append(requestIDs, requestID)
		question := "Вопрос про квантовый спектр " + string(rune('А'+i)) + ` "кавычки" * - % :`
		answer := "Ответ про интерференцию " + string(rune('А'+i))
		if _, err := store.StartExchange(ctx, ExchangeStart{ChatID: first.ID, RequestID: requestID, Question: question,
			Mode: ModeQuestion, Model: "model", Provider: LocalProfile, Sources: []Source{{ID: "S1", Path: "Заметки/А.md",
				Text: "точный текст", Revision: "sha256:" + strings.Repeat("a", 64), FirstLine: 1, LastLine: 1, Column: 1,
				EndColumn: 2}}, Total: 1}); err != nil {
			t.Fatal(err)
		}
		if err := store.UpdateExchangeProgress(ctx, requestID, 1, "Промежуточный "+string(rune('А'+i))); err != nil {
			t.Fatal(err)
		}
		if err := store.FinishExchange(ctx, ExchangeFinish{RequestID: requestID, Seq: 2, Text: answer, Status: "complete",
			FinishReason: "stop", CitedIDs: []string{"S1"}, UnknownIDs: []string{}}); err != nil {
			t.Fatal(err)
		}
	}
	// Page boundaries: newest page first, chronological inside page.
	p1, err := store.ListExchanges(ctx, first.ID, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Exchanges) != 2 || p1.Exchanges[0].Ordinal != 4 || p1.Exchanges[1].Ordinal != 5 || p1.NextCursor == "" {
		t.Fatalf("exchange page1=%+v", p1)
	}
	p2, err := store.ListExchanges(ctx, first.ID, p1.NextCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Exchanges) != 2 || p2.Exchanges[0].Ordinal != 2 || p2.Exchanges[1].Ordinal != 3 || p2.NextCursor == "" {
		t.Fatalf("exchange page2=%+v", p2)
	}
	p3, err := store.ListExchanges(ctx, first.ID, p2.NextCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(p3.Exchanges) != 1 || p3.Exchanges[0].Ordinal != 1 || p3.NextCursor != "" {
		t.Fatalf("exchange page3=%+v", p3)
	}
	// Search is local FTS and updates with rename, answer update and rebuild.
	page, err := store.SearchChats(ctx, "интерференцию", "", 10)
	if err != nil || len(page.Hits) == 0 {
		t.Fatalf("answer search=%+v err=%v", page, err)
	}
	foundAnswer := false
	for _, hit := range page.Hits {
		if hit.Kind == "answer" && hit.RequestID == requestIDs[4] && hit.Ordinal == 5 {
			foundAnswer = true
		}
	}
	if !foundAnswer {
		t.Fatalf("answer search missed newest answer: %+v", page)
	}
	page, err = store.SearchChats(ctx, "Архив", "", 10)
	if err != nil || len(page.Hits) == 0 || page.Hits[0].Kind != "title" {
		t.Fatalf("rename search=%+v err=%v", page, err)
	}
	// Special characters are literals, never raw FTS operators.
	for _, query := range []string{`"кавычки" * - % :`, `OR AND NOT NEAR`, `квантовый -спектр`} {
		if _, err := store.SearchChats(ctx, query, "", 10); err != nil {
			t.Fatalf("literal query %q: %v", query, err)
		}
	}
	if err := store.rebuildFTS(ctx); err != nil {
		t.Fatal(err)
	}
	page, err = store.SearchChats(ctx, "интерференцию", "", 10)
	if err != nil || len(page.Hits) == 0 {
		t.Fatalf("search after rebuild=%+v err=%v", page, err)
	}
	if err := os.Remove(filepath.Join(dir, "index.sqlite")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetExchange(ctx, requestIDs[0]); err != nil {
		t.Fatalf("history depends on index.sqlite: %v", err)
	}
	// Delete removes chat, exchanges, FTS rows and feedback.
	if err := store.SetFeedback(ctx, FeedbackRecord{RequestID: requestIDs[0], SourceID: "S1", Kind: "source", Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteChat(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetExchange(ctx, requestIDs[0]); !errors.Is(err, ErrExchangeNotFound) {
		t.Fatalf("exchange survived chat delete: %v", err)
	}
	page, err = store.SearchChats(ctx, "интерференцию", "", 10)
	if err != nil || len(page.Hits) != 0 {
		t.Fatalf("deleted chat remained in FTS: %+v %v", page, err)
	}
	if _, err := store.ListChats(ctx, "", 10); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryStaleCursorAndQuestionPersistence(t *testing.T) {
	dir := t.TempDir()
	identity := historyIdentity{vaultID: uuid.NewString(), rootIdentity: "root-cursor"}
	store, err := openHistory(historyPath(dir), identity, historyTestClock())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if _, err := store.ListChats(ctx, "not-a-cursor", 10); !errors.Is(err, ErrHistoryCursor) {
		t.Fatalf("bad cursor: %v", err)
	}
	chat, err := store.CreateChat(ctx, historyDefaultTitle)
	if err != nil {
		t.Fatal(err)
	}
	requestID := uuid.NewString()
	start, err := store.StartExchange(ctx, ExchangeStart{ChatID: chat.ID, RequestID: requestID, Question: "Первый вопрос",
		Mode: ModeQuestion, Model: "model", Provider: LocalProfile, Total: 1, Sources: []Source{{ID: "S1", Path: "Заметки/А.md",
			Text: "текст", Revision: "r1", FirstLine: 1, LastLine: 1, Column: 1, EndColumn: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if start.Ordinal != 1 || start.Title != "Первый вопрос" {
		t.Fatalf("start exchange=%+v", start)
	}
	if err := store.UpdateExchangeProgress(ctx, requestID, 1, "часть"); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishExchange(ctx, ExchangeFinish{RequestID: requestID, Seq: 2, Text: "часть ответа", Status: "partial",
		FinishReason: "length", Code: "PROVIDER_STREAM"}); err != nil {
		t.Fatal(err)
	}
	// Second finish is an idempotent no-op.
	if err := store.FinishExchange(ctx, ExchangeFinish{RequestID: requestID, Seq: 3, Text: "другой", Status: "complete"}); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetExchange(ctx, requestID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Answer.Status != "partial" || got.Answer.Text != "часть ответа" || got.Answer.Code != "PROVIDER_STREAM" ||
		got.Answer.Mode != ModeQuestion || got.Plan.Model != "model" || len(got.Plan.Sources) != 1 {
		t.Fatalf("stored exchange=%+v", got)
	}
}
