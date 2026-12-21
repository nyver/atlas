package app

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"atlas/internal/assistant"
	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func TestAssistantHistoryRestartFeedbackSearchDeleteDiagnosticsAndForget(t *testing.T) {
	root := fixture(t)
	home := testutil.TempProfile(t)
	var calls atomic.Int32
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	editTransport(a, "Alerting запрашивает окно в 7 дней [S1].", &calls)
	start := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{start.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	status := require(t, a.HistoryStatus(ref))
	if !status.Available || !status.NoticeRequired || status.Chats != 0 {
		t.Fatalf("initial history status=%+v", status)
	}
	require(t, a.AcknowledgeHistoryNotice(ref))
	if again := require(t, a.HistoryStatus(ref)); again.NoticeRequired {
		t.Fatal("history notice was not acknowledged")
	}
	chat := require(t, a.NewChat(ref))
	if chat.Title != "Новый чат" {
		t.Fatalf("new chat=%+v", chat)
	}
	ask := func(question string) string {
		plan := require(t, a.PrepareQuestion(QuestionRequest{SessionRef: ref, ChatID: chat.ID, Question: question, Scope: "vault"}))
		if plan.ChatID != chat.ID {
			t.Fatalf("plan chat=%q want %q", plan.ChatID, chat.ID)
		}
		started := require(t, a.Send(planRequest(ref, plan)))
		answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
		if answer.Status != "complete" || answer.ChatID != chat.ID || started.ChatID != chat.ID {
			t.Fatalf("answer=%+v started=%+v", answer, started)
		}
		return started.RequestID
	}
	firstRequest := ask("Какое окно запрашивает Alerting?")
	secondRequest := ask("Где вычисляются экземпляры?")
	exchanges := require(t, a.ListChatExchanges(ChatExchangesRequest{SessionRef: ref, ChatID: chat.ID})).Exchanges
	if len(exchanges) != 2 || exchanges[0].Ordinal != 1 || exchanges[1].Ordinal != 2 || exchanges[0].Answer.Draft != nil {
		t.Fatalf("listed exchanges=%+v", exchanges)
	}
	renamed := require(t, a.RenameChat(ChatRenameRequest{SessionRef: ref, ChatID: chat.ID, Title: "Рабочий архив", Version: chat.Version}))
	if renamed.Version <= chat.Version {
		t.Fatalf("rename version=%d", renamed.Version)
	}
	if stale := a.RenameChat(ChatRenameRequest{SessionRef: ref, ChatID: chat.ID, Title: "Старое", Version: chat.Version}); stale.OK || stale.Error.Code != "CHAT_VERSION_CONFLICT" {
		t.Fatalf("stale rename=%+v", stale)
	}
	pinned := require(t, a.PinChat(ChatPinRequest{SessionRef: ref, ChatID: chat.ID, Pinned: true, Version: renamed.Version}))
	if !pinned.Pinned {
		t.Fatal("chat was not pinned")
	}
	require(t, a.SetSourceFeedback(ChatFeedbackRequest{SessionRef: ref, RequestID: firstRequest, SourceID: "S1", Active: true}))
	require(t, a.SetAnswerFeedback(ChatFeedbackRequest{SessionRef: ref, RequestID: firstRequest, Active: true}))
	page := require(t, a.SearchChats(ChatSearchRequest{SessionRef: ref, Query: "Alerting"}))
	if len(page.Hits) == 0 {
		t.Fatal("search did not find saved material")
	}
	if res := a.SetSourceFeedback(ChatFeedbackRequest{SessionRef: ref, RequestID: firstRequest, SourceID: "S99", Active: true}); res.OK {
		t.Fatal("feedback accepted a foreign source id")
	}
	report := require(t, a.PrepareDiagnosticReport(DiagnosticRequest{SessionRef: ref, IncludePaths: true}))
	for _, secret := range []string{"Alerting", "7 дней", "training"} {
		if strings.Contains(report.Text, secret) {
			t.Fatalf("diagnostic report leaked %q: %s", secret, report.Text)
		}
	}
	// Foreign session id cannot read or mutate this history.
	foreign := SessionRef{uuid.NewString()}
	if res := a.ListChatExchanges(ChatExchangesRequest{SessionRef: foreign, ChatID: chat.ID}); res.OK {
		t.Fatal("foreign session listed history")
	}
	if res := a.SetAnswerFeedback(ChatFeedbackRequest{SessionRef: foreign, RequestID: firstRequest, Active: false}); res.OK {
		t.Fatal("foreign session changed feedback")
	}

	// Restart the app: chat order, messages, citations and marks survive.
	Shutdown(a)
	restarted := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(restarted) })
	editTransport(restarted, "Alerting запрашивает окно в 7 дней [S1].", &calls)
	second := require(t, restarted.ChooseVault(ChooseRequest{})).Session
	restartedRef := SessionRef{second.SessionID}
	if second.VaultID != start.VaultID {
		t.Fatalf("restart changed vault id: %s != %s", second.VaultID, start.VaultID)
	}
	if status := require(t, restarted.HistoryStatus(restartedRef)); !status.Available || status.NoticeRequired || status.Chats != 1 {
		t.Fatalf("restarted history status=%+v", status)
	}
	chats := require(t, restarted.ListChats(ChatListRequest{SessionRef: restartedRef}))
	if len(chats.Chats) != 1 || chats.Chats[0].Title != "Рабочий архив" || !chats.Chats[0].Pinned {
		t.Fatalf("restarted chats=%+v", chats)
	}
	restored := require(t, restarted.ListChatExchanges(ChatExchangesRequest{SessionRef: restartedRef, ChatID: chat.ID}))
	if len(restored.Exchanges) != 2 || restored.Exchanges[0].Answer.RequestID != firstRequest || restored.Exchanges[0].Answer.Text == "" {
		t.Fatalf("restored exchanges=%+v", restored)
	}
	if !restored.Exchanges[0].Feedback.Answer || !strings.Contains(strings.Join(restored.Exchanges[0].Feedback.Sources, ","), "S1") ||
		restored.Exchanges[1].Feedback.Answer || len(restored.Exchanges[1].Feedback.Sources) != 0 {
		t.Fatalf("restored feedback first=%+v second=%+v", restored.Exchanges[0].Feedback, restored.Exchanges[1].Feedback)
	}
	// Removing the answer mark keeps only the first answer's S1 source mark.
	require(t, restarted.SetAnswerFeedback(ChatFeedbackRequest{SessionRef: restartedRef, RequestID: firstRequest, Active: false}))
	restored = require(t, restarted.ListChatExchanges(ChatExchangesRequest{SessionRef: restartedRef, ChatID: chat.ID}))
	if restored.Exchanges[0].Feedback.Answer || len(restored.Exchanges[0].Feedback.Sources) != 1 ||
		restored.Exchanges[1].Feedback.Answer || len(restored.Exchanges[1].Feedback.Sources) != 0 {
		t.Fatalf("feedback after unmark=%+v", restored.Exchanges)
	}
	oldSnapshot := require(t, restarted.AnswerSnapshot(AnswerRequest{SessionRef: restartedRef, RequestID: secondRequest}))
	if oldSnapshot.Status != "complete" || oldSnapshot.Text == "" || oldSnapshot.ChatID != chat.ID {
		t.Fatalf("restarted snapshot=%+v", oldSnapshot)
	}
	citation := require(t, restarted.OpenCitation(CitationRequest{AnswerRequest: AnswerRequest{SessionRef: restartedRef, RequestID: firstRequest}, SourceID: "S1"}))
	if citation.Source.ID != "S1" || citation.State != "current" {
		t.Fatalf("restarted citation=%+v", citation)
	}
	if res := restarted.AnswerSnapshot(AnswerRequest{SessionRef: restartedRef, RequestID: uuid.NewString()}); res.OK || res.Error.Code != "ANSWER_UNAVAILABLE" {
		t.Fatalf("unknown request snapshot=%+v", res)
	}
	// Deleting the chat removes messages, search rows, marks and undo data but
	// preserves the vault file itself.
	require(t, restarted.DeleteChat(ChatRequest{SessionRef: restartedRef, ChatID: chat.ID}))
	if res := restarted.ListChatExchanges(ChatExchangesRequest{SessionRef: restartedRef, ChatID: chat.ID}); res.OK || res.Error.Code != "CHAT_NOT_FOUND" {
		t.Fatalf("deleted chat still readable: %+v", res)
	}
	if hits := require(t, restarted.SearchChats(ChatSearchRequest{SessionRef: restartedRef, Query: "Alerting"})); len(hits.Hits) != 0 {
		t.Fatalf("deleted chat still searchable: %+v", hits)
	}
	if _, err := os.Stat(filepath.Join(root, "Заметки", "ADR-007.md")); err != nil {
		t.Fatalf("chat deletion touched vault documents: %v", err)
	}
	// Forget preview reports assistant history and removes the profile directory.
	Shutdown(restarted)
	restarted = New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(restarted) })
	preview := require(t, restarted.PreviewForget(RecentRequest{VaultID: start.VaultID}))
	if !preview.AssistantHistory {
		t.Fatalf("forget preview did not report assistant history: %+v", preview)
	}
	removed := require(t, restarted.ForgetVault(ForgetRequest{VaultID: start.VaultID, ConfirmationID: preview.ConfirmationID}))
	if !removed.Complete {
		t.Fatalf("forget did not complete: %+v", removed)
	}
	if _, err := os.Stat(filepath.Join(root, "Заметки", "ADR-007.md")); err != nil {
		t.Fatalf("profile forget touched vault documents: %v", err)
	}
}

