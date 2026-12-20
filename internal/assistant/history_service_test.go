package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/document"
	"github.com/google/uuid"
)

type historyModel struct {
	mu       sync.Mutex
	calls    int
	bodies   []string
	response string
}

func (m *historyModel) setResponse(text string) {
	m.mu.Lock()
	m.response = text
	m.mu.Unlock()
}

func (m *historyModel) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func (m *historyModel) requestBodies() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.bodies...)
}

func (m *historyModel) transport() http.RoundTripper {
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.calls++
		m.bodies = append(m.bodies, string(raw))
		response := m.response
		m.mu.Unlock()
		return historySSEResponse(response), nil
	})
}

func historySSEResponse(content string) *http.Response {
	quoted, _ := json.Marshal(content)
	body := "data: {\"choices\":[{\"delta\":{\"content\":" + string(quoted) + ",\"role\":\"assistant\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func historySnapshot(path, text string, rev byte) document.Snapshot {
	file := document.Parse(path, "md", []byte(text))
	file.Revision = "sha256:" + strings.Repeat(fmt.Sprintf("%02x", rev), 32)
	return file
}

func historyServiceFor(t *testing.T, home, historyDir, vaultID, root string, source files, catalogue evidenceIndex,
	changes changeSource, model *historyModel) *Service {
	t.Helper()
	profiles := NewProfiles(home, vaultID)
	profiles.secrets = testCredentialStore{}
	s := New(t.Context(), "test", profiles, source, catalogue, nil, changes, nil, model.transport(),
		WithHistory(historyDir, vaultID, root))
	t.Cleanup(s.Close)
	return s
}

func localHistorySettings() Settings {
	return Settings{Mode: LocalOnly, ProfileID: LocalProfile, BaseURL: defaultEndpoint, Model: "test",
		ContextTokens: 8192, OutputTokens: 1024}
}

func externalHistorySettings(allow, deny []string) Settings {
	return Settings{Mode: ExternalReview, ProfileID: RouterProfile, Model: "test/model",
		ContextTokens: 8192, OutputTokens: 1024, AllowDirs: allow, DenyPaths: deny}
}

func askHistory(t *testing.T, s *Service, chatID, question string, file string, contextIDs []string) (Plan, Answer) {
	t.Helper()
	plan, err := s.Prepare(Question{Text: question, ChatID: chatID, File: file, Overview: file != "", ContextRequestIDs: contextIDs})
	if err != nil {
		t.Fatalf("prepare %q: %v", question, err)
	}
	id, err := s.SendWithContinuity(plan.ID, plan.Digest, continuityDigestOf(plan.Continuity))
	if err != nil {
		t.Fatalf("send %q: %v", question, err)
	}
	return plan, waitAnswer(t, s, id)
}

func continuityDigestOf(warning *ContinuityWarning) string {
	if warning == nil {
		return ""
	}
	return warning.Digest
}

