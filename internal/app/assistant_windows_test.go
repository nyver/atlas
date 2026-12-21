package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/assistant"
	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func waitIndex(t *testing.T, a *App, ref SessionRef) {
	t.Helper()
	for until := time.Now().Add(8 * time.Second); time.Now().Before(until); {
		state := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
		if !state.Running && state.Available && state.Code == "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("index did not become ready")
}

func answerDone(t *testing.T, a *App, req AnswerRequest) assistant.Answer {
	t.Helper()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		state := require(t, a.AnswerSnapshot(req))
		if state.Status != "running" {
			return state
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("answer did not finish")
	return assistant.Answer{}
}

func planRequest(ref SessionRef, plan assistant.Plan) QuestionPlanRequest {
	return QuestionPlanRequest{ref, plan.ID, plan.Digest}
}

func TestAssistantEvidenceAndCitations(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	var calls atomic.Int32
	requests := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"training-model"}]}`)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		requests <- string(raw)
		switch {
		case strings.Contains(string(raw), "Где вычисляются экземпляры?"):
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Экземпляры рассчитывает pfin-events [S1]. [S99]\"}}]}\n\ndata: [DONE]\n\n")
		case strings.Contains(string(raw), "Какое окно запрашивает Alerting?"):
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Alerting запрашивает окно в 7 дней [S1].\"}}]}\n\ndata: [DONE]\n\n")
		default:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Текст без ссылок.\"}}]}\n\ndata: [DONE]\n\n")
		}
	}))
	defer server.Close()
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	start := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{start.SessionID}
	waitIndex(t, a, ref)
	if calls.Load() != 0 {
		t.Fatal("opening the workspace contacted the model")
	}
	config := require(t, a.ModelSettings(ref)).Settings
	config.BaseURL = server.URL + "/v1"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	if found := require(t, a.Probe(ref)); !slices.Equal(found.Models, []string{"training-model"}) {
		t.Fatalf("probe with blank model ID: %+v", found)
	}
	config.Model = "training-model"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	noEvidence := a.PrepareQuestion(QuestionRequest{SessionRef: ref, Question: "Какой пароль у сервиса?", Scope: "vault"})
	if noEvidence.OK || noEvidence.Error.Code != "NO_EVIDENCE" || calls.Load() != 1 {
		t.Fatalf("weak evidence: %+v", noEvidence.Error)
	}
	for _, test := range []struct {
		query, path, text, answer string
		line                      int
	}{
		{"Где вычисляются экземпляры?", "Заметки/Финансовый календарь.md", "Сервис pfin-events вычисляет экземпляры", "pfin-events", 9},
		{"Какое окно запрашивает Alerting?", "Заметки/ADR-007.md", "Alerting запрашивает экземпляры на ближайшие 7 дней", "7 дней", 7},
	} {
		question := QuestionRequest{SessionRef: ref, Question: test.query, Scope: "vault"}
		plan := require(t, a.PrepareQuestion(question))
		source := plan.Sources[0]
		if source.Path != test.path || !strings.Contains(source.Text, test.text) || source.FirstLine > test.line || source.LastLine < test.line {
			t.Fatalf("retrieval missed the control passage: %+v", source)
		}
		req := planRequest(ref, plan)
		answerReq := AnswerRequest{ref, require(t, a.Send(req)).RequestID}
		if again := a.Send(req); again.OK || again.Error.Code != "APPROVAL_STALE" {
			t.Fatal("local plan was reused")
		}
		answer := answerDone(t, a, answerReq)
		if answer.Status != "complete" || !strings.Contains(answer.Text, test.answer) || !slices.Equal(answer.CitedIDs, []string{"S1"}) {
			t.Fatalf("control answer: %+v", answer)
		}
		var body struct{ Messages []struct{ Content string } }
		if err := json.Unmarshal([]byte(<-requests), &body); err != nil {
			t.Fatal(err)
		}
		expected := "Вопрос: " + test.query
		for _, source := range plan.Sources {
			expected += "\n\n[" + source.ID + "]\n" + source.Text
		}
		if len(body.Messages) != 2 || body.Messages[1].Content != expected {
			t.Fatal("body did not match the snapshot boundary")
		}
		citationReq := CitationRequest{answerReq, "S1"}
		citation := require(t, a.OpenCitation(citationReq))
		if citation.State != "current" || citation.FileID == "" || citation.Source.Text != source.Text {
			t.Fatalf("citation: %+v", citation)
		}
		if res := a.OpenCitation(CitationRequest{answerReq, "S99"}); res.OK {
			t.Fatal("fabricated source resolved")
		}
		if test.line == 9 {
			if !slices.Equal(answer.UnknownIDs, []string{"S99"}) {
				t.Fatal("unknown ID missing from answer metadata")
			}
			file := filepath.Join(root, filepath.FromSlash(source.Path))
			original, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, append([]byte("\n"), original...), 0600); err != nil {
				t.Fatal(err)
			}
			moved := require(t, a.OpenCitation(citationReq))
			if moved.State != "changed" || moved.Source.Text != source.Text || moved.Line != citation.Line+1 {
				t.Fatalf("moved citation: %+v", moved)
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if gone := require(t, a.OpenCitation(citationReq)); gone.State != "missing" || gone.Line != 0 || gone.Source.Text != source.Text {
				t.Fatalf("deleted citation: %+v", gone)
			}
			if err := os.WriteFile(file, original, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	from := require(t, a.ResolveLink(LinkRequest{ref, start.InitialFileID, "Заметки/ADR-007.md"}))
	file := require(t, a.ReadFile(FileRequest{ref, from.ID}))
	text := "только черновик 🌿"
	hash := sha256.Sum256([]byte(text))
	selection := assistant.Selection{Text: text, Digest: hex.EncodeToString(hash[:]), FirstLine: 1, Column: 1, Revision: file.Revision, EditSeq: 1, Draft: true}
	draft := QuestionRequest{SessionRef: ref, Scope: "selection", ScopeID: from.ID, Question: "Объясни выделение", Selection: &selection}
	plan := require(t, a.PrepareQuestion(draft))
	if len(plan.Sources) != 1 || plan.Sources[0].Text != text || !plan.Sources[0].Draft {
		t.Fatalf("selection: %+v", plan)
	}
	opened := require(t, a.Send(planRequest(ref, plan)))
	uncited := answerDone(t, a, AnswerRequest{ref, opened.RequestID})
	if len(uncited.CitedIDs) != 0 || strings.Contains(<-requests, "Alerting") {
		t.Fatal("draft sent neighbouring text or made a citation")
	}
	foreign := SessionRef{uuid.NewString()}
	draft.SessionRef = foreign
	if a.PrepareQuestion(draft).OK || a.OpenCitation(CitationRequest{AnswerRequest{foreign, opened.RequestID}, "S1"}).OK {
		t.Fatal("assistant crossed a session boundary")
	}
}

func TestAssistantStopAndSessionSwitch(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	started, cancelled := make(chan struct{}, 2), make(chan struct{}, 2)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Начало\"}}]}\n\n")
		w.(http.Flusher).Flush()
		started <- struct{}{}
		select {
		case <-r.Context().Done():
			cancelled <- struct{}{}
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()
	picker := &testDialogs{directory: root}
	a := New(t.Context(), home, picker, true)
	t.Cleanup(func() { Shutdown(a) })
	events := make(chan assistant.Event, 40)
	SetAnswerPublisher(a, func(event assistant.Event) { events <- event })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.BaseURL, config.Model = server.URL+"/v1", "training-model"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	question := QuestionRequest{SessionRef: ref, Question: "pfin-events", Scope: "vault"}
	doneCount := 0
	for run := 0; run < 2; run++ {
		plan := require(t, a.PrepareQuestion(question))
		req := AnswerRequest{ref, require(t, a.Send(planRequest(ref, plan))).RequestID}
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("server did not start")
		}
		select {
		case event := <-events:
			if event.Topic != "answer.delta" || event.Seq != 1 || event.Data.Text != "Начало" {
				t.Fatalf("unexpected first event: %+v", event)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("delta was not published")
		}
		if run == 0 {
			require(t, a.Stop(req))
			require(t, a.Stop(req))
			result := answerDone(t, a, req)
			if result.Status != "cancelled" || result.Text != "Начало" || result.Seq != 2 {
				t.Fatalf("cancelled answer: %+v", result)
			}
			event := <-events
			if event.Topic != "answer.done" || event.Seq != 2 || event.Data.Status != "cancelled" {
				t.Fatalf("final event: %+v", event)
			}
			doneCount++
		} else {
			picker.directory = fixture(t)
			second := require(t, a.ChooseVault(ChooseRequest{})).Session
			if a.AnswerSnapshot(req).OK || a.AnswerSnapshot(AnswerRequest{SessionRef{second.SessionID}, req.RequestID}).OK {
				t.Fatal("answer remained visible after switching")
			}
		}
		select {
		case <-cancelled:
		case <-time.After(5 * time.Second):
			t.Fatal("provider request did not cancel")
		}
	}
	if doneCount != 1 || requests.Load() != 2 || len(events) != 0 {
		t.Fatal("duplicate HTTP request, terminal result or old-session event")
	}
}

func TestAssistantFolderBoundary(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	for name, text := range map[string]string{
		"Заметки/Внутри.md": "Код event_scope связан с [[Снаружи]].",
		"Снаружи.md":        "Код event_scope находится в другом каталоге.",
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	waitIndex(t, a, ref)
	settings := require(t, a.ModelSettings(ref)).Settings
	settings.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, settings}))
	tree := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: opened.RootID, Limit: 30}))
	folder := slices.IndexFunc(tree.Items, func(node vault.Node) bool { return node.Path == "Заметки" })
	if folder == -1 {
		t.Fatal("fixture folder unavailable")
	}
	request := QuestionRequest{SessionRef: ref, Scope: "folder", ScopeID: tree.Items[folder].ID, Question: "Код event_scope"}
	for _, source := range require(t, a.PrepareQuestion(request)).Sources {
		if strings.Contains(source.Text, "в другом каталоге") || !strings.HasPrefix(source.Path, "Заметки/") {
			t.Fatal("a linked source escaped the selected folder")
		}
	}
	request.Scope, request.ScopeID = "vault", ""
	sources := require(t, a.PrepareQuestion(request)).Sources
	if !slices.ContainsFunc(sources, func(source assistant.Source) bool { return source.Path == "Снаружи.md" }) {
		t.Fatal("whole-vault request did not include the control source")
	}
}

func TestAssistantExternalEvidenceBoundary(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	put := func(name, text string) {
		t.Helper()
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const first = "Контрольный event_scope описывает вычислительный модуль. [[Связь]] [[Запрет]]"
	put("Разрешено/Источник.md", first)
	put("Разрешено/Связь.md", "Контрольный event_scope описывает связанный вычислительный модуль.")
	put("Разрешено/Закрыто/Запрет.md", "event_scope закрытый вычислительный материал.")
	put("Разрешено2/Сосед.md", "event_scope вычислительный соседний материал.")
	for i := range 40 {
		put(fmt.Sprintf("Разрешено/Закрыто/%02d.md", i), "event_scope event_scope")
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	waitIndex(t, a, ref)
	settings := assistant.Settings{Mode: assistant.ExternalReview, ProfileID: assistant.RouterProfile,
		Model: "test/model", ContextTokens: 8192, OutputTokens: 1024}
	require(t, a.SaveProfile(ModelSettingsRequest{ref, settings}))
	question := QuestionRequest{SessionRef: ref, Scope: "vault", Question: "event_scope"}
	if result := a.PrepareQuestion(question); result.OK || result.Error.Code != "POLICY_DENIED" {
		t.Fatalf("empty allow list: %+v", result)
	}
	settings.AllowDirs, settings.DenyPaths = []string{"РАЗРЕШЕНО"}, []string{"разрешено/закрыто"}
	require(t, a.SaveProfile(ModelSettingsRequest{ref, settings}))
	for _, query := range []string{"event_scope", "вычисления"} {
		question.Question = query
		plan := require(t, a.PrepareQuestion(question))
		if len(plan.Sources) != 2 {
			t.Fatalf("%q: got %d eligible sources", query, len(plan.Sources))
		}
		for _, source := range plan.Sources {
			if source.Path != "Разрешено/Источник.md" && source.Path != "Разрешено/Связь.md" {
				t.Fatal("external policy leaked a forbidden candidate")
			}
		}
	}
	walk := func(parent, name string) vault.Node {
		t.Helper()
		tree := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: parent, Limit: 200}))
		for _, node := range tree.Items {
			if node.Name == name {
				return node
			}
		}
		t.Fatalf("missing node %s", name)
		return vault.Node{}
	}
	folder := walk(opened.RootID, "Разрешено")
	file := walk(folder.ID, "Источник.md")
	deny := walk(walk(folder.ID, "Закрыто").ID, "Запрет.md")
	question.Scope, question.ScopeID, question.Overview = "document", deny.ID, true
	if result := a.PrepareQuestion(question); result.OK || result.Error.Code != "POLICY_DENIED" {
		t.Fatalf("forbidden document overview: %+v", result)
	}
	question.ScopeID = file.ID
	require(t, a.PrepareQuestion(question))
	doc := require(t, a.ReadFile(FileRequest{ref, file.ID}))
	text := "Контрольный event_scope"
	sum := sha256.Sum256([]byte(text))
	question.Scope, question.Overview = "selection", false
	question.Selection = &assistant.Selection{Text: text, Start: 0, FirstLine: 1, Column: 1,
		Revision: doc.Revision, Digest: hex.EncodeToString(sum[:])}
	snapshot := require(t, a.PrepareQuestion(question))
	if len(snapshot.Sources) != 1 || snapshot.Sources[0].Text != text {
		t.Fatal("external selection included other text")
	}
	a.current.index.Close()
	outside := t.TempDir()
	if err := os.Rename(filepath.Join(root, "Разрешено"), filepath.Join(root, "Перенесено")); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(root, "Разрешено"), outside)
	if result := a.PrepareQuestion(question); result.OK {
		t.Fatal("a replaced directory was accepted")
	}
}

type modelTransportFunc func(*http.Request) (*http.Response, error)

func (f modelTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAssistantExternalBridgeConfirmation(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	payloads := make(chan string, 2)
	a.assistantTransport = modelTransportFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != "https://openrouter.ai/api/v1/chat/completions" {
			t.Error("unexpected provider request")
		}
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		payloads <- string(raw)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			"data: {\"choices\":[{\"delta\":{\"content\":\"Учебный ответ [S1]\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))}, nil
	})
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	waitIndex(t, a, ref)
	config := assistant.Settings{Mode: assistant.LocalOnly, ProfileID: assistant.RouterProfile, Model: "test/model",
		ContextTokens: 8192, OutputTokens: 1024, AllowDirs: []string{"Заметки"}}
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	require(t, a.SetSecret(ModelSecretRequest{SessionRef: ref, ProfileID: assistant.RouterProfile, Secret: "synthetic-bridge"}))
	defer func() {
		if !a.SetSecret(ModelSecretRequest{SessionRef: ref, ProfileID: assistant.RouterProfile}).OK {
			t.Error("could not clear the test credential")
		}
	}()
	if result := a.Probe(ref); result.OK || result.Error.Code != "POLICY_DENIED" {
		t.Fatalf("blocked probe: %+v", result)
	}
	if result := a.Send(QuestionPlanRequest{ref, uuid.NewString(), strings.Repeat("0", 64)}); result.OK || result.Error.Code != "POLICY_DENIED" {
		t.Fatalf("blocked direct send: %+v", result)
	}
	config.Mode = assistant.ExternalReview
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	question := QuestionRequest{SessionRef: ref, Scope: "vault", Question: "pfin-events"}
	plan := require(t, a.PrepareQuestion(question))
	request := planRequest(ref, plan)
	if result := a.Send(request); result.OK || result.Error.Code != "APPROVAL_REQUIRED" {
		t.Fatalf("implicit approval: %+v", result)
	}
	other := request
	other.SessionID = uuid.NewString()
	if result := a.ConfirmQuestion(other); result.OK || result.Error.Code != "SESSION_CLOSED" {
		t.Fatalf("foreign session: %+v", result)
	}
	other = request
	other.PlanID = "../not-an-id"
	if result := a.ConfirmQuestion(other); result.OK || result.Error.Code != "APPROVAL_STALE" {
		t.Fatalf("invalid ID: %+v", result)
	}
	refined := require(t, a.RefinePlan(RefineQuestionRequest{request, []string{plan.Sources[0].ID}}))
	if result := a.ConfirmQuestion(request); result.OK || result.Error.Code != "APPROVAL_STALE" {
		t.Fatalf("refined plan reused: %+v", result)
	}
	if len(payloads) != 0 {
		t.Fatal("blocked bridge calls reached HTTP")
	}
	started := require(t, a.ConfirmQuestion(planRequest(ref, refined)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Status != "complete" || len(payloads) != 1 || <-payloads != refined.Preview.JSON {
		t.Fatal("confirmed request differs from the preview")
	}
}