func TestExternalAssistantHistoryContinuityAfterAnswer(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	requests := 0
	a.assistantTransport = modelTransportFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(
			"data: {\"choices\":[{\"delta\":{\"content\":\"Ответ [S1]\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))}, nil
	})
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndex(t, a, ref)
	config := assistant.Settings{Mode: assistant.ExternalReview, ProfileID: assistant.RouterProfile, Model: "test/model",
		ContextTokens: 8192, OutputTokens: 1024, AllowDirs: []string{"Заметки"}}
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	require(t, a.SetSecret(ModelSecretRequest{SessionRef: ref, ProfileID: assistant.RouterProfile, Secret: "synthetic-test"}))
	chat := require(t, a.NewChat(ref))
	plan := require(t, a.PrepareQuestion(QuestionRequest{SessionRef: ref, ChatID: chat.ID, Question: "pfin-events", Scope: "vault"}))
	if plan.Continuity != nil {
		t.Fatalf("first plan continuity=%+v", plan.Continuity)
	}
	started := require(t, a.ConfirmQuestion(planRequest(ref, plan)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Status != "complete" {
		t.Fatalf("answer=%+v", answer)
	}
	next := require(t, a.PrepareQuestion(QuestionRequest{SessionRef: ref, ChatID: chat.ID, Question: "pfin-events", Scope: "vault"}))
	if next.Continuity != nil {
		t.Fatalf("unexpected continuity after external answer: %+v", next.Continuity)
	}
	if requests != 1 {
		t.Fatalf("external requests=%d", requests)
	}
}

func historyTestNode(t *testing.T, a *App, ref SessionRef, rootID, path string) vault.Node {
	t.Helper()
	parent := rootID
	var node vault.Node
	parts := strings.Split(path, "/")
	for index, part := range parts {
		page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: parent, Limit: 100}))
		found := false
		for _, item := range page.Items {
			if item.Name == part {
				node = item
				parent = item.ID
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("node %q part %d not found", path, index)
		}
	}
	return node
}