func TestHistoryExchangeLifecyclePersistenceAndRetry(t *testing.T) {
	home, historyDir := t.TempDir(), t.TempDir()
	vaultID := uuid.NewString()
	model := &historyModel{response: "Ответ модели [S1]."}
	file := historySnapshot("Заметки/А.md", "# Заметка\n\nТекст про кванты.", 1)
	source := mapFiles{file.Path: file}
	s := historyServiceFor(t, home, historyDir, vaultID, "root-life", source, nil, nil, model)
	if _, err := s.Save(localHistorySettings()); err != nil {
		t.Fatal(err)
	}
	chat, err := s.NewChat()
	if err != nil {
		t.Fatal(err)
	}
	plan, answer := askHistory(t, s, chat.ID, "Что такое кванты?", file.Path, nil)
	if answer.Status != "complete" || answer.Text != "Ответ модели [S1]." || answer.ChatID != chat.ID {
		t.Fatalf("answer=%+v", answer)
	}
	if plan.ChatID != chat.ID {
		t.Fatalf("plan chat=%q", plan.ChatID)
	}
	items, err := s.ListChatExchanges(chat.ID, "", 10)
	if err != nil || len(items.Exchanges) != 1 || items.Exchanges[0].Question != "Что такое кванты?" {
		t.Fatalf("stored exchanges=%+v err=%v", items, err)
	}
	var stored HistoryExchange
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	stored, err = s.store.GetExchange(ctx, items.Exchanges[0].Answer.RequestID)
	if err != nil || stored.Answer.Status != "complete" || stored.Plan.Total != 1 || len(stored.Plan.Sources) != 1 {
		t.Fatalf("stored exchange=%+v err=%v", stored, err)
	}
	if model.count() != 1 {
		t.Fatalf("model calls=%d", model.count())
	}

	// A finish persistence failure keeps the text available and retry does not call the model again.
	var failFinish atomic.Bool
	failFinish.Store(true)
	s.store.failHook = func(op string) error {
		if op == "finish" && failFinish.Load() {
			return errors.New("synthetic finish failure")
		}
		return nil
	}
	plan2, err := s.Prepare(Question{Text: "Второй вопрос", ChatID: chat.ID, File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	requestID, err := s.SendWithContinuity(plan2.ID, plan2.Digest, continuityDigestOf(plan2.Continuity))
	if err != nil {
		t.Fatal(err)
	}
	var failed Answer
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		failed, err = s.Snapshot(requestID)
		if err == nil && failed.Status != "running" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if failed.Status != "complete" || failed.Text != "Ответ модели [S1]." || failed.SaveError == "" {
		t.Fatalf("failed finish snapshot=%+v err=%v", failed, err)
	}
	if model.count() != 2 {
		t.Fatalf("failed persist triggered model call: %d", model.count())
	}
	failFinish.Store(false)
	if err := s.RetrySaveAnswer(requestID); err != nil {
		t.Fatalf("retry save: %v", err)
	}
	retried, err := s.Snapshot(requestID)
	if err != nil || retried.SaveError != "" || retried.Status != "complete" {
		t.Fatalf("retried snapshot=%+v err=%v", retried, err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	stored2, err := s.store.GetExchange(ctx2, requestID)
	if err != nil || stored2.Answer.Status != "complete" || stored2.Answer.Text != "Ответ модели [S1]." {
		t.Fatalf("retried stored=%+v err=%v", stored2, err)
	}
	if model.count() != 2 {
		t.Fatalf("retry persisted with HTTP: %d", model.count())
	}

	// A failure before starting the exchange prevents any HTTP request.
	s.store.failHook = func(op string) error {
		if op == "start_exchange" {
			return errors.New("synthetic start failure")
		}
		return nil
	}
	plan3, err := s.Prepare(Question{Text: "Третий вопрос", ChatID: chat.ID, File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SendWithContinuity(plan3.ID, plan3.Digest, continuityDigestOf(plan3.Continuity)); err == nil {
		t.Fatal("start persistence failure was ignored")
	}
	if model.count() != 2 {
		t.Fatalf("start failure reached model: %d", model.count())
	}
	s.store.failHook = nil
}

func TestHistoryEvictionRestartAndOldPlans(t *testing.T) {
	home, historyDir := t.TempDir(), t.TempDir()
	vaultID := uuid.NewString()
	model := &historyModel{response: "Единый ответ [S1]."}
	file := historySnapshot("Заметки/А.md", "# Заметка\n\nТекст для длинной истории.", 1)
	source := mapFiles{file.Path: file}
	s := historyServiceFor(t, home, historyDir, vaultID, "root-evict", source, nil, nil, model)
	if _, err := s.Save(localHistorySettings()); err != nil {
		t.Fatal(err)
	}
	firstChat, err := s.NewChat()
	if err != nil {
		t.Fatal(err)
	}
	var firstPlan Plan
	var firstAnswer Answer
	for i := 0; i < 13; i++ {
		plan, answer := askHistory(t, s, firstChat.ID, fmt.Sprintf("Вопрос %d", i+1), file.Path, nil)
		if i == 0 {
			firstPlan, firstAnswer = plan, answer
		}
	}
	secondChat, err := s.NewChat()
	if err != nil {
		t.Fatal(err)
	}
	askHistory(t, s, secondChat.ID, "Отдельный вопрос", file.Path, nil)
	// The first response was evicted from the bounded active cache.
	s.mu.Lock()
	evicted := s.find(firstAnswer.RequestID) == nil
	s.mu.Unlock()
	if !evicted {
		t.Fatal("oldest response was not evicted from the active cache")
	}
	oldSnapshot, err := s.Snapshot(firstAnswer.RequestID)
	if err != nil || oldSnapshot.Status != "complete" || oldSnapshot.Text != firstAnswer.Text || oldSnapshot.Draft != nil {
		t.Fatalf("evicted snapshot=%+v err=%v", oldSnapshot, err)
	}
	oldCitation, err := s.Citation(firstAnswer.RequestID, "S1")
	if err != nil || oldCitation.Source.Text != file.Text && !strings.Contains(oldCitation.Source.Text, "Текст") || oldCitation.State != "current" {
		t.Fatalf("evicted citation=%+v err=%v", oldCitation, err)
	}
	firstPage, err := s.ListChatExchanges(firstChat.ID, "", 20)
	if err != nil || len(firstPage.Exchanges) != 13 || firstPage.Exchanges[0].Ordinal != 1 || firstPage.Exchanges[12].Ordinal != 13 {
		t.Fatalf("first chat page=%d err=%v", len(firstPage.Exchanges), err)
	}
	secondPage, err := s.ListChatExchanges(secondChat.ID, "", 20)
	if err != nil || len(secondPage.Exchanges) != 1 {
		t.Fatalf("second chat page=%+v err=%v", secondPage, err)
	}
	// A new plan belongs to the current session; restarting drops it without
	// touching stored history and old drafts stay non-executable.
	beforeRestart, err := s.Prepare(Question{Text: "Неотправленный", ChatID: secondChat.ID, File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	restartedModel := &historyModel{response: "Ответ после перезапуска [S1]."}
	restarted := historyServiceFor(t, home, historyDir, vaultID, "root-evict", source, nil, nil, restartedModel)
	restartedSnapshot, err := restarted.Snapshot(firstAnswer.RequestID)
	if err != nil || restartedSnapshot.Status != "complete" || restartedSnapshot.Text != firstAnswer.Text {
		t.Fatalf("restarted snapshot=%+v err=%v", restartedSnapshot, err)
	}
	if _, err := restarted.Citation(firstAnswer.RequestID, "S1"); err != nil {
		t.Fatalf("restarted citation: %v", err)
	}
	if _, err := restarted.EditDraft(firstAnswer.RequestID); !errors.Is(err, ErrAnswer) {
		t.Fatalf("old edit draft executable: %v", err)
	}
	if _, err := restarted.StageDiagramEdit(firstAnswer.RequestID); !errors.Is(err, ErrAnswer) {
		t.Fatalf("old diagram edit executable: %v", err)
	}
	if _, err := restarted.SendWithContinuity(beforeRestart.ID, beforeRestart.Digest, continuityDigestOf(beforeRestart.Continuity)); !errors.Is(err, ErrStale) {
		t.Fatalf("pre-restart plan remained active: %v", err)
	}
	// First answer of the restarted service can still be retrieved and the
	// first exchange keeps its source snapshot even after the file changes.
	source[file.Path] = historySnapshot("Заметки/А.md", "# Заметка\n\nНовый текст.", 2)
	restartedSnapshot, err = restarted.Snapshot(firstAnswer.RequestID)
	if err != nil || restartedSnapshot.Text != firstAnswer.Text {
		t.Fatalf("snapshot changed with source: %+v %v", restartedSnapshot, err)
	}
	if _, err := restarted.Prepare(Question{Text: "Следующий вопрос", ChatID: firstChat.ID, File: file.Path, Overview: true}); err != nil {
		// Plan is allowed with a continuity warning; it must carry the warning digest.
		t.Fatal(err)
	}
	_ = firstPlan
}

func TestContinuityWarningsGitDraftAndChangedResults(t *testing.T) {
	home, historyDir := t.TempDir(), t.TempDir()
	vaultID := uuid.NewString()
	model := &historyModel{response: "Ответ [S1]."}
	a := historySnapshot("Заметки/А.md", "# А\n\nПервый источник.", 1)
	b := historySnapshot("Заметки/Б.md", "# Б\n\nВторой источник.", 1)
	source := mapFiles{a.Path: a, b.Path: b}
	changes := &fakeChanges{}
	s := historyServiceFor(t, home, historyDir, vaultID, "root-cont", source, nil, changes, model)
	if _, err := s.Save(localHistorySettings()); err != nil {
		t.Fatal(err)
	}
	chat, err := s.NewChat()
	if err != nil {
		t.Fatal(err)
	}
	askHistory(t, s, chat.ID, "Первый вопрос", a.Path, nil)
	// Change a source of a previous exchange. A new plan on another document
	// still carries the warning for the old answer.
	source[a.Path] = historySnapshot("Заметки/А.md", "# А\n\nИзменённый источник.", 2)
	bPlan, err := s.Prepare(Question{Text: "Вопрос по Б", ChatID: chat.ID, File: b.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	if bPlan.Continuity == nil || len(bPlan.Continuity.Issues) != 1 || bPlan.Continuity.Issues[0].State != "changed" || bPlan.Continuity.Digest == "" {
		t.Fatalf("continuity warning=%+v", bPlan.Continuity)
	}
	// Missing acknowledgement blocks sending without HTTP.
	beforeCalls := model.count()
	if _, err := s.SendWithContinuity(bPlan.ID, bPlan.Digest, ""); !errors.Is(err, ErrContinuityRequired) {
		t.Fatalf("missing continuity ack: %v", err)
	}
	if model.count() != beforeCalls {
		t.Fatal("missing continuity ack reached the model")
	}
	// Prepare again, then change the old source once more before confirming.
	bPlan, err = s.Prepare(Question{Text: "Вопрос по Б", ChatID: chat.ID, File: b.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	digestBefore := bPlan.Continuity.Digest
	delete(source, a.Path)
	if _, err := s.SendWithContinuity(bPlan.ID, bPlan.Digest, digestBefore); !errors.Is(err, ErrContinuityChanged) {
		t.Fatalf("changed continuity result: %v", err)
	}
	if model.count() != beforeCalls {
		t.Fatal("changed continuity result reached the model")
	}
	// Re-preparing yields a fresh warning digest, after acknowledgement sending works.
	bPlan, err = s.Prepare(Question{Text: "Вопрос по Б", ChatID: chat.ID, File: b.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	foundDeleted := false
	for _, issue := range bPlan.Continuity.Issues {
		if issue.RequestID != "" && issue.State == "deleted" {
			foundDeleted = true
		}
	}
	if !foundDeleted || bPlan.Continuity.Digest == digestBefore {
		t.Fatalf("deleted source warning=%+v", bPlan.Continuity)
	}
	continuedID, err := s.SendWithContinuity(bPlan.ID, bPlan.Digest, bPlan.Continuity.Digest)
	if err != nil {
		t.Fatal(err)
	}
	waitAnswer(t, s, continuedID)
	// A stored draft snapshot is marked unverifiable.
	requestID := uuid.NewString()
	if _, err := s.store.StartExchange(context.Background(), ExchangeStart{ChatID: chat.ID, RequestID: requestID,
		Question: "Черновик", Mode: ModeQuestion, Model: "test", Provider: LocalProfile, Total: 1,
		Sources: []Source{{ID: "S1", Path: "Заметки/Черновик.md", Text: "черновик", Revision: b.Revision,
			FirstLine: 1, LastLine: 1, Column: 1, EndColumn: 8, Draft: true}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.FinishExchange(context.Background(), ExchangeFinish{RequestID: requestID, Seq: 1,
		Text: "Ответ", Status: "complete", FinishReason: "stop"}); err != nil {
		t.Fatal(err)
	}
	draftPlan, err := s.Prepare(Question{Text: "Вопрос после черновика", ChatID: chat.ID, File: b.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	foundDraft := false
	for _, issue := range draftPlan.Continuity.Issues {
		if issue.State == "unverifiable" && strings.Contains(issue.Reason, "черновик") {
			foundDraft = true
		}
	}
	if !foundDraft {
		t.Fatalf("draft warning=%+v", draftPlan.Continuity)
	}

	// Git range trust revocation makes the old change-review exchange unverifiable.
	gitHome, gitHistoryDir := t.TempDir(), t.TempDir()
	gitVaultID := uuid.NewString()
	gitModel := &historyModel{response: "Изменения [S1]."}
	changes.files = []DiffFile{{Path: "Заметки/А.md", Diff: "--- a\n+++ b\n@@ -1 +1 @@\n-старое\n+новое\n"}}
	gitService := historyServiceFor(t, gitHome, gitHistoryDir, gitVaultID, "root-git", source, nil, changes, gitModel)
	if _, err := gitService.Save(localHistorySettings()); err != nil {
		t.Fatal(err)
	}
	gitChat, err := gitService.NewChat()
	if err != nil {
		t.Fatal(err)
	}
	gitPlan, err := gitService.Prepare(Question{Text: "Что изменилось", ChatID: gitChat.ID, Mode: ModeChangeReview,
		FromCommit: strings.Repeat("a", 40), ToCommit: strings.Repeat("b", 40)})
	if err != nil {
		t.Fatal(err)
	}
	gitRequestID, err := gitService.SendWithContinuity(gitPlan.ID, gitPlan.Digest, continuityDigestOf(gitPlan.Continuity))
	if err != nil {
		t.Fatal(err)
	}
	waitAnswer(t, gitService, gitRequestID)
	changes.err = errors.New("repository untrusted")
	afterRevoke, err := gitService.Prepare(Question{Text: "Вопрос по Б", ChatID: gitChat.ID, File: b.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	revoked := false
	for _, issue := range afterRevoke.Continuity.Issues {
		if issue.State == "unverifiable" && strings.Contains(issue.Reason, "Git") {
			revoked = true
		}
	}
	if !revoked {
		t.Fatalf("revoked git warning=%+v", afterRevoke.Continuity)
	}
}

func TestContextSelectionDependenciesBudgetExternalAndExactBytes(t *testing.T) {
	home, historyDir := t.TempDir(), t.TempDir()
	vaultID := uuid.NewString()
	model := &historyModel{response: "Ответ первого [S1]."}
	file := historySnapshot("Разрешено/Учебная.md", "# Учебная\n\nСведения для вопросов и ответов.", 1)
	source := mapFiles{file.Path: file}
	changes := &fakeChanges{}
	s := historyServiceFor(t, home, historyDir, vaultID, "root-ctx", source, nil, changes, model)
	if _, err := s.Save(localHistorySettings()); err != nil {
		t.Fatal(err)
	}
	chat, err := s.NewChat()
	if err != nil {
		t.Fatal(err)
	}
	// First exchange contains an email that must be masked only in external mode.
	model.setResponse("Первый ответ user@example.test [S1].")
	firstPlan, firstAnswer := askHistory(t, s, chat.ID, "Первый вопрос", file.Path, nil)
	model.setResponse("Второй ответ [S1].")
	_, secondAnswer := askHistory(t, s, chat.ID, "Второй вопрос", file.Path, nil)
	// Third exchange uses the first reply as explicit context (dependency test).
	model.setResponse("Третий ответ [S1].")
	thirdPlan, thirdAnswer := askHistory(t, s, chat.ID, "Третий вопрос", file.Path, []string{firstAnswer.RequestID})
	if len(thirdPlan.Context) != 1 || thirdPlan.Context[0].RequestID != firstAnswer.RequestID {
		t.Fatalf("third plan context=%+v", thirdPlan.Context)
	}
	if thirdPlan.Context[0].Answer != "Первый ответ user@example.test [history:S1]." {
		t.Fatalf("old citations not separated: %+v", thirdPlan.Context[0])
	}
	body := model.requestBodies()[2]
	var decoded struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Messages) != 4 || decoded.Messages[1].Role != "user" || decoded.Messages[2].Role != "assistant" ||
		!strings.Contains(decoded.Messages[2].Content, "[history:S1]") {
		t.Fatalf("history request messages=%+v", decoded.Messages)
	}

	// Empty selection sends no history at all.
	emptyPlan, err := s.Prepare(Question{Text: "Без истории", ChatID: chat.ID, File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(emptyPlan.Context) != 0 {
		t.Fatalf("empty selection included context: %+v", emptyPlan.Context)
	}
	// Prepare never calls the model; opening or preparing a chat is local.
	if model.count() != 3 {
		t.Fatalf("preparing with context called model: %d", model.count())
	}
	// Explicit selection preserves chat order regardless of request order.
	ordered, err := s.Prepare(Question{Text: "С выбранными", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{secondAnswer.RequestID, firstAnswer.RequestID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(ordered.Context) != 2 || ordered.Context[0].RequestID != firstAnswer.RequestID || ordered.Context[1].RequestID != secondAnswer.RequestID {
		t.Fatalf("ordered context=%+v", ordered.Context)
	}
	s.CancelPlan(ordered.ID)

	// Foreign IDs, cycles and changed sources reject selection before HTTP.
	otherChat, err := s.NewChat()
	if err != nil {
		t.Fatal(err)
	}
	foreignID := uuid.NewString()
	if _, err := s.store.StartExchange(context.Background(), ExchangeStart{ChatID: otherChat.ID, RequestID: foreignID,
		Question: "Чужой", Mode: ModeQuestion, Model: "test", Provider: LocalProfile, Total: 1,
		Sources: []Source{{ID: "S1", Path: file.Path, Text: file.Text, Revision: file.Revision, FirstLine: 1, LastLine: 1, Column: 1, EndColumn: 2}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.store.FinishExchange(context.Background(), ExchangeFinish{RequestID: foreignID, Seq: 1, Text: "Чужой ответ",
		Status: "complete", FinishReason: "stop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prepare(Question{Text: "Чужой контекст", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{foreignID}}); !errors.Is(err, ErrContextSelection) {
		t.Fatalf("foreign context: %v", err)
	}
	// Inject a cycle directly into the stored dependency table.
	if _, err := s.store.db.Exec("INSERT INTO exchange_context(request_id,context_request_id,ordinal) VALUES(?,?,0)", firstAnswer.RequestID, thirdAnswer.RequestID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prepare(Question{Text: "Цикл", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{thirdAnswer.RequestID}}); !errors.Is(err, ErrContextSelection) {
		t.Fatalf("cyclic context: %v", err)
	}
	if _, err := s.store.db.Exec("DELETE FROM exchange_context WHERE request_id=? AND context_request_id=?", firstAnswer.RequestID, thirdAnswer.RequestID); err != nil {
		t.Fatal(err)
	}
	source[file.Path] = historySnapshot("Разрешено/Учебная.md", "# Учебная\n\nИзменённый текст.", 2)
	if _, err := s.Prepare(Question{Text: "Изменённый источник", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{firstAnswer.RequestID}}); !errors.Is(err, ErrContextUnavailable) {
		t.Fatalf("changed selected source: %v", err)
	}
	source[file.Path] = file
	// Budget overflow preserves the question and blocks the call.
	tight := localHistorySettings()
	tight.ContextTokens, tight.OutputTokens = 512, 500
	if _, err := s.Save(tight); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prepare(Question{Text: "Не помещается", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{firstAnswer.RequestID}}); !errors.Is(err, ErrContext) {
		t.Fatalf("budget overflow with context: %v", err)
	}
	if model.count() != 3 {
		t.Fatalf("rejected context reached model: %d", model.count())
	}

	// External mode: current policy, masking and exact preview bytes.
	external := externalHistorySettings([]string{"Разрешено"}, []string{})
	if _, err := s.Save(external); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSecret(RouterProfile, "synthetic-test-auth"); err != nil {
		t.Fatal(err)
	}
	// The old first reply is allowed as context, masked in preview, with all
	// included messages visible and exact bytes sent on confirmation.
	externalPlan, err := s.Prepare(Question{Text: "Внешний вопрос", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{firstAnswer.RequestID}})
	if err != nil {
		t.Fatal(err)
	}
	if externalPlan.Preview == nil || !externalPlan.Preview.Masked || strings.Contains(externalPlan.Preview.JSON, "user@example.test") ||
		!strings.Contains(externalPlan.Preview.JSON, "[скрыт email]") || len(externalPlan.Context) != 1 ||
		!externalPlan.Context[0].Masked || strings.Contains(externalPlan.Context[0].Answer, "user@example.test") {
		t.Fatalf("external preview=%+v context=%+v", externalPlan.Preview, externalPlan.Context)
	}
	if strings.Contains(externalPlan.Preview.JSON, secondAnswer.RequestID) || strings.Contains(externalPlan.Preview.JSON, chat.ID) {
		t.Fatal("preview leaked unselected reply or internal chat id")
	}
	if model.count() != 3 {
		t.Fatal("external preview reached model")
	}
	// Excluding a source used by selected history requires dropping that reply.
	if _, err := s.Refine(externalPlan.ID, externalPlan.Digest, []string{}); !errors.Is(err, ErrContextExcluded) {
		t.Fatalf("exclude dependent source: %v", err)
	}
	if _, err := s.ConfirmWithContinuity(externalPlan.ID, externalPlan.Digest, continuityDigestOf(externalPlan.Continuity)); !errors.Is(err, ErrStale) {
		t.Fatalf("old review plan remained active after exclusion: %v", err)
	}
	externalPlan, err = s.Prepare(Question{Text: "Внешний вопрос", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{firstAnswer.RequestID}})
	if err != nil {
		t.Fatal(err)
	}
	model.setResponse("Внешний ответ [S1].")
	requestID, err := s.ConfirmWithContinuity(externalPlan.ID, externalPlan.Digest, continuityDigestOf(externalPlan.Continuity))
	if err != nil {
		t.Fatal(err)
	}
	waitAnswer(t, s, requestID)
	bodies := model.requestBodies()
	if len(bodies) != 4 || bodies[3] != externalPlan.Preview.JSON {
		t.Fatalf("sent bytes differ from preview; bodies=%d", len(bodies))
	}
	// Saving settings revokes the old consent: a new preview is required.
	nextPlan, err := s.Prepare(Question{Text: "Другой внешний", ChatID: chat.ID, File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	if nextPlan.Continuity != nil {
		t.Fatalf("unexpected continuity warning after external answer: %+v", nextPlan.Continuity)
	}
	changedSettings := external
	changedSettings.DenyPaths = []string{"Запрещено"}
	if _, err := s.Save(changedSettings); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmWithContinuity(nextPlan.ID, nextPlan.Digest, continuityDigestOf(nextPlan.Continuity)); !errors.Is(err, ErrStale) {
		t.Fatalf("settings change did not revoke consent: %v", err)
	}
	// A now-denied source rejects selected reply before preview and HTTP.
	if _, err := s.Save(externalHistorySettings([]string{"Другое"}, []string{"Разрешено"})); err != nil {
		t.Fatal(err)
	}
	beforePolicyCalls := model.count()
	if _, err := s.Prepare(Question{Text: "Запрещённый контекст", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{firstAnswer.RequestID}}); err == nil {
		t.Fatal("denied source reply was accepted")
	}
	if model.count() != beforePolicyCalls {
		t.Fatal("denied external request reached model")
	}
	// A recognized key in a selected reply rejects external preview.
	if _, err := s.Save(external); err != nil {
		t.Fatal(err)
	}
	keyAnswer := "Ключ sk-abcdefghijklmnopqrstuvwx [S1]."
	// Store a local-like exchange containing a key and then switch to external.
	if _, err := s.Save(localHistorySettings()); err != nil {
		t.Fatal(err)
	}
	model.setResponse(keyAnswer)
	_, keyExchange := askHistory(t, s, chat.ID, "Ключевой вопрос", file.Path, nil)
	if _, err := s.Save(external); err != nil {
		t.Fatal(err)
	}
	beforeKeyCalls := model.count()
	if _, err := s.Prepare(Question{Text: "Ключ в контексте", ChatID: chat.ID, File: file.Path, Overview: true,
		ContextRequestIDs: []string{keyExchange.RequestID}}); !errors.Is(err, ErrSensitive) {
		t.Fatalf("sensitive context: %v", err)
	}
	if model.count() != beforeKeyCalls {
		t.Fatal("sensitive context reached model")
	}
	_ = firstPlan
}
