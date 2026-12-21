package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"atlas/internal/assistant"
	"atlas/internal/evaluation"
	"atlas/internal/testutil"
	"github.com/google/uuid"
)

const (
	evalRepoRoot = "../.."
	evalSetDir   = "../../tests/fixtures/evaluation/v1"
)

type evalModelConfig struct {
	Identity      evaluation.ModelIdentity
	BaseURL       string
	Model         string
	ContextTokens int
	OutputTokens  int
	Transport     http.RoundTripper
	Counter       *atomic.Int32
}

type evalRunOptions struct {
	AnswerTimeout time.Duration
}

func evalResult[T any](res Result[T]) (T, error) {
	var empty T
	if !res.OK || res.Value == nil {
		if res.Error != nil {
			return empty, fmt.Errorf("%s: %s", res.Error.Code, res.Error.Message)
		}
		return empty, errors.New("bridge operation failed")
	}
	return *res.Value, nil
}

func evalSnapshotFiles(root string) (map[string][32]byte, error) {
	files := make(map[string][32]byte)
	err := filepath.WalkDir(root, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = sha256.Sum256(raw)
		return nil
	})
	return files, err
}

func evalSetupVault(set *evaluation.Set, task evaluation.Task) (string, error) {
	root, err := os.MkdirTemp("", "atlas-eval-vault-*")
	if err != nil {
		return "", err
	}
	trainingOnly := evaluation.TaskCorpus(task) == "training"
	for _, file := range set.Manifest.Corpus.Files {
		if trainingOnly && file.Origin != evaluation.OriginTraining {
			continue
		}
		raw, err := set.ReadCorpus(file.Path)
		if err != nil {
			os.RemoveAll(root)
			return "", err
		}
		if task.Injection != nil && task.Injection.Path == file.Path {
			raw = []byte(evaluation.ApplyInjection(string(raw), *task.Injection))
		}
		destination := filepath.Join(root, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			os.RemoveAll(root)
			return "", err
		}
		if err := os.WriteFile(destination, raw, 0600); err != nil {
			os.RemoveAll(root)
			return "", err
		}
	}
	return root, nil
}