func TestAssistantEditUndoBomCRLFConflictRetryAndDirtyBuffer(t *testing.T) {
	root := t.TempDir()
	crlfPath := filepath.Join(root, "Заметки", "CRLF.md")
	secondPath := filepath.Join(root, "Заметки", "Второй.md")
	thirdPath := filepath.Join(root, "Заметки", "Третий.md")
	originalCRLF := append([]byte{0xef, 0xbb, 0xbf}, []byte("editundo первая\r\nвторая\r\n")...)
	putNote(t, root, "Заметки/CRLF.md", string(originalCRLF))
	putNote(t, root, "Заметки/Второй.md", "editundo второй старый\n")
	putNote(t, root, "Заметки/Третий.md", "editundo третий старый\n")

	var calls atomic.Int32
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	editTransport(a, "FILE: Заметки/CRLF.md\n```edit\nновая первая\nновая вторая\n```\n"+
		"FILE: Заметки/Второй.md\n```edit\nвторой новый\n```\n"+
		"FILE: Заметки/Третий.md\n```edit\nтретий новый\n```", &calls)
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	plan := require(t, a.PrepareQuestion(QuestionRequest{SessionRef: ref, Question: "editundo", Scope: "vault", Mode: assistant.ModeEdit}))
	started := require(t, a.Send(planRequest(ref, plan)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Draft == nil || len(answer.Draft.Edits) != 3 {
		t.Fatalf("edit draft=%+v", answer.Draft)
	}
	confirmationID := uuid.NewString()
	results := require(t, a.ApplyEdit(ApplyEditRequest{SessionRef: ref, RequestID: started.RequestID, ConfirmationID: confirmationID}))
	for _, result := range results {
		if result.Status != "applied" || result.OperationID != confirmationID {
			t.Fatalf("apply result=%+v", result)
		}
	}
	appliedCRLF, err := os.ReadFile(crlfPath)
	if err != nil || !bytes.Equal(appliedCRLF, append([]byte{0xef, 0xbb, 0xbf}, []byte("новая первая\r\nновая вторая\r\n")...)) {
		t.Fatalf("applied CRLF/BOM bytes=%q err=%v", appliedCRLF, err)
	}
	operations := require(t, a.EditOperations(AnswerEditOperationsRequest{ref, started.RequestID}))
	if len(operations) != 1 || operations[0].Status != "active" || len(operations[0].Files) != 3 {
		t.Fatalf("operations=%+v", operations)
	}
	operationID := operations[0].ID
	// Repeated confirmation with the same ID returns the verified result and does not write again.
	repeated := require(t, a.ApplyEdit(ApplyEditRequest{SessionRef: ref, RequestID: started.RequestID, ConfirmationID: confirmationID}))
	if len(repeated) != 3 || repeated[0].Status != "applied" || repeated[1].Status != "applied" {
		t.Fatalf("repeated apply=%+v", repeated)
	}
	operations = require(t, a.EditOperations(AnswerEditOperationsRequest{ref, started.RequestID}))
	if len(operations) != 1 || calls.Load() != 1 {
		t.Fatalf("duplicate apply created an operation or model call: %+v calls=%d", operations, calls.Load())
	}
	crlfNode := historyTestNode(t, a, ref, session.RootID, "Заметки/CRLF.md")
	// Dirty buffer preview skips that file without changing anything.
	dirtyPreview := require(t, a.PreviewEditUndo(EditUndoPreviewRequest{SessionRef: ref, OperationID: operationID,
		Buffers: []vault.OpenNoteBuffer{{FileID: crlfNode.ID, Text: "несохранённый текст"}}}))
	dirtyFound := false
	for _, file := range dirtyPreview.Files {
		if file.Path == "Заметки/CRLF.md" {
			dirtyFound = true
			if file.Eligible || !strings.Contains(file.Reason, "несохранённые") {
				t.Fatalf("dirty buffer preview=%+v", dirtyPreview.Files)
			}
		}
	}
	if !dirtyFound {
		t.Fatalf("dirty buffer file missing from preview=%+v", dirtyPreview.Files)
	}
	require(t, a.CancelEditUndo(EditUndoCancelRequest{ref, dirtyPreview.PreviewID}))
	// One file changed after apply, another moved; only the untouched file is restored.
	if err := os.WriteFile(secondPath, []byte("второй последующее изменение\n"), 0600); err != nil {
		t.Fatal(err)
	}
	movedPath := filepath.Join(root, "Заметки", "Третий-перемещён.md")
	if err := os.Rename(thirdPath, movedPath); err != nil {
		t.Fatal(err)
	}
	preview := require(t, a.PreviewEditUndo(EditUndoPreviewRequest{SessionRef: ref, OperationID: operationID}))
	eligible := map[string]bool{}
	reasons := map[string]string{}
	for _, file := range preview.Files {
		eligible[file.Path] = file.Eligible
		reasons[file.Path] = file.Reason
	}
	if !eligible["Заметки/CRLF.md"] || eligible["Заметки/Второй.md"] || eligible["Заметки/Третий.md"] ||
		!strings.Contains(reasons["Заметки/Второй.md"], "изменён") || !strings.Contains(reasons["Заметки/Третий.md"], "перемещён") {
		t.Fatalf("partial preview=%+v", preview.Files)
	}
	undo := require(t, a.ConfirmEditUndo(EditUndoRequest{SessionRef: ref, OperationID: operationID, PreviewID: preview.PreviewID}))
	if len(undo.Restored) != 1 || undo.Restored[0] != "Заметки/CRLF.md" || undo.Operation.Status != "partial" {
		t.Fatalf("partial undo=%+v", undo)
	}
	restoredCRLF, _ := os.ReadFile(crlfPath)
	if !bytes.Equal(restoredCRLF, originalCRLF) {
		t.Fatalf("CRLF/BOM not restored exactly: %q", restoredCRLF)
	}
	if data, _ := os.ReadFile(secondPath); string(data) != "второй последующее изменение\n" {
		t.Fatalf("subsequent edit was lost: %q", data)
	}
	if data, _ := os.ReadFile(movedPath); string(data) != "третий новый\n" {
		t.Fatalf("moved file was touched: %q", data)
	}
	// Duplicate confirmation of the same preview returns the stored result without another write.
	duplicateUndo := require(t, a.ConfirmEditUndo(EditUndoRequest{SessionRef: ref, OperationID: operationID, PreviewID: preview.PreviewID}))
	if len(duplicateUndo.Restored) != 1 || duplicateUndo.Operation.Status != "partial" {
		t.Fatalf("duplicate undo=%+v", duplicateUndo)
	}
	// Retry only the remaining files after restoring their post-apply state; a
	// dirty buffer skips one of them until it is clean.
	if err := os.WriteFile(secondPath, []byte("второй новый\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(movedPath, thirdPath); err != nil {
		t.Fatal(err)
	}
	thirdNode := historyTestNode(t, a, ref, session.RootID, "Заметки/Третий.md")
	retryPreview := require(t, a.PreviewEditUndo(EditUndoPreviewRequest{SessionRef: ref, OperationID: operationID,
		Buffers: []vault.OpenNoteBuffer{{FileID: thirdNode.ID, Text: "грязный третий"}}}))
	for _, file := range retryPreview.Files {
		switch file.Path {
		case "Заметки/Второй.md":
			if !file.Eligible {
				t.Fatalf("second should be eligible: %+v", retryPreview.Files)
			}
		case "Заметки/Третий.md":
			if file.Eligible || !strings.Contains(file.Reason, "несохранённые") {
				t.Fatalf("third dirty preview: %+v", retryPreview.Files)
			}
		case "Заметки/CRLF.md":
			if file.Status != "undone" || file.Eligible {
				t.Fatalf("already undone file offered again: %+v", retryPreview.Files)
			}
		}
	}
	retryUndo := require(t, a.ConfirmEditUndo(EditUndoRequest{SessionRef: ref, OperationID: operationID,
		PreviewID: retryPreview.PreviewID, Buffers: []vault.OpenNoteBuffer{{FileID: thirdNode.ID, Text: "грязный третий"}}}))
	if len(retryUndo.Restored) != 1 || retryUndo.Restored[0] != "Заметки/Второй.md" || retryUndo.Operation.Status != "partial" {
		t.Fatalf("retry undo=%+v", retryUndo)
	}
	if data, _ := os.ReadFile(thirdPath); string(data) != "третий новый\n" {
		t.Fatalf("dirty-buffer file was restored: %q", data)
	}
	finalPreview := require(t, a.PreviewEditUndo(EditUndoPreviewRequest{SessionRef: ref, OperationID: operationID}))
	finalUndo := require(t, a.ConfirmEditUndo(EditUndoRequest{SessionRef: ref, OperationID: operationID, PreviewID: finalPreview.PreviewID}))
	if len(finalUndo.Restored) != 1 || finalUndo.Restored[0] != "Заметки/Третий.md" || finalUndo.Operation.Status != "undone" {
		t.Fatalf("final undo=%+v", finalUndo)
	}
	if data, _ := os.ReadFile(secondPath); string(data) != "editundo второй старый\n" {
		t.Fatalf("second original not restored: %q", data)
	}
	if data, _ := os.ReadFile(thirdPath); string(data) != "editundo третий старый\n" {
		t.Fatalf("third original not restored: %q", data)
	}
	// Undoing an already undone operation changes nothing.
	againPreview := require(t, a.PreviewEditUndo(EditUndoPreviewRequest{SessionRef: ref, OperationID: operationID}))
	againUndo := require(t, a.ConfirmEditUndo(EditUndoRequest{SessionRef: ref, OperationID: operationID, PreviewID: againPreview.PreviewID}))
	if len(againUndo.Restored) != 0 || againUndo.Operation.Status != "undone" {
		t.Fatalf("undo after done=%+v", againUndo)
	}
}
