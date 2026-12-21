package assistant

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

func TestChatExportCompositionPrivacyProvenanceAndDestination(t *testing.T) {
	historyDir := t.TempDir()
	storageRoot := t.TempDir()
	rootDir := filepath.Join(storageRoot, "vault")
	profileDir := filepath.Join(storageRoot, "profile")
	if err := os.MkdirAll(rootDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(profileDir, 0700); err != nil {
		t.Fatal(err)
	}
	vaultID := uuid.NewString()
	privacy := func() (vault.PrivacyState, error) {
		return vault.PrivacyState{Folders: []vault.PrivacyEntry{{Path: "Личное", Identity: "id", Available: true}}}, nil
	}
	s := New(context.Background(), "export-session", NewProfiles(t.TempDir(), vaultID), mapFiles{}, nil, nil, nil, nil, nil,
		WithHistory(historyDir, vaultID, "root-export"), WithPrivacy(privacy), WithExportRoots(rootDir, profileDir))
	t.Cleanup(s.Close)
	ctx := context.Background()
	chat, err := s.store.CreateChat(ctx, historyDefaultTitle)
	if err != nil {
		t.Fatal(err)
	}
	add := func(question, answer string, path string, draft bool, contextIDs ...string) string {
		t.Helper()
		requestID := uuid.NewString()
		if _, err := s.store.StartExchange(ctx, ExchangeStart{ChatID: chat.ID, RequestID: requestID, Question: question,
			Mode: ModeQuestion, Model: "model/x", Provider: LocalProfile, Total: 1, ContextIDs: contextIDs,
			Sources: []Source{{ID: "S1", Path: path, Text: "SNAP-" + path, Revision: "sha256:" + strings.Repeat("a", 64),
				FirstLine: 1, LastLine: 2, Column: 1, EndColumn: 2, Draft: draft}}}); err != nil {
			t.Fatal(err)
		}
		if err := s.store.FinishExchange(ctx, ExchangeFinish{RequestID: requestID, Seq: 1, Text: answer, Status: "complete",
			FinishReason: "stop", CitedIDs: []string{"S1"}, UnknownIDs: []string{"S99"}}); err != nil {
			t.Fatal(err)
		}
		return requestID
	}
	// The automatic title limit may truncate the question on a space.
	add("PRIVATE"+strings.Repeat("x", 52)+" MARKER", "private answer", "Личное/В.md", false)
	privatePreview, err := s.PreviewChatExport(chat.ID)
	if err != nil || privatePreview.Excluded != 1 || privatePreview.Title != historyDefaultTitle ||
		strings.Contains(privatePreview.DefaultName, "PRIVATE") || strings.Contains(privatePreview.Markdown, "PRIVATE") {
		t.Fatalf("private first question exposed by auto title: %+v %v", privatePreview, err)
	}
	destinationPrivate := filepath.Join(t.TempDir(), privatePreview.DefaultName)
	if _, err := s.ConfirmChatExport(privatePreview.ExportID, destinationPrivate); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(destinationPrivate); err != nil || string(data) != privatePreview.Markdown {
		t.Fatalf("export differs from preview: %v", err)
	}
	chat, err = s.store.CreateChat(ctx, "Длинный <чат> & история")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		add("Публичный вопрос "+string(rune('А'+i)), "Публичный ответ <script>alert(1)</script> [S1].", "Заметки/А.md", false)
	}
	privateID := add("Секретный вопрос", "Секретный ответ", "Личное/В.md", false)
	add("Зависимый вопрос", "Зависимый ответ", "Заметки/А.md", false, privateID)
	add("Черновой вопрос", "Черновой ответ", "Заметки/Черновик.md", true)

	preview, err := s.PreviewChatExport(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Included != 5 || preview.Excluded != 3 || len(preview.Warnings) != 3 || preview.Bytes != len(preview.Markdown) {
		t.Fatalf("preview summary included=%d excluded=%d warnings=%v", preview.Included, preview.Excluded, preview.Warnings)
	}
	for _, leaked := range []string{"Секретный вопрос", "Секретный ответ", "Зависимый вопрос", "Черновой вопрос", "Личное/В.md", "SNAP-", "S99", chat.ID} {
		if leaked != "" && strings.Contains(preview.Markdown, leaked) {
			t.Fatalf("export leaked %q:\n%s", leaked, preview.Markdown)
		}
	}
	if !strings.Contains(preview.Markdown, "&lt;script&gt;") || strings.Contains(preview.Markdown, "<script>") {
		t.Fatalf("HTML was not escaped:\n%s", preview.Markdown)
	}
	if strings.Count(preview.Markdown, "> Обмен исключён:") != 3 {
		t.Fatalf("excluded placeholders missing:\n%s", preview.Markdown)
	}
	if !strings.Contains(preview.Markdown, "[S1]") || !strings.Contains(preview.Markdown, "Заметки/А.md") {
		t.Fatalf("citation label missing:\n%s", preview.Markdown)
	}
	// Composition change invalidates the preview.
	destination := filepath.Join(t.TempDir(), "chat.md")
	if _, err := s.store.RenameChat(ctx, chat.ID, "Новое имя <чата>", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmChatExport(preview.ExportID, destination); !errors.Is(err, ErrChatExportStale) {
		t.Fatalf("stale composition confirmed: %v", err)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatal("stale export created a file")
	}

	// Fresh preview; destination inside vault/profile is rejected and existing
	// files are never overwritten.
	preview, err = s.PreviewChatExport(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmChatExport(preview.ExportID, filepath.Join(rootDir, "inside.md")); !errors.Is(err, ErrChatExportDestination) {
		t.Fatalf("inside vault destination: %v", err)
	}
	preview, err = s.PreviewChatExport(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(t.TempDir(), "existing.md")
	if err := os.WriteFile(existing, []byte("чужой файл"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmChatExport(preview.ExportID, existing); !errors.Is(err, ErrChatExportNameTaken) {
		t.Fatalf("existing file overwritten: %v", err)
	}
	if data, _ := os.ReadFile(existing); string(data) != "чужой файл" {
		t.Fatal("existing file content changed")
	}
	// Successful save, then cancellation and size limits.
	preview, err = s.PreviewChatExport(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.ConfirmChatExport(preview.ExportID, destination)
	if err != nil || !saved.Saved || saved.Bytes != len(preview.Markdown) {
		t.Fatalf("confirm export=%+v err=%v", saved, err)
	}
	data, err := os.ReadFile(destination)
	if err != nil || string(data) != preview.Markdown {
		t.Fatalf("saved markdown differs: err=%v", err)
	}
	if _, err := s.ConfirmChatExport(preview.ExportID, filepath.Join(t.TempDir(), "again.md")); !errors.Is(err, ErrChatExportStale) {
		t.Fatalf("duplicate export confirmation: %v", err)
	}
	cancelled, err := s.PreviewChatExport(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.CancelChatExport(cancelled.ExportID)
	if _, err := s.ConfirmChatExport(cancelled.ExportID, filepath.Join(t.TempDir(), "cancelled.md")); !errors.Is(err, ErrChatExportStale) {
		t.Fatalf("cancelled preview confirmed: %v", err)
	}
	// A chat with no valid exchanges still previews with a warning and does not truncate.
	empty, err := s.store.CreateChat(ctx, "Пустой")
	if err != nil {
		t.Fatal(err)
	}
	emptyPreview, err := s.PreviewChatExport(empty.ID)
	if err != nil || emptyPreview.Included != 0 || len(emptyPreview.Warnings) == 0 {
		t.Fatalf("empty export preview=%+v err=%v", emptyPreview, err)
	}
	_ = add
}
