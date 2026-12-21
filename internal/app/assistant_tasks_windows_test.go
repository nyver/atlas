package app

import (
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"atlas/internal/assistant"
	"atlas/internal/render"
	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

// editTransport answers every generation with the scripted text and counts calls.
func editTransport(a *App, response string, calls *atomic.Int32) {
	a.assistantTransport = modelTransportFunc(func(req *http.Request) (*http.Response, error) {
		calls.Add(1)
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			return nil, err
		}
		quoted := strings.ReplaceAll(response, "\\", "\\\\")
		quoted = strings.ReplaceAll(quoted, "\"", "\\\"")
		quoted = strings.ReplaceAll(quoted, "\n", "\\n")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			"data: {\"choices\":[{\"delta\":{\"content\":\"" + quoted + "\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))}, nil
	})
}

func putNote(t *testing.T, root, name, text string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestApplyEditConfirmRejectAndSourceChanged(t *testing.T) {
	root := fixture(t)
	putNote(t, root, "Заметки/Правка.md", "старая строка\n")
	var calls atomic.Int32
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	editTransport(a, "```edit\nновая строка\n```", &calls)
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	node := require(t, a.ResolveLink(LinkRequest{ref, session.InitialFileID, "Заметки/Правка.md"}))
	request := QuestionRequest{SessionRef: ref, Question: "Замени строку", Scope: "document", ScopeID: node.ID, Mode: assistant.ModeEdit}
	plan := require(t, a.PrepareQuestion(request))
	if plan.Mode != assistant.ModeEdit {
		t.Fatalf("edit plan mode: %+v", plan)
	}
	started := require(t, a.Send(planRequest(ref, plan)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Status != "complete" || answer.Draft == nil || len(answer.Draft.Edits) != 1 {
		t.Fatalf("edit answer: %+v", answer)
	}
	results := require(t, a.ApplyEdit(ApplyEditRequest{SessionRef: ref, RequestID: started.RequestID}))
	if len(results) != 1 || results[0].Status != "applied" || results[0].FileID != node.ID {
		t.Fatalf("apply results: %+v", results)
	}
	if doc := require(t, a.ReadFile(FileRequest{ref, node.ID})); doc.Text != "новая строка\n" || doc.Revision != results[0].Revision {
		t.Fatalf("applied document: %+v", doc)
	}
	// Rejection discards the draft without touching files.
	plan = require(t, a.PrepareQuestion(request))
	started = require(t, a.Send(planRequest(ref, plan)))
	answerDone(t, a, AnswerRequest{ref, started.RequestID})
	before := require(t, a.ReadFile(FileRequest{ref, node.ID}))
	require(t, a.RejectEdit(AnswerRequest{ref, started.RequestID}))
	if result := a.ApplyEdit(ApplyEditRequest{SessionRef: ref, RequestID: started.RequestID}); result.OK || result.Error.Code != "DRAFT_INVALID" {
		t.Fatalf("rejected draft applied: %+v", result)
	}
	if after := require(t, a.ReadFile(FileRequest{ref, node.ID})); after.Revision != before.Revision {
		t.Fatal("rejection changed the file")
	}
	// A concurrent disk change blocks the apply with SOURCE_CHANGED.
	plan = require(t, a.PrepareQuestion(request))
	started = require(t, a.Send(planRequest(ref, plan)))
	answerDone(t, a, AnswerRequest{ref, started.RequestID})
	putNote(t, root, "Заметки/Правка.md", "внешнее изменение\n")
	results = require(t, a.ApplyEdit(ApplyEditRequest{SessionRef: ref, RequestID: started.RequestID}))
	if len(results) != 1 || results[0].Status != "source_changed" || results[0].Error.Code != "SOURCE_CHANGED" {
		t.Fatalf("stale apply: %+v", results)
	}
	if raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash("Заметки/Правка.md"))); err != nil || string(raw) != "внешнее изменение\n" {
		t.Fatalf("stale apply wrote the file: %q %v", raw, err)
	}
}

func TestApplyEditPartialFailureAndRetry(t *testing.T) {
	root := fixture(t)
	putNote(t, root, "Заметки/Правка.md", "первый editmulti\n")
	putNote(t, root, "Заметки/Правка2.md", "второй editmulti\n")
	var calls atomic.Int32
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	editTransport(a, "FILE: Заметки/Правка.md\n```edit\nпервый новый\n```\nFILE: Заметки/Правка2.md\n```edit\nвторой новый\n```", &calls)
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	first := require(t, a.ResolveLink(LinkRequest{ref, session.InitialFileID, "Заметки/Правка.md"}))
	second := require(t, a.ResolveLink(LinkRequest{ref, session.InitialFileID, "Заметки/Правка2.md"}))
	if err := os.Chmod(filepath.Join(root, filepath.FromSlash("Заметки/Правка2.md")), 0400); err != nil {
		t.Fatal(err)
	}
	request := QuestionRequest{SessionRef: ref, Question: "editmulti", Scope: "vault", Mode: assistant.ModeEdit}
	plan := require(t, a.PrepareQuestion(request))
	if len(plan.Sources) < 2 {
		t.Fatalf("multi-edit sources: %+v", plan)
	}
	started := require(t, a.Send(planRequest(ref, plan)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Draft == nil || len(answer.Draft.Edits) != 2 {
		t.Fatalf("multi draft: %+v", answer)
	}
	results := require(t, a.ApplyEdit(ApplyEditRequest{SessionRef: ref, RequestID: started.RequestID}))
	byPath := map[string]EditApplyResult{}
	for _, result := range results {
		byPath[result.Path] = result
	}
	if byPath["Заметки/Правка.md"].Status != "applied" || byPath["Заметки/Правка2.md"].Status != "failed" {
		t.Fatalf("partial results: %+v", results)
	}
	if doc := require(t, a.ReadFile(FileRequest{ref, first.ID})); doc.Text != "первый новый\n" {
		t.Fatalf("successful file lost its result: %+v", doc)
	}
	if err := os.Chmod(filepath.Join(root, filepath.FromSlash("Заметки/Правка2.md")), 0600); err != nil {
		t.Fatal(err)
	}
	results = require(t, a.ApplyEdit(ApplyEditRequest{SessionRef: ref, RequestID: started.RequestID,
		Paths: []string{"Заметки/Правка2.md"}}))
	if len(results) != 1 || results[0].Status != "applied" {
		t.Fatalf("retry results: %+v", results)
	}
	if doc := require(t, a.ReadFile(FileRequest{ref, second.ID})); doc.Text != "второй новый\n" {
		t.Fatalf("retried file: %+v", doc)
	}
}

func TestConfirmGenerateCreateConflictAndCancel(t *testing.T) {
	root := fixture(t)
	var calls atomic.Int32
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	editTransport(a, "# ADR-Тест\n\nРешение по материалам [S1].", &calls)
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	request := QuestionRequest{SessionRef: ref, Question: "pfin-events", Scope: "vault", Mode: assistant.ModeGenerate, DocType: "adr"}
	plan := require(t, a.PrepareQuestion(request))
	started := require(t, a.Send(planRequest(ref, plan)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Draft == nil || answer.Draft.Document == nil || answer.Draft.Document.Type != "adr" {
		t.Fatalf("generate draft: %+v", answer)
	}
	created := require(t, a.ConfirmGenerate(GenerateConfirmRequest{SessionRef: ref, RequestID: started.RequestID,
		ParentID: session.RootID, Name: "ADR-Тест"}))
	if created.Node.Path != "ADR-Тест.md" {
		t.Fatalf("created node: %+v", created.Node)
	}
	doc := require(t, a.ReadFile(FileRequest{ref, created.Node.ID}))
	if doc.Text != "# ADR-Тест\n\nРешение по материалам [S1]." || doc.Revision != created.Revision {
		t.Fatalf("generated document: %+v", doc)
	}
	conflict := a.ConfirmGenerate(GenerateConfirmRequest{SessionRef: ref, RequestID: started.RequestID,
		ParentID: session.RootID, Name: "ADR-Тест"})
	if conflict.OK || conflict.Error.Code != "NAME_TAKEN" {
		t.Fatalf("name conflict: %+v", conflict)
	}
	if snapshot := require(t, a.AnswerSnapshot(AnswerRequest{ref, started.RequestID})); snapshot.Draft == nil ||
		snapshot.Draft.Document == nil || snapshot.Draft.Document.Text == "" {
		t.Fatal("conflict lost the generated text")
	}
	// Cancelling the preview creates nothing.
	plan = require(t, a.PrepareQuestion(request))
	started = require(t, a.Send(planRequest(ref, plan)))
	answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if _, err := os.Stat(filepath.Join(root, "ADR-Отмена.md")); !os.IsNotExist(err) {
		t.Fatal("cancelled preview created a file")
	}
}

func TestCommandExampleLaunchAndPolicyDenial(t *testing.T) {
	root := fixture(t)
	putNote(t, root, "Команды/Architecture Review.md",
		"---\nname: Architecture Review\nscope: current-folder\nprovider: local\nmode: review\n---\nПроверь архитектуру текущей папки.")
	putNote(t, root, "Команды/Внешняя.md",
		"---\nname: External\nscope: vault\nprovider: router\nmode: question\n---\nВнешний промпт.")
	var calls atomic.Int32
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	editTransport(a, "NO_FINDINGS", &calls)
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	commands := require(t, a.ListCommands(ref))
	byPath := map[string]assistant.CommandView{}
	for _, command := range commands {
		byPath[command.Path] = command
	}
	example := byPath["Команды/Architecture Review.md"]
	if example.Name != "Architecture Review" || !example.Available || example.Mode != assistant.ModeReview {
		t.Fatalf("example command: %+v", example)
	}
	external := byPath["Команды/Внешняя.md"]
	if external.Available || external.Reason == "" {
		t.Fatalf("external command under LOCAL_ONLY: %+v", external)
	}
	tree := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 50}))
	var folder vault.Node
	for _, node := range tree.Items {
		if node.Path == "Заметки" {
			folder = node
		}
	}
	if folder.ID == "" {
		t.Fatal("fixture folder missing")
	}
	request := QuestionRequest{SessionRef: ref, Question: "pfin-events", Scope: "folder", ScopeID: folder.ID,
		CommandID: "Команды/Architecture Review.md"}
	plan := require(t, a.PrepareQuestion(request))
	if plan.Mode != assistant.ModeReview {
		t.Fatalf("command plan: %+v", plan)
	}
	started := require(t, a.Send(planRequest(ref, plan)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Status != "complete" || answer.Draft == nil || len(answer.Draft.Findings) != 0 || calls.Load() != 1 {
		t.Fatalf("command answer: %+v", answer)
	}
	blocked := a.PrepareQuestion(QuestionRequest{SessionRef: ref, Question: "вопрос", Scope: "vault",
		CommandID: "Команды/Внешняя.md"})
	if blocked.OK || blocked.Error.Code != "POLICY_DENIED" || calls.Load() != 1 {
		t.Fatalf("external command reached the model: %+v", blocked)
	}
}

func TestChangeRangeBridge(t *testing.T) {
	root := fixture(t)
	var calls atomic.Int32
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	editTransport(a, "Изменилась версия документа [S1].", &calls)
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndex(t, a, ref)
	config := require(t, a.ModelSettings(ref)).Settings
	config.Model = "training"
	require(t, a.SaveProfile(ModelSettingsRequest{ref, config}))
	from, to := strings.Repeat("a", 40), strings.Repeat("b", 40)
	blocked := a.ChangeRange(ChangeRangeRequest{JobRequest{ref, uuid.NewString()}, from, to})
	if blocked.OK || (blocked.Error.Code != "GIT_UNTRUSTED" && blocked.Error.Code != "GIT_UNAVAILABLE") {
		t.Fatalf("untrusted range: %+v", blocked)
	}
	settings := require(t, a.GitSettings(ref))
	if !settings.Available {
		t.Skip("Git for Windows unavailable")
	}
	require(t, a.InitRepository(GitInitRequest{JobRequest{ref, uuid.NewString()}, root, "main"}))
	exe := findGitExe()
	if exe == "" {
		t.Skip("Git for Windows unavailable")
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, data)
		}
		return strings.TrimSpace(string(data))
	}
	git("config", "user.name", "Atlas Test")
	git("config", "user.email", "atlas@example.invalid")
	git("config", "commit.gpgsign", "false")
	putNote(t, root, "Заметки/Версия.md", "первая версия\n")
	git("add", "--", "Заметки/Версия.md")
	git("commit", "-m", "first")
	base := git("rev-parse", "HEAD")
	putNote(t, root, "Заметки/Версия.md", "вторая версия\n")
	git("add", "--", "Заметки/Версия.md")
	git("commit", "-m", "second")
	head := git("rev-parse", "HEAD")
	statusBefore := git("status", "--porcelain")
	read := require(t, a.ChangeRange(ChangeRangeRequest{JobRequest{ref, uuid.NewString()}, base, head}))
	if read.Total != 1 || len(read.Files) != 1 || read.Files[0].Path != "Заметки/Версия.md" ||
		!strings.Contains(read.Files[0].Diff, "+вторая версия") {
		t.Fatalf("bridge range: %+v", read)
	}
	question := QuestionRequest{SessionRef: ref, Question: "Объясни изменения", Scope: "vault",
		Mode: assistant.ModeChangeReview, FromCommit: base, ToCommit: head}
	plan := require(t, a.PrepareQuestion(question))
	if plan.Mode != assistant.ModeChangeReview || len(plan.Sources) != 1 {
		t.Fatalf("change plan: %+v", plan)
	}
	started := require(t, a.Send(planRequest(ref, plan)))
	answer := answerDone(t, a, AnswerRequest{ref, started.RequestID})
	if answer.Status != "complete" || answer.Draft == nil || answer.Draft.Change == nil || len(answer.Draft.Change.Files) != 1 {
		t.Fatalf("change answer: %+v", answer)
	}
	if status := git("status", "--porcelain"); status != statusBefore {
		t.Fatalf("analysis changed the worktree: %s", status)
	}
}

func TestValidateDiagramBoundaries(t *testing.T) {
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: fixture(t)}, false)
	t.Cleanup(func() { Shutdown(a) })
	s := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{s.SessionID}
	base := ValidateDiagramRequest{SessionRef: ref, JobID: uuid.NewString(), Engine: "mermaid", Source: "flowchart LR\nA-->B"}
	for _, scenario := range []struct {
		code string
		edit func(*ValidateDiagramRequest)
	}{
		{"SESSION_CLOSED", func(req *ValidateDiagramRequest) { req.SessionID = uuid.NewString() }},
		{"INVALID_OPERATION", func(req *ValidateDiagramRequest) { req.JobID = "other" }},
		{"INVALID_OPERATION", func(req *ValidateDiagramRequest) { req.Engine = "svg" }},
		{"INVALID_OPERATION", func(req *ValidateDiagramRequest) { req.Source = "" }},
		{"UNSUPPORTED", func(req *ValidateDiagramRequest) { req.Source = "\xff\xfe" }},
		{"LIMIT", func(req *ValidateDiagramRequest) { req.Source = strings.Repeat("a", render.MaxSource+1) }},
	} {
		request := base
		scenario.edit(&request)
		if response := a.ValidateDiagram(request); response.OK || response.Error.Code != scenario.code {
			t.Fatalf("Expected %s, got %+v", scenario.code, response.Error)
		}
	}
	// A valid diagram either renders (insertion available) or reports the
	// engine state; the source stays readable as text in both cases.
	valid := require(t, a.ValidateDiagram(base))
	if (valid.Asset == nil) == (valid.Diagnostic == nil) {
		t.Fatalf("valid diagram outcome: %+v", valid)
	}
	// Broken syntax never yields a picture, so insertion stays blocked.
	broken := base
	broken.JobID = uuid.NewString()
	broken.Source = "flowchart LR\nA-->"
	response := require(t, a.ValidateDiagram(broken))
	if response.Asset != nil || response.Diagnostic == nil {
		t.Fatalf("broken diagram outcome: %+v", response)
	}
	// PlantUML without a configured engine reports availability, not a picture.
	plant := base
	plant.JobID = uuid.NewString()
	plant.Engine = "plantuml"
	plant.Source = "Alice -> Bob: Привет"
	plantResponse := require(t, a.ValidateDiagram(plant))
	if plantResponse.Asset != nil || plantResponse.Diagnostic == nil {
		t.Fatalf("unavailable plantuml outcome: %+v", plantResponse)
	}
}

func TestValidateDiagramScaleBoundaries(t *testing.T) {
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: fixture(t)}, false)
	t.Cleanup(func() { Shutdown(a) })
	s := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{s.SessionID}
	base := ValidateDiagramRequest{SessionRef: ref, JobID: uuid.NewString(), Engine: "mermaid", Source: "flowchart LR\nA-->B"}
	for _, scale := range []float64{0.4, 3.1, math.NaN()} {
		request := base
		request.Scale = scale
		if response := a.ValidateDiagram(request); response.OK || response.Error.Code != "INVALID_OPERATION" {
			t.Fatalf("Scale %v: expected INVALID_OPERATION, got %+v", scale, response.Error)
		}
	}
	for _, scale := range []float64{0, 0.5, 3} {
		request := base
		request.JobID = uuid.NewString()
		request.Scale = scale
		response := require(t, a.ValidateDiagram(request))
		if (response.Asset == nil) == (response.Diagnostic == nil) {
			t.Fatalf("Scale %v outcome: %+v", scale, response)
		}
	}
}

func findGitExe() string {
	for _, directory := range []string{os.Getenv("ProgramW6432"), os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
		if directory == "" {
			continue
		}
		candidate := filepath.Join(directory, "Git", "cmd", "git.exe")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}
