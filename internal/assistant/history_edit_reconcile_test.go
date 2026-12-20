package assistant

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

type testEditFile struct {
	raw      []byte
	identity string
	revision string
	readOnly bool
}

type testEditWorkspace struct {
	files   map[string]testEditFile
	restore int
}

func (w *testEditWorkspace) Lookup(relative string) (vault.Node, error) {
	file, ok := w.files[relative]
	if !ok {
		return vault.Node{}, vault.ErrStaleNode
	}
	_ = file
	return vault.Node{ID: "id:" + relative, Path: relative, Name: relative, Kind: "note"}, nil
}

func (w *testEditWorkspace) Inspect(id string) (vault.FileInspection, error) {
	relative := strings.TrimPrefix(id, "id:")
	file, ok := w.files[relative]
	if !ok {
		return vault.FileInspection{}, vault.ErrStaleNode
	}
	return vault.FileInspection{FileID: id, Path: relative, Identity: file.identity, Revision: file.revision,
		Text: string(file.raw), Raw: file.raw, ReadOnly: file.readOnly}, nil
}

func (w *testEditWorkspace) Restore(context.Context, vault.RestoreInput) (vault.Receipt, error) {
	w.restore++
	return vault.Receipt{}, vault.ErrOperation
}

func TestEditReconcileInterruptedAttemptsWithoutRewriting(t *testing.T) {
	historyDir := t.TempDir()
	vaultID := uuid.NewString()
	workspace := &testEditWorkspace{files: map[string]testEditFile{}}
	profiles := NewProfiles(t.TempDir(), vaultID)
	profiles.secrets = testCredentialStore{}
	s := New(t.Context(), "test", profiles, mapFiles{}, nil, nil, nil, nil, nil,
		WithHistory(historyDir, vaultID, "root-reconcile"), WithWorkspaceAccess(workspace))
	t.Cleanup(s.Close)
	ctx := context.Background()
	chat, err := s.store.CreateChat(ctx, "Правки")
	if err != nil {
		t.Fatal(err)
	}
	requestID := uuid.NewString()
	if _, err := s.store.StartExchange(ctx, ExchangeStart{ChatID: chat.ID, RequestID: requestID, Question: "Правка",
		Mode: ModeEdit, Model: "test", Provider: LocalProfile, Total: 1,
		Sources: []Source{{ID: "S1", Path: "Заметки/А.md", Text: "текст", Revision: "sha256:" + strings.Repeat("1", 64),
			FirstLine: 1, LastLine: 1, Column: 1, EndColumn: 2}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.FinishExchange(ctx, ExchangeFinish{RequestID: requestID, Seq: 1, Text: "ok", Status: "complete",
		FinishReason: "stop"}); err != nil {
		t.Fatal(err)
	}
	beforeRaw := []byte("исходный текст\n")
	afterRaw := []byte("новый текст\n")
	thirdRaw := []byte("посторонний текст\n")
	workspace.files["Заметки/Перед.md"] = testEditFile{raw: beforeRaw, identity: "id-before", revision: "rev-before"}
	workspace.files["Заметки/После.md"] = testEditFile{raw: afterRaw, identity: "id-after", revision: "rev-after"}
	workspace.files["Заметки/Третье.md"] = testEditFile{raw: thirdRaw, identity: "id-third", revision: "rev-third"}
	prepare := func(attemptID, path, beforeRev, expectedRev string) {
		t.Helper()
		existing, status, _, err := s.CreateEditAttempt(attemptID, requestID)
		if err != nil || existing || status != "preparing" {
			t.Fatalf("create attempt: existing=%t status=%s err=%v", existing, status, err)
		}
		if err := s.StorePreparedEdit(PreparedEdit{OperationID: attemptID, SaveOperationID: uuid.NewString(),
			Path: path, PathKey: strings.ToLower(path), BeforeIdentity: "id-" + strings.TrimSuffix(path, ".md"),
			BeforeRevision: beforeRev, ExpectedRevision: expectedRev, BeforeText: string(beforeRaw), AfterText: string(afterRaw),
			SourceBytes: beforeRaw}); err != nil {
			t.Fatal(err)
		}
	}
	beforeID, afterID, thirdID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	prepare(beforeID, "Заметки/Перед.md", "rev-before", "rev-expected")
	prepare(afterID, "Заметки/После.md", "rev-before", "rev-after")
	prepare(thirdID, "Заметки/Третье.md", "rev-before", "rev-expected")
	if _, _, _, err := s.CreateEditAttempt(beforeID, uuid.NewString()); !errors.Is(err, ErrHistoryConflict) {
		t.Fatalf("same confirmation id reused by another answer: %v", err)
	}
	if err := s.ReconcileEditOperations(); err != nil {
		t.Fatal(err)
	}
	if workspace.restore != 0 {
		t.Fatalf("reconciliation rewrote files: %d", workspace.restore)
	}
	// Loss before replace: no user-visible operation and no file record remain.
	ops, err := s.EditOperations(requestID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 {
		t.Fatalf("operations after reconcile=%+v", ops)
	}
	byID := map[string]EditOperation{}
	for _, op := range ops {
		byID[op.ID] = op
	}
	if byID[beforeID].ID != "" {
		t.Fatalf("loss before replace created fake operation: %+v", byID[beforeID])
	}
	if after := byID[afterID]; after.Status != "active" || len(after.Files) != 1 ||
		after.Files[0].Path != "Заметки/После.md" || after.Files[0].Status != "applied" {
		t.Fatalf("after replace operation=%+v", after)
	}
	if third := byID[thirdID]; third.Status != "uncertain" || len(third.Files) != 1 || third.Files[0].Status != "uncertain" {
		t.Fatalf("ambiguous operation=%+v", third)
	}
	resultsBefore, err := s.store.editResults(ctx, beforeID)
	if err != nil || len(resultsBefore) != 1 || resultsBefore[0].Code != "WRITE_NOT_CONFIRMED" {
		t.Fatalf("before replace results=%+v err=%v", resultsBefore, err)
	}
	resultsAfter, err := s.store.editResults(ctx, afterID)
	if err != nil || len(resultsAfter) != 1 || resultsAfter[0].Status != "applied" {
		t.Fatalf("after replace results=%+v err=%v", resultsAfter, err)
	}
	uncertain, _, err := s.store.getEditOperation(ctx, thirdID)
	if err != nil || uncertain.Status != "uncertain" || len(uncertain.Files) != 1 || uncertain.Files[0].Status != "uncertain" {
		t.Fatalf("ambiguous operation=%+v err=%v", uncertain, err)
	}
	// Deletion is blocked while an ambiguous write requires reconciliation.
	if err := s.DeleteChat(chat.ID); !errors.Is(err, ErrChatBusy) {
		t.Fatalf("delete with uncertain edit: %v", err)
	}
	// Reopening repeats reconciliation idempotently and never duplicates records.
	s.Close()
	reopened := New(context.Background(), "test2", profiles, mapFiles{}, nil, nil, nil, nil, nil,
		WithHistory(historyDir, vaultID, "root-reconcile"), WithWorkspaceAccess(workspace))
	t.Cleanup(reopened.Close)
	if err := reopened.ReconcileEditOperations(); err != nil {
		t.Fatal(err)
	}
	opsAgain, err := reopened.EditOperations(requestID)
	if err != nil || len(opsAgain) != 2 || workspace.restore != 0 {
		t.Fatalf("second reconcile ops=%+v err=%v restore=%d", opsAgain, err, workspace.restore)
	}
	// Third-party content becoming equal to expected is confirmed once, never written.
	workspace.files["Заметки/Третье.md"] = testEditFile{raw: afterRaw, identity: "id-third", revision: "rev-expected"}
	if err := reopened.ReconcileEditOperations(); err != nil {
		t.Fatal(err)
	}
	ops, err = reopened.EditOperations(requestID)
	if err != nil || len(ops) != 2 || workspace.restore != 0 {
		t.Fatalf("confirmed third-party expected state ops=%+v err=%v", ops, err)
	}
	foundThirdActive := false
	for _, op := range ops {
		if op.ID == thirdID && op.Status == "active" {
			foundThirdActive = true
		}
	}
	if !foundThirdActive {
		t.Fatalf("third operation not confirmed active: %+v", ops)
	}
	_ = time.Now
}