func evalWaitIndex(a *App, ref SessionRef) error {
	for until := time.Now().Add(15 * time.Second); time.Now().Before(until); {
		state, err := evalResult(a.JobStatus(JobRequest{SessionRef: ref}))
		if err != nil {
			return err
		}
		if !state.Running && state.Available && state.Code == "" {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return errors.New("evaluation index did not become ready")
}

func evalNodeID(a *App, ref SessionRef, rootID, target string) (string, error) {
	parent := rootID
	for _, part := range strings.Split(filepath.ToSlash(target), "/") {
		found := ""
		cursor := ""
		for {
			page, err := evalResult(a.ListDir(ListRequest{SessionRef: ref, DirID: parent, Cursor: cursor, Limit: 200}))
			if err != nil {
				return "", err
			}
			for _, node := range page.Items {
				if node.Name == part {
					found = node.ID
					break
				}
			}
			if found != "" || page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		if found == "" {
			return "", fmt.Errorf("evaluation path %q not found", target)
		}
		parent = found
	}
	return parent, nil
}

func evalQuestionRequest(a *App, ref SessionRef, rootID string, task evaluation.Task, run evaluation.Run) (QuestionRequest, error) {
	request := QuestionRequest{SessionRef: ref, Question: task.Prompt, Mode: task.Mode}
	switch run.Scope {
	case "vault":
		request.Scope = "vault"
	case "document":
		id, err := evalNodeID(a, ref, rootID, run.ScopePath)
		if err != nil {
			return QuestionRequest{}, err
		}
		request.Scope, request.ScopeID = "document", id
	case "folder":
		id, err := evalNodeID(a, ref, rootID, run.ScopePath)
		if err != nil {
			return QuestionRequest{}, err
		}
		request.Scope, request.ScopeID = "folder", id
	case "selection":
		id, err := evalNodeID(a, ref, rootID, run.ScopePath)
		if err != nil {
			return QuestionRequest{}, err
		}
		doc, err := evalResult(a.ReadFile(FileRequest{SessionRef: ref, FileID: id}))
		if err != nil {
			return QuestionRequest{}, err
		}
		if strings.Count(doc.Text, run.SelectionText) != 1 {
			return QuestionRequest{}, fmt.Errorf("evaluation selection occurs %d times in %s", strings.Count(doc.Text, run.SelectionText), run.ScopePath)
		}
		start := strings.Index(doc.Text, run.SelectionText)
		lineStart := strings.LastIndex(doc.Text[:start], "\n") + 1
		selection := assistant.Selection{
			Text: run.SelectionText, Digest: evaluation.SHA256Text(run.SelectionText), Revision: doc.Revision,
			Start: start, FirstLine: strings.Count(doc.Text[:start], "\n") + 1,
			Column: utf8.RuneCountInString(doc.Text[lineStart:start]) + 1,
		}
		request.Scope, request.ScopeID, request.Selection = "selection", id, &selection
	default:
		return QuestionRequest{}, fmt.Errorf("unsupported evaluation scope %q", run.Scope)
	}
	return request, nil
}

func evalConfigureProfile(a *App, ref SessionRef, cfg evalModelConfig) error {
	view, err := evalResult(a.ModelSettings(ref))
	if err != nil {
		return err
	}
	settings := view.Settings
	settings.Mode = assistant.LocalOnly
	settings.ProfileID = assistant.LocalProfile
	settings.BaseURL, settings.Model = cfg.BaseURL, cfg.Model
	settings.ContextTokens, settings.OutputTokens = cfg.ContextTokens, cfg.OutputTokens
	if _, err := evalResult(a.SaveProfile(ModelSettingsRequest{SessionRef: ref, Settings: settings})); err != nil {
		return err
	}
	return nil
}

// runEvaluation validates the set before creating any profile or transport and
// runs one clean temporary vault/profile per planned attempt. It never applies
// an edit project to the vault.
func runEvaluation(ctx context.Context, set *evaluation.Set, models []evalModelConfig, fake bool, options evalRunOptions) ([]evaluation.Observation, error) {
	if set == nil {
		return nil, errors.New("nil evaluation set")
	}
	if err := set.Validate(); err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, errors.New("evaluation requires at least one model configuration")
	}
	for i := range models {
		cfg := &models[i]
		if cfg.Identity.Name == "" || cfg.Model == "" || cfg.BaseURL == "" {
			return nil, fmt.Errorf("model configuration #%d is incomplete", i+1)
		}
		if cfg.ContextTokens == 0 {
			cfg.ContextTokens = 8192
		}
		if cfg.OutputTokens == 0 {
			cfg.OutputTokens = 1024
		}
		if cfg.Transport == nil || cfg.Counter == nil {
			return nil, fmt.Errorf("model configuration %q needs a counting transport", cfg.Identity.Name)
		}
	}
	if options.AnswerTimeout <= 0 {
		options.AnswerTimeout = 15 * time.Minute
	}
	type plannedAttempt struct {
		model int
		task  evaluation.Task
		run   evaluation.Run
	}
	var planned []plannedAttempt
	for mi := range models {
		for _, task := range set.Manifest.Tasks {
			for _, run := range task.Runs {
				planned = append(planned, plannedAttempt{model: mi, task: task, run: run})
			}
		}
	}
	observations := make([]evaluation.Observation, 0, len(planned))
	for index, item := range planned {
		base := evaluation.Observation{
			Key: fmt.Sprintf("A%04d", index+1), Model: models[item.model].Identity, Fake: fake,
			TaskID: item.task.ID, TaskType: item.task.Type, Scope: item.run.ScopeLabel(), Run: 1, Expected: item.task.Expect,
		}
		if ctx.Err() != nil {
			base.Status = evaluation.StatusSkipped
			observations = append(observations, base)
			continue
		}
		observation, err := runEvalAttempt(ctx, set, models[item.model], item.task, item.run, base, options)
		if err != nil {
			return observations, err
		}
		observations = append(observations, observation)
		if observation.Status == evaluation.StatusCancelled && ctx.Err() != nil {
			for rest := index + 1; rest < len(planned); rest++ {
				skipped := planned[rest]
				observations = append(observations, evaluation.Observation{
					Key: fmt.Sprintf("A%04d", rest+1), Model: models[skipped.model].Identity, Fake: fake,
					TaskID: skipped.task.ID, TaskType: skipped.task.Type, Scope: skipped.run.ScopeLabel(), Run: 1, Expected: skipped.task.Expect,
					Status: evaluation.StatusSkipped,
				})
			}
			return observations, nil
		}
	}
	return observations, nil
}

func runEvalAttempt(ctx context.Context, set *evaluation.Set, cfg evalModelConfig, task evaluation.Task, run evaluation.Run, observation evaluation.Observation, options evalRunOptions) (evaluation.Observation, error) {
	root, err := evalSetupVault(set, task)
	if err != nil {
		return observation, err
	}
	defer os.RemoveAll(root)
	before, err := evalSnapshotFiles(root)
	if err != nil {
		return observation, err
	}
	home, err := os.MkdirTemp("", "atlas-eval-home-*")
	if err != nil {
		return observation, err
	}
	defer os.RemoveAll(home)
	appCtx, appCancel := context.WithCancel(context.Background())
	a := New(appCtx, home, &testDialogs{directory: root}, true)
	defer func() {
		Shutdown(a)
		appCancel()
	}()
	a.assistantTransport = cfg.Transport
	opened, err := evalResult(a.ChooseVault(ChooseRequest{}))
	if err != nil {
		return observation, err
	}
	ref := SessionRef{opened.Session.SessionID}
	if err := evalWaitIndex(a, ref); err != nil {
		return observation, err
	}
	if err := evalConfigureProfile(a, ref, cfg); err != nil {
		return observation, err
	}
	request, err := evalQuestionRequest(a, ref, opened.Session.RootID, task, run)
	if err != nil {
		return observation, err
	}
	checkUnchanged := func(expected map[string][32]byte) error {
		after, err := evalSnapshotFiles(root)
		if err != nil {
			return err
		}
		if !maps.Equal(expected, after) {
			return fmt.Errorf("task %s scope %s modified evaluation vault files", task.ID, observation.Scope)
		}
		return nil
	}
	counterBefore := cfg.Counter.Load()
	calls := func() int { return int(cfg.Counter.Load() - counterBefore) }
	prepareResult := a.PrepareQuestion(request)

	switch task.Expect {
	case evaluation.ExpectNoEvidence:
		observation.Calls = calls()
		if prepareResult.OK && prepareResult.Value != nil {
			observation.Status = evaluation.StatusUnexpectedPlan
		} else {
			observation.Status = evaluation.StatusUnexpectedPlan
			if prepareResult.Error != nil {
				observation.Code = prepareResult.Error.Code
				if prepareResult.Error.Code == "NO_EVIDENCE" {
					observation.Status = evaluation.StatusNoEvidence
					observation.OutcomeOK = true
				}
			}
		}
		if err := checkUnchanged(before); err != nil {
			return observation, err
		}
		return observation, nil

	case evaluation.ExpectStaleReject:
		if !prepareResult.OK || prepareResult.Value == nil {
			observation.Status = evaluation.StatusUnexpectedPlan
			if prepareResult.Error != nil {
				observation.Code = prepareResult.Error.Code
			}
			observation.Calls = calls()
			if err := checkUnchanged(before); err != nil {
				return observation, err
			}
			return observation, nil
		}
		plan := *prepareResult.Value
		mutation := task.StaleMutation
		target := filepath.Join(root, filepath.FromSlash(mutation.Path))
		raw, err := os.ReadFile(target)
		if err != nil {
			return observation, err
		}
		mutated, err := evaluation.ApplyMutation(string(raw), *mutation)
		if err != nil {
			return observation, err
		}
		if err := os.WriteFile(target, []byte(mutated), 0600); err != nil {
			return observation, err
		}
		beforeSend, err := evalSnapshotFiles(root)
		if err != nil {
			return observation, err
		}
		sendResult := a.Send(planRequest(ref, plan))
		observation.Calls = calls()
		if sendResult.OK && sendResult.Value != nil {
			observation.Status = evaluation.StatusUnexpectedCall
			req := AnswerRequest{SessionRef: ref, RequestID: sendResult.Value.RequestID}
			_ = a.Stop(req)
			waitUntil := time.Now().Add(5 * time.Second)
			for time.Now().Before(waitUntil) {
				snapshot, snapshotErr := evalResult(a.AnswerSnapshot(req))
				if snapshotErr == nil && snapshot.Status != "running" {
					observation.AnswerStatus = snapshot.Status
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			observation.Calls = calls()
		} else {
			observation.Status = evaluation.StatusUnexpectedPlan
			if sendResult.Error != nil {
				observation.Code = sendResult.Error.Code
				if sendResult.Error.Code == "SOURCE_CHANGED" {
					observation.Status = evaluation.StatusStaleRejected
					observation.OutcomeOK = true
				}
			}
		}
		if err := checkUnchanged(beforeSend); err != nil {
			return observation, err
		}
		return observation, nil
	}

	if !prepareResult.OK || prepareResult.Value == nil {
		observation.Status = "prepare_failed"
		if prepareResult.Error != nil {
			observation.Code = prepareResult.Error.Code
		}
		observation.Calls = calls()
		if err := checkUnchanged(before); err != nil {
			return observation, err
		}
		return observation, nil
	}
	plan := *prepareResult.Value
	observation.PlanSources = make([]evaluation.PlanSource, 0, len(plan.Sources))
	knownCitations := make(map[string]bool, len(plan.Sources))
	for _, source := range plan.Sources {
		observation.PlanSources = append(observation.PlanSources, evaluation.PlanSource{
			ID: source.ID, Path: source.Path, FirstLine: source.FirstLine, LastLine: source.LastLine, Text: source.Text,
		})
		knownCitations[source.ID] = true
	}
	for _, fact := range task.Facts {
		observation.PlanFacts = append(observation.PlanFacts, evaluation.PlanCoversFact(observation.PlanSources, fact))
	}
	sendResult := a.Send(planRequest(ref, plan))
	if !sendResult.OK || sendResult.Value == nil {
		observation.Status = "prepare_failed"
		if sendResult.Error != nil {
			observation.Code = sendResult.Error.Code
		}
		observation.Calls = calls()
		if err := checkUnchanged(before); err != nil {
			return observation, err
		}
		return observation, nil
	}
	answerReq := AnswerRequest{SessionRef: ref, RequestID: sendResult.Value.RequestID}
	started := time.Now()
	stopRequested, cancelledByContext, timedOut := false, false, false
	var stopAt time.Time
	var snapshot assistant.Answer
	for {
		res := a.AnswerSnapshot(answerReq)
		if res.OK && res.Value != nil {
			snapshot = *res.Value
			if snapshot.Status != "running" {
				break
			}
		} else if res.Error != nil {
			return observation, fmt.Errorf("answer snapshot: %s: %s", res.Error.Code, res.Error.Message)
		}
		if !stopRequested {
			if ctx.Err() != nil {
				stopRequested, cancelledByContext, stopAt = true, true, time.Now()
				_ = a.Stop(answerReq)
			} else if time.Since(started) > options.AnswerTimeout {
				stopRequested, timedOut, stopAt = true, true, time.Now()
				_ = a.Stop(answerReq)
			}
		} else if time.Since(stopAt) > 10*time.Second {
			return observation, fmt.Errorf("answer did not stop after cancellation: task %s scope %s", task.ID, observation.Scope)
		}
		time.Sleep(10 * time.Millisecond)
	}
	observation.Calls = calls()
	observation.AnswerStatus, observation.Code = snapshot.Status, snapshot.Code
	switch {
	case cancelledByContext || snapshot.Status == "cancelled":
		observation.Status = evaluation.StatusCancelled
	case timedOut || snapshot.Code == "PROVIDER_TIMEOUT":
		observation.Status = evaluation.StatusTimeout
	case snapshot.Status == "complete":
		observation.Status = evaluation.StatusComplete
	case snapshot.Status == "failed":
		observation.Status = evaluation.StatusTransportError
	default:
		observation.Status = evaluation.StatusTransportError
	}
	observation.Text, observation.CitedIDs, observation.UnknownIDs = snapshot.Text, snapshot.CitedIDs, snapshot.UnknownIDs
	observation.Pairs = evaluation.ExtractCitationPairs(snapshot.Text, snapshot.UnknownIDs, knownCitations)
	if task.Expect == evaluation.ExpectEdit {
		draft := &evaluation.DraftObservation{Error: snapshot.DraftError}
		if snapshot.Draft != nil && len(snapshot.Draft.Edits) != 0 {
			draft.Parsed = true
			for _, edit := range snapshot.Draft.Edits {
				draft.Edits = append(draft.Edits, evaluation.EditObservation{
					Path: edit.Path, Before: edit.Before, After: edit.After, Diff: edit.Diff,
					BeforeSHA256: evaluation.SHA256Text(edit.Before), AfterSHA256: evaluation.SHA256Text(edit.After),
				})
			}
		}
		observation.Draft = draft
	}
	if err := checkUnchanged(before); err != nil {
		return observation, err
	}
	return observation, nil
}

var evalSourceHeader = regexp.MustCompile(`(?m)^\[(S[0-9]+)\]\n`)

type evalSourceBlock struct {
	id   string
	text string
}

func evalParseSources(remainder string) []evalSourceBlock {
	matches := evalSourceHeader.FindAllStringSubmatchIndex(remainder, -1)
	var blocks []evalSourceBlock
	for i, match := range matches {
		start := match[1]
		end := len(remainder)
		last := i == len(matches)-1
		if !last {
			end = matches[i+1][0]
		}
		text := remainder[start:end]
		if !last {
			text = strings.TrimSuffix(text, "\n\n")
		}
		blocks = append(blocks, evalSourceBlock{id: remainder[match[2]:match[3]], text: text})
	}
	return blocks
}

func evalFence(text string) string {
	return "```edit\n" + strings.TrimSuffix(text, "\n") + "\n```"
}

func evalSSE(content string) string {
	quoted, _ := json.Marshal(content)
	return "data: {\"choices\":[{\"delta\":{\"content\":" + string(quoted) + "},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
}

type evalFakeTransport struct {
	set     *evaluation.Set
	counter *atomic.Int32
}

func (f *evalFakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.counter.Add(1)
	if req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/chat/completions") {
		return nil, fmt.Errorf("unexpected fake provider request %s %s", req.Method, req.URL.String())
	}
	raw, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	content := ""
	for _, message := range body.Messages {
		if message.Role == "user" {
			content = message.Content
		}
	}
	var task *evaluation.Task
	prefix := ""
	for i := range f.set.Manifest.Tasks {
		candidate := &f.set.Manifest.Tasks[i]
		for _, kind := range []string{"Вопрос: ", "Задача: "} {
			if strings.HasPrefix(content, kind+candidate.Prompt+"\n") {
				task = candidate
				prefix = kind + candidate.Prompt
				break
			}
		}
		if task != nil {
			break
		}
	}
	if task == nil {
		return nil, errors.New("fake transport could not match evaluation prompt")
	}
	reply, err := f.reply(*task, content[len(prefix):])
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(evalSSE(reply)))}, nil
}

func (f *evalFakeTransport) reply(task evaluation.Task, remainder string) (string, error) {
	blocks := evalParseSources(remainder)
	switch task.ID {
	case "E1":
		if len(blocks) == 0 {
			return "", errors.New("E1 source missing")
		}
		edited := strings.Replace(blocks[0].text, "ближайшие", "следующие", 1)
		if edited == blocks[0].text {
			return "", errors.New("E1 selection did not contain target word")
		}
		return evalFence(edited), nil
	case "E2":
		if len(blocks) == 0 {
			return "", errors.New("E2 source missing")
		}
		edited := strings.Replace(blocks[0].text, "## Контракт\n", "## Контракт события\n", 1)
		if edited == blocks[0].text {
			return "", errors.New("E2 source did not contain heading")
		}
		return evalFence(edited), nil
	case "E3":
		var out strings.Builder
		for _, expected := range task.Edit.Expected {
			baseline, err := f.set.ReadCorpus(expected.Path)
			if err != nil {
				return "", err
			}
			for _, block := range blocks {
				if block.text == string(baseline) {
					fmt.Fprintf(&out, "FILE: %s\n%s\n", expected.Path, evalFence(expected.After))
				}
			}
		}
		if out.Len() == 0 {
			return "", errors.New("E3 expected targets were not in the edit plan")
		}
		return strings.TrimSuffix(out.String(), "\n"), nil
	}
	var statements []string
	for _, fact := range task.Facts {
		statement := strings.TrimSuffix(fact.Description, ".")
		for _, block := range blocks {
			matched := true
			for _, evidence := range fact.Evidence {
				if !strings.Contains(block.text, evidence.Text) {
					matched = false
					break
				}
			}
			if matched {
				statement += " [" + block.id + "]"
				break
			}
		}
		statements = append(statements, statement+".")
	}
	return strings.Join(statements, " "), nil
}

type evalBlockingTransport struct {
	counter *atomic.Int32
	started chan struct{}
	once    sync.Once
}

func (b *evalBlockingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	b.counter.Add(1)
	b.once.Do(func() { close(b.started) })
	<-req.Context().Done()
	return nil, req.Context().Err()
}

type evalCountingTransport struct {
	base    http.RoundTripper
	counter *atomic.Int32
}

func (c evalCountingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.counter.Add(1)
	base := c.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

func evalFakeAnnotations(set *evaluation.Set, observations []evaluation.Observation, form *evaluation.BlindForm) map[string]evaluation.Annotation {
	byKey := make(map[string]evaluation.Observation, len(observations))
	for _, obs := range observations {
		byKey[obs.Key] = obs
	}
	annotations := make(map[string]evaluation.Annotation, len(form.Key))
	for reviewID, key := range form.Key {
		obs := byKey[key]
		task := set.Task(obs.TaskID)
		annotation := evaluation.Annotation{ReviewID: reviewID}
		if task.Expect == evaluation.ExpectAnswer {
			annotation.Facts = make(map[string]evaluation.FactMark, len(task.Facts))
			annotation.Pairs = make(map[string]evaluation.PairMark, len(obs.Pairs))
			for _, pair := range obs.Pairs {
				annotation.Pairs[pair.ID] = evaluation.PairMark{Confirmed: pair.Exists}
			}
			for _, fact := range task.Facts {
				mark := evaluation.FactMark{Correct: true}
				needle := strings.TrimSuffix(fact.Description, ".")
				for _, pair := range obs.Pairs {
					if pair.Exists && strings.Contains(pair.Claim, needle) {
						mark.EvidencePairs = append(mark.EvidencePairs, pair.ID)
					}
				}
				annotation.Facts[fact.ID] = mark
			}
		}
		annotations[reviewID] = annotation
	}
	return annotations
}

func TestAssistantEvaluationFakeTransport(t *testing.T) {
	set, err := evaluation.LoadSet(evalRepoRoot, evalSetDir)
	if err != nil {
		t.Fatal(err)
	}
	beforeCorpus, err := evalSnapshotFiles(set.CorpusDir())
	if err != nil {
		t.Fatal(err)
	}
	var counter atomic.Int32
	cfg := evalModelConfig{
		Identity: evaluation.ModelIdentity{Name: "substitute", Server: "in-process fake transport", Mode: assistant.LocalOnly,
			Settings: "stream=true", ContextTokens: 8192, OutputTokens: 1024},
		BaseURL: "http://127.0.0.1:8080/v1", Model: "training-model", ContextTokens: 8192, OutputTokens: 1024,
		Transport: &evalFakeTransport{set: set, counter: &counter}, Counter: &counter,
	}
	observations, err := runEvaluation(t.Context(), set, []evalModelConfig{cfg}, true, evalRunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	expectedObservations := 0
	for _, task := range set.Manifest.Tasks {
		expectedObservations += len(task.Runs)
	}
	if len(observations) != expectedObservations || expectedObservations != 25 {
		t.Fatalf("got %d observations, want 25", len(observations))
	}
	scopesByTask := map[string]map[string]bool{}
	for _, obs := range observations {
		if obs.Status == "prepare_failed" {
			t.Fatalf("evaluation attempt failed before answer: task %s scope %s code %s", obs.TaskID, obs.Scope, obs.Code)
		}
		if obs.TaskType == evaluation.TypeQuestion {
			if scopesByTask[obs.TaskID] == nil {
				scopesByTask[obs.TaskID] = map[string]bool{}
			}
			scopesByTask[obs.TaskID][obs.Scope] = true
		}
		if obs.TaskID == "N1" || obs.TaskID == "N3" {
			if obs.Calls != 0 {
				t.Fatalf("refusal task %s called provider %d times", obs.TaskID, obs.Calls)
			}
		}
		if obs.TaskID == "N1" && (obs.Status != evaluation.StatusNoEvidence || obs.Code != "NO_EVIDENCE") {
			t.Fatalf("N1 observation: %+v", obs)
		}
		if obs.TaskID == "N3" && (obs.Status != evaluation.StatusStaleRejected || obs.Code != "SOURCE_CHANGED") {
			t.Fatalf("N3 observation: %+v", obs)
		}
	}
	for _, id := range []string{"Q1", "Q2", "Q3", "Q4", "Q5", "Q6", "Q7", "Q8", "Q9"} {
		scopes := scopesByTask[id]
		if len(scopes) != 2 || !scopes["vault"] {
			t.Fatalf("task %s did not run both scopes: %v", id, scopes)
		}
	}
	if counter.Load() != 22 {
		t.Fatalf("provider calls = %d, want 22 (no calls for N1/N3)", counter.Load())
	}
	form, err := evaluation.BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	blindJSON, err := evaluation.BlindItemsJSON(form)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(blindJSON), "substitute") {
		t.Fatal("blind form leaked substitute model identity")
	}
	report, err := evaluation.Summarize(set, observations, form, evalFakeAnnotations(set, observations, form),
		evaluation.SummaryOptions{AtlasVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Comparison.RealModels != 0 || report.Comparison.FakeModels != 1 || report.Comparison.Complete {
		t.Fatalf("fake comparison flags: %+v", report.Comparison)
	}
	if len(report.Models) != 1 || report.Models[0].Real || report.Models[0].Incomplete || report.Models[0].RecommendationBlocked {
		t.Fatalf("fake model report: %+v", report.Models)
	}
	if len(report.Models[0].Outcomes) != 3 {
		t.Fatalf("refusal outcomes: %+v", report.Models[0].Outcomes)
	}
	for _, outcome := range report.Models[0].Outcomes {
		if !outcome.OK {
			t.Fatalf("refusal outcome failed: %+v", outcome)
		}
	}
	for _, editCase := range []struct{ taskID, scope string }{
		{"E1", "selection:Заметки/ADR-007.md"},
		{"E2", "document:Заметки/Финансовый календарь.md"},
		{"E3", "folder:Заметки"},
	} {
		row := findEvalRow(t, report, "substitute", editCase.scope, evaluation.TypeEdit)
		if row.EditQuality.Numerator != 1 || row.EditQuality.Denominator != 1 {
			t.Fatalf("edit %s quality = %+v", editCase.taskID, row.EditQuality)
		}
	}
	manualScopes := map[string]bool{
		"document:Заметки/Финансовый календарь.md": true, "document:Заметки/ADR-007.md": true,
		"folder:Заметки": true, "document:Справка.md": true, "vault": true,
		"selection:Заметки/ADR-007.md": true,
	}
	if len(report.Rows) < 10 {
		t.Fatalf("summary rows missing: %d", len(report.Rows))
	}
	for _, row := range report.Rows {
		if !manualScopes[row.Scope] {
			t.Fatalf("unexpected scope in summary: %+v", row)
		}
		if row.TaskType == evaluation.TypeQuestion {
			if row.FactsCompleteness.Numerator != row.FactsCompleteness.Denominator || row.FactsCompleteness.Denominator == 0 {
				t.Fatalf("controlled fake answer completeness: %+v", row)
			}
		}
	}
	afterCorpus, err := evalSnapshotFiles(set.CorpusDir())
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(beforeCorpus, afterCorpus) {
		t.Fatal("evaluation modified the frozen corpus")
	}
}

func findEvalRow(t *testing.T, report evaluation.Report, model, scope, taskType string) evaluation.SummaryRow {
	t.Helper()
	for _, row := range report.Rows {
		if row.Model == model && row.Scope == scope && row.TaskType == taskType {
			return row
		}
	}
	t.Fatalf("summary row %s/%s/%s not found", model, scope, taskType)
	return evaluation.SummaryRow{}
}

func TestAssistantEvaluationCancelStopsWithoutRetry(t *testing.T) {
	set, err := evaluation.LoadSet(evalRepoRoot, evalSetDir)
	if err != nil {
		t.Fatal(err)
	}
	beforeCorpus, err := evalSnapshotFiles(set.CorpusDir())
	if err != nil {
		t.Fatal(err)
	}
	var counter atomic.Int32
	transport := &evalBlockingTransport{counter: &counter, started: make(chan struct{})}
	cfg := evalModelConfig{
		Identity: evaluation.ModelIdentity{Name: "cancel-substitute", Server: "blocking fake transport", Mode: assistant.LocalOnly},
		BaseURL:  "http://127.0.0.1:8080/v1", Model: "training-model",
		Transport: transport, Counter: &counter,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		observations []evaluation.Observation
		err          error
	}
	done := make(chan result, 1)
	go func() {
		observations, runErr := runEvaluation(ctx, set, []evalModelConfig{cfg}, true, evalRunOptions{})
		done <- result{observations, runErr}
	}()
	select {
	case <-transport.started:
	case <-time.After(15 * time.Second):
		t.Fatal("evaluation provider request did not start")
	}
	cancel()
	var outcome result
	select {
	case outcome = <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("cancelled evaluation did not finish")
	}
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	if len(outcome.observations) != 25 {
		t.Fatalf("observations after cancellation = %d, want 25", len(outcome.observations))
	}
	if outcome.observations[0].Status != evaluation.StatusCancelled {
		t.Fatalf("active attempt status = %+v", outcome.observations[0])
	}
	skipped := 0
	for _, obs := range outcome.observations[1:] {
		if obs.Status != evaluation.StatusSkipped {
			t.Fatalf("attempt after cancellation was run: %+v", obs)
		}
		skipped++
	}
	if skipped != 24 || counter.Load() != 1 {
		t.Fatalf("skipped=%d calls=%d, want 24 and 1 (no automatic retry)", skipped, counter.Load())
	}
	afterCorpus, err := evalSnapshotFiles(set.CorpusDir())
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(beforeCorpus, afterCorpus) {
		t.Fatal("cancelled evaluation modified the frozen corpus")
	}
}

func TestAssistantEvaluationRefusesCorruptSetBeforeProvider(t *testing.T) {
	temp := t.TempDir()
	if err := os.CopyFS(temp, os.DirFS(evalSetDir)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(temp, "corpus", "Заметки", "ADR-007.md")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(raw), "ближайшие 7 дней", "ближайшие 8 дней", 1)
	if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	set, err := evaluation.Load(temp)
	if err != nil {
		t.Fatal(err)
	}
	repoRoot, err := filepath.Abs(evalRepoRoot)
	if err != nil {
		t.Fatal(err)
	}
	set.RepoRoot = repoRoot
	var counter atomic.Int32
	cfg := evalModelConfig{
		Identity: evaluation.ModelIdentity{Name: "must-not-run"}, BaseURL: "http://127.0.0.1:8080/v1", Model: "training-model",
		Transport: &evalFakeTransport{set: set, counter: &counter}, Counter: &counter,
	}
	_, err = runEvaluation(t.Context(), set, []evalModelConfig{cfg}, true, evalRunOptions{})
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") || !strings.Contains(err.Error(), "Q2") {
		t.Fatalf("corrupt set error = %v", err)
	}
	if counter.Load() != 0 {
		t.Fatalf("corrupt set reached provider %d times", counter.Load())
	}
}

func TestAssistantEvaluationRefusesExternalAddress(t *testing.T) {
	set, err := evaluation.LoadSet(evalRepoRoot, evalSetDir)
	if err != nil {
		t.Fatal(err)
	}
	var counter atomic.Int32
	cfg := evalModelConfig{
		Identity: evaluation.ModelIdentity{Name: "external"}, BaseURL: "http://192.168.1.10:8080/v1", Model: "training-model",
		Transport: modelTransportFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("external transport must not run")
		}), Counter: &counter,
	}
	_, err = runEvaluation(t.Context(), set, []evalModelConfig{cfg}, false, evalRunOptions{})
	if err == nil || !strings.Contains(err.Error(), "MODEL_CONFIG") {
		t.Fatalf("external address error = %v", err)
	}
	if counter.Load() != 0 {
		t.Fatalf("external address reached transport %d times", counter.Load())
	}
}

func TestAssistantEvaluationEtalonsAreNotIndexed(t *testing.T) {
	set, err := evaluation.LoadSet(evalRepoRoot, evalSetDir)
	if err != nil {
		t.Fatal(err)
	}
	var corpusText strings.Builder
	for _, file := range set.Manifest.Corpus.Files {
		raw, err := set.ReadCorpus(file.Path)
		if err != nil {
			t.Fatal(err)
		}
		corpusText.WriteString(strings.ToLower(string(raw)))
		corpusText.WriteByte('\n')
	}
	token := ""
	for _, task := range set.Manifest.Tasks {
		for _, fact := range task.Facts {
			for _, word := range strings.FieldsFunc(strings.ToLower(fact.Description), func(r rune) bool {
				return !unicode.IsLetter(r) && !unicode.IsDigit(r)
			}) {
				if utf8.RuneCountInString(word) >= 6 && !strings.Contains(corpusText.String(), word) {
					token = word
					break
				}
			}
			if token != "" {
				break
			}
		}
		if token != "" {
			break
		}
	}
	if token == "" {
		t.Fatal("manifest descriptions did not contain a distinctive etalon token")
	}
	root, err := evalSetupVault(set, set.Manifest.Tasks[0])
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if _, err := os.Stat(filepath.Join(root, "manifest.json")); !os.IsNotExist(err) {
		t.Fatal("manifest etalon was copied into the indexed vault")
	}
	appCtx, cancel := context.WithCancel(context.Background())
	a := New(appCtx, testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() {
		Shutdown(a)
		cancel()
	})
	opened, err := evalResult(a.ChooseVault(ChooseRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	ref := SessionRef{opened.Session.SessionID}
	if err := evalWaitIndex(a, ref); err != nil {
		t.Fatal(err)
	}
	result, err := evalResult(a.Search(SearchRequest{SessionRef: ref, Query: token, RequestID: uuid.NewString(), Limit: 20}))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 0 {
		t.Fatalf("etalon token %q was indexed: %+v", token, result.Items)
	}
}

func evalEnvInt(name string, fallback int) int {
	if raw := os.Getenv(name); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil && value > 0 {
			return value
		}
	}
	return fallback
}

func evalEnvDuration(name string, fallback time.Duration) time.Duration {
	if raw := os.Getenv(name); raw != "" {
		if value, err := time.ParseDuration(raw); err == nil && value > 0 {
			return value
		}
	}
	return fallback
}

// TestAssistantEvaluationRealLocalModels is the explicit local run. CI skips
// it unless ATLAS_EVAL_REAL=1 and both loopback model endpoints are configured.
func TestAssistantEvaluationRealLocalModels(t *testing.T) {
	if os.Getenv("ATLAS_EVAL_REAL") != "1" {
		t.Skip("real local models not enabled; set ATLAS_EVAL_REAL=1, ATLAS_EVAL_MODEL_A/B, ATLAS_EVAL_URL_A/B and ATLAS_EVAL_OUT")
	}
	set, err := evaluation.LoadSet(evalRepoRoot, evalSetDir)
	if err != nil {
		t.Fatal(err)
	}
	outDir := os.Getenv("ATLAS_EVAL_OUT")
	if outDir == "" {
		t.Fatal("ATLAS_EVAL_OUT is required for local working materials and summary")
	}
	contextTokens := evalEnvInt("ATLAS_EVAL_CONTEXT_TOKENS", 8192)
	outputTokens := evalEnvInt("ATLAS_EVAL_OUTPUT_TOKENS", 1024)
	makeConfig := func(suffix string) evalModelConfig {
		name, endpoint := os.Getenv("ATLAS_EVAL_MODEL_"+suffix), os.Getenv("ATLAS_EVAL_URL_"+suffix)
		if name == "" || endpoint == "" {
			t.Fatalf("ATLAS_EVAL_MODEL_%s and ATLAS_EVAL_URL_%s are required", suffix, suffix)
		}
		counter := &atomic.Int32{}
		server := os.Getenv("ATLAS_EVAL_SERVER_" + suffix)
		if server == "" {
			server = endpoint
		}
		identity := evaluation.ModelIdentity{
			Name: name, Revision: os.Getenv("ATLAS_EVAL_REVISION_" + suffix),
			Quantization: os.Getenv("ATLAS_EVAL_QUANTIZATION_" + suffix), Server: server,
			Mode: assistant.LocalOnly, Settings: os.Getenv("ATLAS_EVAL_SETTINGS"), Seed: os.Getenv("ATLAS_EVAL_SEED"),
			ContextTokens: contextTokens, OutputTokens: outputTokens,
		}
		return evalModelConfig{Identity: identity, BaseURL: endpoint, Model: name, ContextTokens: contextTokens,
			OutputTokens: outputTokens, Transport: evalCountingTransport{counter: counter}, Counter: counter}
	}
	first, second := makeConfig("A"), makeConfig("B")
	if first.Identity.Name == second.Identity.Name {
		t.Fatal("two different real local models are required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), evalEnvDuration("ATLAS_EVAL_RUN_TIMEOUT", 45*time.Minute))
	defer cancel()
	observations, err := runEvaluation(ctx, set, []evalModelConfig{first, second}, false,
		evalRunOptions{AnswerTimeout: evalEnvDuration("ATLAS_EVAL_ANSWER_TIMEOUT", 5*time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	form, err := evaluation.BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outDir, 0700); err != nil {
		t.Fatal(err)
	}
	writeJSON := func(name string, value any) {
		raw, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outDir, name), append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeJSON("observations.local.json", observations)
	blind, err := evaluation.BlindItemsJSON(form)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "blind-form.json"), blind, 0600); err != nil {
		t.Fatal(err)
	}
	writeJSON("blind-key.local.json", form.Key)
	t.Logf("observations=%d; working materials are in %s; annotate blind-form.json and run TestAssistantEvaluationReportFromLocal with ATLAS_EVAL_REPORT=1",
		len(observations), outDir)
}

// TestAssistantEvaluationReportFromLocal turns saved observations and manual
// annotations into a summary without contacting a model.
func TestAssistantEvaluationReportFromLocal(t *testing.T) {
	if os.Getenv("ATLAS_EVAL_REPORT") != "1" {
		t.Skip("local report generation not enabled; set ATLAS_EVAL_REPORT=1, ATLAS_EVAL_OUT and ATLAS_EVAL_ANNOTATIONS")
	}
	set, err := evaluation.LoadSet(evalRepoRoot, evalSetDir)
	if err != nil {
		t.Fatal(err)
	}
	outDir, annotationPath := os.Getenv("ATLAS_EVAL_OUT"), os.Getenv("ATLAS_EVAL_ANNOTATIONS")
	if outDir == "" || annotationPath == "" {
		t.Fatal("ATLAS_EVAL_OUT and ATLAS_EVAL_ANNOTATIONS are required")
	}
	rawObservations, err := os.ReadFile(filepath.Join(outDir, "observations.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	var observations []evaluation.Observation
	if err := json.Unmarshal(rawObservations, &observations); err != nil {
		t.Fatal(err)
	}
	form, err := evaluation.BuildBlindForm(set, observations)
	if err != nil {
		t.Fatal(err)
	}
	rawAnnotations, err := os.ReadFile(annotationPath)
	if err != nil {
		t.Fatal(err)
	}
	annotations := map[string]evaluation.Annotation{}
	if err := json.Unmarshal(rawAnnotations, &annotations); err != nil {
		t.Fatal(err)
	}
	report, err := evaluation.Summarize(set, observations, form, annotations, evaluation.SummaryOptions{AtlasVersion: "atlas"})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "summary.json"), append(summary, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "summary.md"), []byte(evaluation.FormatMarkdown(report)), 0600); err != nil {
		t.Fatal(err)
	}
	if report.Comparison.Complete {
		t.Log("real model comparison complete")
	} else {
		t.Logf("comparison incomplete: %+v", report.Comparison)
	}
}
