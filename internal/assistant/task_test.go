package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"atlas/internal/document"
	"atlas/internal/index"
	"atlas/internal/testutil"
	"github.com/google/uuid"
)

type mapFiles map[string]document.Snapshot

func (m mapFiles) Read(_ context.Context, path string) (document.Snapshot, error) {
	if file, ok := m[path]; ok {
		return file, nil
	}
	return document.Snapshot{}, fs.ErrNotExist
}

func (mapFiles) VerifyDirectory(string) error { return nil }

type multiIndex struct {
	hits []index.EvidenceChunk
}

func (i *multiIndex) Evidence(context.Context, string, string, string, []string, int, *index.EvidencePaths) (index.EvidenceResult, error) {
	return index.EvidenceResult{Chunks: i.hits}, nil
}

func (*multiIndex) RefreshEvidence(context.Context, []string) error { return nil }

type fakeChanges struct {
	files []DiffFile
	err   error
	calls atomic.Int32
}

func (f *fakeChanges) ChangeRange(context.Context, string, string) ([]DiffFile, error) {
	f.calls.Add(1)
	return f.files, f.err
}

type fakeCommands struct {
	entries []index.CommandEntry
}

func (f *fakeCommands) Commands() []index.CommandEntry { return f.entries }

// taskService builds a local-profile service whose transport answers with the
// scripted model response and counts HTTP calls.
func taskService(t *testing.T, source files, catalogue evidenceIndex, response string) (*Service, *atomic.Int32) {
	t.Helper()
	profiles := NewProfiles(testutil.TempProfile(t), uuid.NewString())
	profiles.secrets = testCredentialStore{}
	settings := Settings{Mode: LocalOnly, ProfileID: LocalProfile, BaseURL: defaultEndpoint, Model: "test",
		ContextTokens: 8192, OutputTokens: 1024}
	s := New(t.Context(), "test", profiles, source, catalogue, nil, nil, nil, nil)
	t.Cleanup(s.Close)
	if _, err := s.Save(settings); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	quoted, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	s.provider.(*chatProvider).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if _, err := io.ReadAll(r.Body); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			"data: {\"choices\":[{\"delta\":{\"content\":" + string(quoted) + ",\"role\":\"assistant\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))}, nil
	})
	return s, &calls
}

func noteSnapshot(path, text string) document.Snapshot {
	file := document.Parse(path, "md", []byte(text))
	file.Revision = "sha256:" + strings.Repeat("ab", 32)
	return file
}

func selectionOf(t *testing.T, file document.Snapshot, text string) *Selection {
	t.Helper()
	start := strings.Index(file.Text, text)
	if start < 0 {
		t.Fatal("selection text not found")
	}
	sum := sha256.Sum256([]byte(text))
	line := strings.Count(file.Text[:start], "\n") + 1
	column := columnAt(file.Text, start)
	return &Selection{Text: text, Digest: hex.EncodeToString(sum[:]), Revision: file.Revision,
		Start: start, FirstLine: line, Column: column}
}

func TestQuestionModeKeepsHistoricalRequest(t *testing.T) {
	file := noteSnapshot("note.md", "# Заголовок\n\nТекст для вопроса.")
	s, calls := taskService(t, mapFiles{file.Path: file}, nil, "Ответ [S1].")
	question := Question{Text: "О чём текст?", File: file.Path, Overview: true}
	plan, err := s.Prepare(question)
	if err != nil || plan.Mode != ModeQuestion {
		t.Fatalf("question plan: %+v %v", plan, err)
	}
	id, err := s.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer := waitAnswer(t, s, id)
	if answer.Status != "complete" || answer.Mode != ModeQuestion || answer.Draft != nil || calls.Load() != 1 {
		t.Fatalf("question answer: %+v", answer)
	}
}

func TestTaskModeValidation(t *testing.T) {
	file := noteSnapshot("note.md", "Текст.")
	s, calls := taskService(t, mapFiles{file.Path: file}, nil, "")
	for _, question := range []Question{
		{Text: "x", Mode: "unknown"},
		{Text: "x", Mode: ModeDiagram},
		{Text: "x", Mode: ModeDiagram, Engine: "svg"},
		{Text: "x", Mode: ModeGenerate},
		{Text: "x", Mode: ModeGenerate, DocType: "essay"},
		{Text: "x", Mode: ModeChangeReview, FromCommit: "short", ToCommit: strings.Repeat("a", 40)},
		{Text: "x", Mode: ModeChangeReview, FromCommit: strings.Repeat("a", 40), ToCommit: strings.Repeat("a", 40)},
		{Text: "x", Mode: ModeEdit, File: file.Path, Overview: true},
	} {
		if _, err := s.Prepare(question); !errors.Is(err, ErrQuestion) {
			t.Fatalf("invalid task %+v: %v", question, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid tasks reached the model")
	}
}

func TestEditSelectionDraftAndApplyBoundary(t *testing.T) {
	file := noteSnapshot("note.md", "alpha beta gamma")
	s, calls := taskService(t, mapFiles{file.Path: file}, nil, "```edit\nBETA\n```")
	question := Question{Text: "Сделай заглавными", Mode: ModeEdit, File: file.Path, Selection: selectionOf(t, file, "beta")}
	plan, err := s.Prepare(question)
	if err != nil || plan.Mode != ModeEdit || len(plan.Sources) != 1 || plan.Sources[0].Text != "beta" {
		t.Fatalf("edit plan: %+v %v", plan, err)
	}
	id, err := s.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer := waitAnswer(t, s, id)
	if answer.Status != "complete" || answer.Draft == nil || len(answer.Draft.Edits) != 1 || calls.Load() != 1 {
		t.Fatalf("edit answer: %+v", answer)
	}
	edit := answer.Draft.Edits[0]
	if edit.Path != file.Path || edit.Revision != file.Revision || edit.Before != file.Text || edit.After != "alpha BETA gamma" ||
		!strings.Contains(edit.Diff, "-alpha beta gamma") || !strings.Contains(edit.Diff, "+alpha BETA gamma") {
		t.Fatalf("edit draft: %+v", edit)
	}
	edits, err := s.EditDraft(id)
	if err != nil || len(edits) != 1 || edits[0].After != "alpha BETA gamma" {
		t.Fatalf("edit draft accessor: %+v %v", edits, err)
	}
	if err := s.RejectEdit(id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EditDraft(id); !errors.Is(err, ErrDraft) {
		t.Fatalf("rejected draft still applicable: %v", err)
	}
}

func TestEditDocumentAndMultiFileDrafts(t *testing.T) {
	first := noteSnapshot("Папка/А.md", "первый текст")
	second := noteSnapshot("Папка/Б.md", "второй текст")
	files := mapFiles{first.Path: first, second.Path: second}
	hits := []index.EvidenceChunk{
		{Path: first.Path, Revision: first.Revision, Hash: first.Chunks[0].Hash},
		{Path: second.Path, Revision: second.Revision, Hash: second.Chunks[0].Hash},
	}
	response := "FILE: S1\n```edit\nпервый новый\n```\nFILE: [S2]\n```edit\nвторой новый\n```"
	s, _ := taskService(t, files, &multiIndex{hits: hits}, response)
	plan, err := s.Prepare(Question{Text: "текст", Mode: ModeEdit, Folder: "Папка"})
	if err != nil || len(plan.Sources) != 2 {
		t.Fatalf("multi plan: %+v %v", plan, err)
	}
	payload := string(s.plan.payload)
	if !strings.Contains(payload, "FILE: S1") || strings.Contains(payload, first.Path) || strings.Contains(payload, second.Path) {
		t.Fatal("multi-edit protocol must use source IDs without disclosing paths")
	}
	id, err := s.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer := waitAnswer(t, s, id)
	if answer.Draft == nil || len(answer.Draft.Edits) != 2 {
		t.Fatalf("multi draft: %+v", answer)
	}
	for _, edit := range answer.Draft.Edits {
		if edit.After != strings.ReplaceAll(edit.Before, "текст", "новый") {
			t.Fatalf("multi edit: %+v", edit)
		}
	}
	whole := noteSnapshot("whole.md", "строка один\nстрока два\n")
	single, _ := taskService(t, mapFiles{whole.Path: whole}, nil, "```edit\nстрока один\nстрока заменена\n```")
	plan, err = single.Prepare(Question{Text: "Правь", Mode: ModeEdit, File: whole.Path})
	if err != nil || len(plan.Sources) != 1 || plan.Sources[0].Text != whole.Text {
		t.Fatalf("document plan: %+v %v", plan, err)
	}
	id, err = single.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer = waitAnswer(t, single, id)
	if answer.Draft == nil || answer.Draft.Edits[0].After != "строка один\nстрока заменена\n" {
		t.Fatalf("document draft: %+v", answer)
	}
}

func TestEditOnlyAcceptsRetainedSourceIDs(t *testing.T) {
	p := prepared{
		profile:  profile{Settings: Settings{ContextTokens: 4096, OutputTokens: 1024}},
		question: Question{Text: "edit", Mode: ModeEdit},
		system:   editMultiPrompt,
		targets:  []editTarget{{path: "large.md"}, {path: "first.md"}, {path: "second.md"}},
	}
	sources, _, err := p.buildRequest([]Source{
		{Path: "large.md", Text: strings.Repeat("x", 4096)},
		{Path: "first.md", Text: "one"}, {Path: "second.md", Text: "two"},
	}, false)
	if err != nil || len(sources) != 2 || len(p.targets) != 2 || p.targets[0].path != "first.md" {
		t.Fatalf("budget bindings: %+v %v", p.targets, err)
	}
	if _, _, err := p.buildRequest(sources[1:], true); err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"S1", "first.md", "large.md"} {
		if _, err := parseEditDraft("FILE: "+marker+"\n```edit\nnew\n```", p.targets); !errors.Is(err, ErrDraft) {
			t.Fatalf("excluded target %q accepted: %v", marker, err)
		}
	}
	edits, err := parseEditDraft("FILE: S2\n```edit\nnew\n```", p.targets)
	if err != nil || len(edits) != 1 || edits[0].Path != "second.md" {
		t.Fatalf("retained id did not resolve: %+v %v", edits, err)
	}
}

func TestParseEditDraftRejectsBadShapes(t *testing.T) {
	targets := []editTarget{{path: "a.md", revision: "r", text: "old"}}
	for _, text := range []string{
		"просто пояснение без блока",
		"```edit\nnew\n",
		"FILE: b.md\n```edit\nnew\n```",
		"```edit\nnew\n```\n```edit\nother\n```",
	} {
		if _, err := parseEditDraft(text, targets); !errors.Is(err, ErrDraft) {
			t.Fatalf("bad draft %q: %v", text, err)
		}
	}
	multi := []editTarget{{path: "a.md", text: "old"}, {path: "b.md", text: "old"}}
	if _, err := parseEditDraft("```edit\nnew\n```", multi); !errors.Is(err, ErrDraft) {
		t.Fatal("multi target without marker accepted")
	}
}

func TestLineDiffShapes(t *testing.T) {
	diff := lineDiff("a.md", "one\ntwo\nthree\n", "one\nTWO\nthree\n")
	if !strings.Contains(diff, "@@ -2,1 +2,1 @@") || !strings.Contains(diff, "-two") || !strings.Contains(diff, "+TWO") ||
		strings.Contains(diff, " one") {
		t.Fatalf("small diff: %s", diff)
	}
	if lineDiff("a.md", "same\n", "same\n") != "" {
		t.Fatal("identical text produced a diff")
	}
	large := strings.Repeat("line\n", 3000)
	changed := strings.ReplaceAll(large, "line\n", "LINE\n")
	diff = lineDiff("a.md", large, changed)
	if !strings.Contains(diff, "@@ -1,3000 +1,3000 @@") {
		t.Fatalf("large diff fallback: %.80s", diff)
	}
}

func TestReviewFindingsAndCoverage(t *testing.T) {
	file := noteSnapshot("note.md", "Параметр равен семи.")
	response := "FINDING\ncategory: contradiction\ntext: Значения расходятся\nsources: [S1]\n\n" +
		"FINDING\ncategory: risk\ntext: Возможный риск без ссылки\nsources: [S99]\n\n" +
		"FINDING\ncategory: gap\ntext: Нет требования\nsources:"
	s, calls := taskService(t, mapFiles{file.Path: file}, nil, response)
	plan, err := s.Prepare(Question{Text: "Параметр", Mode: ModeReview, File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer := waitAnswer(t, s, id)
	if answer.Draft == nil || len(answer.Draft.Findings) != 3 || calls.Load() != 1 {
		t.Fatalf("review draft: %+v", answer)
	}
	confirmed, assumption, gap := answer.Draft.Findings[0], answer.Draft.Findings[1], answer.Draft.Findings[2]
	if confirmed.Category != "contradiction" || !confirmed.Confirmed {
		t.Fatalf("confirmed finding: %+v", confirmed)
	}
	if assumption.Category != "risk" || assumption.Confirmed {
		t.Fatalf("assumption finding: %+v", assumption)
	}
	if gap.Category != "gap" || gap.Confirmed {
		t.Fatalf("gap finding: %+v", gap)
	}
	empty, _ := taskService(t, mapFiles{file.Path: file}, nil, "NO_FINDINGS")
	plan, err = empty.Prepare(Question{Text: "Параметр", Mode: ModeReview, File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	id, err = empty.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer = waitAnswer(t, empty, id)
	if answer.Draft == nil || len(answer.Draft.Findings) != 0 || plan.Total == 0 {
		t.Fatalf("empty review coverage: %+v plan %+v", answer, plan)
	}
	noEvidence, evidenceCalls := taskService(t, mapFiles{file.Path: file}, nil, "")
	if _, err := noEvidence.Prepare(Question{Text: "и", Mode: ModeReview}); !errors.Is(err, ErrEvidence) ||
		evidenceCalls.Load() != 0 {
		t.Fatalf("review without evidence: %v calls %d", err, evidenceCalls.Load())
	}
}

func TestGenerateDocumentTypesAndNoEvidence(t *testing.T) {
	file := noteSnapshot("note.md", "Материал о сервисе.")
	for _, kind := range documentTypes {
		s, calls := taskService(t, mapFiles{file.Path: file}, nil, "# Документ\n\nТекст [S1].")
		question := Question{Text: "Материал", Mode: ModeGenerate, DocType: kind, File: file.Path, Overview: true}
		plan, err := s.Prepare(question)
		if err != nil || plan.Mode != ModeGenerate {
			t.Fatalf("%s plan: %v", kind, err)
		}
		id, err := s.Send(plan.ID, plan.Digest)
		if err != nil {
			t.Fatal(err)
		}
		answer := waitAnswer(t, s, id)
		if answer.Draft == nil || answer.Draft.Document == nil || answer.Draft.Document.Type != kind ||
			answer.Draft.Document.Text != "# Документ\n\nТекст [S1]." || calls.Load() != 1 {
			t.Fatalf("%s draft: %+v", kind, answer)
		}
		doc, err := s.GeneratedDraft(id)
		if err != nil || doc.Type != kind {
			t.Fatalf("%s generated accessor: %+v %v", kind, doc, err)
		}
	}
	for _, kind := range documentTypes {
		prompt := generatePrompts[kind]
		if !strings.Contains(prompt, "## ") || !strings.Contains(prompt, "[S1]") {
			t.Fatalf("%s prompt lacks structure or citations", kind)
		}
	}
	s, calls := taskService(t, mapFiles{file.Path: file}, nil, "")
	if _, err := s.Prepare(Question{Text: "и", Mode: ModeGenerate, DocType: "adr"}); !errors.Is(err, ErrEvidence) ||
		calls.Load() != 0 {
		t.Fatalf("generate without evidence: %v calls %d", err, calls.Load())
	}
}

func TestDiagramExtractionAndStaging(t *testing.T) {
	file := noteSnapshot("note.md", "Текст о системе.")
	s, _ := taskService(t, mapFiles{file.Path: file}, nil, "Пояснение.\n```mermaid\ngraph TD\nA-->B\n```")
	plan, err := s.Prepare(Question{Text: "системе", Mode: ModeDiagram, Engine: "mermaid", File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer := waitAnswer(t, s, id)
	if answer.Draft == nil || answer.Draft.Diagram == nil || answer.Draft.Diagram.Code != "graph TD\nA-->B" {
		t.Fatalf("diagram draft: %+v", answer)
	}
	appended, err := s.StageDiagramEdit(id)
	if err != nil || len(appended) != 1 || appended[0].After != "Текст о системе.\n\n```mermaid\ngraph TD\nA-->B\n```\n" {
		t.Fatalf("diagram append: %+v %v", appended, err)
	}
	wrong, _ := taskService(t, mapFiles{file.Path: file}, nil, "```plantuml\nA -> B\n```")
	plan, err = wrong.Prepare(Question{Text: "системе", Mode: ModeDiagram, Engine: "mermaid", File: file.Path, Overview: true})
	if err != nil {
		t.Fatal(err)
	}
	id, err = wrong.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer = waitAnswer(t, wrong, id)
	if answer.Draft != nil || answer.DraftError == "" {
		t.Fatalf("wrong engine draft: %+v", answer)
	}
	block := noteSnapshot("block.md", "до\n```mermaid\ngraph TD\nA-->B\n```\nпосле\n")
	selection := selectionOf(t, block, "graph TD\nA-->B")
	staged, _ := taskService(t, mapFiles{block.Path: block}, nil, "```mermaid\ngraph TD\nA-->C\n```")
	plan, err = staged.Prepare(Question{Text: "Измени связь", Mode: ModeDiagram, Engine: "mermaid", File: block.Path, Selection: selection})
	if err != nil {
		t.Fatal(err)
	}
	id, err = staged.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	waitAnswer(t, staged, id)
	edits, err := staged.StageDiagramEdit(id)
	if err != nil || len(edits) != 1 {
		t.Fatalf("stage diagram edit: %+v %v", edits, err)
	}
	if edits[0].After != "до\n```mermaid\ngraph TD\nA-->C\n```\nпосле\n" {
		t.Fatalf("staged replacement lost the fence: %q", edits[0].After)
	}
	fenced := selectionOf(t, block, "```mermaid\ngraph TD\nA-->B\n```")
	fencedService, _ := taskService(t, mapFiles{block.Path: block}, nil, "```mermaid\ngraph TD\nA-->C\n```")
	plan, err = fencedService.Prepare(Question{Text: "Измени", Mode: ModeDiagram, Engine: "mermaid", File: block.Path, Selection: fenced})
	if err != nil {
		t.Fatal(err)
	}
	id, err = fencedService.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	waitAnswer(t, fencedService, id)
	edits, err = fencedService.StageDiagramEdit(id)
	if err != nil || edits[0].After != "до\n```mermaid\ngraph TD\nA-->C\n```\nпосле\n" {
		t.Fatalf("fenced staging: %+v %v", edits, err)
	}
}

func TestCancelAndStopAcrossModes(t *testing.T) {
	file := noteSnapshot("note.md", "Текст о системе.")
	for _, mode := range []string{ModeQuestion, ModeEdit, ModeReview, ModeGenerate, ModeDiagram} {
		t.Run(mode, func(t *testing.T) {
			response := "Ответ."
			switch mode {
			case ModeEdit:
				response = "```edit\nНовый текст.\n```"
			case ModeDiagram:
				response = "```mermaid\ngraph TD\nA-->B\n```"
			}
			s, _ := taskService(t, mapFiles{file.Path: file}, nil, response)
			s.provider.(*chatProvider).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				<-r.Context().Done()
				return nil, r.Context().Err()
			})
			question := Question{Text: "системе", Mode: mode, File: file.Path, Overview: mode != ModeEdit}
			if mode == ModeDiagram {
				question.Engine = "mermaid"
			}
			if mode == ModeGenerate {
				question.DocType = "hld"
			}
			plan, err := s.Prepare(question)
			if err != nil {
				t.Fatal(err)
			}
			id, err := s.Send(plan.ID, plan.Digest)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Stop(id); err != nil {
				t.Fatal(err)
			}
			if err := s.Stop(id); err != nil {
				t.Fatalf("stop is not idempotent: %v", err)
			}
			answer := waitAnswer(t, s, id)
			if answer.Status != "cancelled" || answer.Draft != nil {
				t.Fatalf("%s cancelled answer: %+v", mode, answer)
			}
			s.CancelPlan(plan.ID)
			s.CancelPlan(plan.ID)
		})
	}
}

func TestSourceChangedAcrossModes(t *testing.T) {
	for _, mode := range []string{ModeQuestion, ModeEdit, ModeReview, ModeGenerate, ModeDiagram} {
		t.Run(mode, func(t *testing.T) {
			file := noteSnapshot("note.md", "Текст о системе.")
			files := mapFiles{file.Path: file}
			s, calls := taskService(t, files, nil, "Ответ.")
			question := Question{Text: "системе", Mode: mode, File: file.Path, Overview: mode != ModeEdit}
			if mode == ModeDiagram {
				question.Engine = "mermaid"
			}
			if mode == ModeGenerate {
				question.DocType = "hld"
			}
			plan, err := s.Prepare(question)
			if err != nil {
				t.Fatal(err)
			}
			changed := file
			changed.Revision = "sha256:" + strings.Repeat("cd", 32)
			files[file.Path] = changed
			if _, err := s.Send(plan.ID, plan.Digest); !errors.Is(err, ErrChanged) || calls.Load() != 0 {
				t.Fatalf("%s changed source: %v calls %d", mode, err, calls.Load())
			}
		})
	}
}

func TestChangeReviewBudgetAndRepeat(t *testing.T) {
	changes := &fakeChanges{files: []DiffFile{
		{Path: "docs/a.md", Diff: "diff --git a/docs/a.md b/docs/a.md\n-old\n+new\n"},
		{Path: "image.png", Diff: "binary"},
	}}
	file := noteSnapshot("note.md", "Текст.")
	s, calls := taskService(t, mapFiles{file.Path: file}, nil, "Изменился раздел [S1].")
	s.changes = changes
	question := Question{Text: "Объясни изменения", Mode: ModeChangeReview,
		FromCommit: strings.Repeat("a", 40), ToCommit: strings.Repeat("b", 40)}
	plan, err := s.Prepare(question)
	if err != nil || plan.Total != 2 || len(plan.Sources) != 1 || plan.Sources[0].Path != "docs/a.md" {
		t.Fatalf("change plan: %+v %v", plan, err)
	}
	id, err := s.Send(plan.ID, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer := waitAnswer(t, s, id)
	if answer.Draft == nil || answer.Draft.Change == nil || len(answer.Draft.Change.Files) != 1 || calls.Load() != 1 {
		t.Fatalf("change draft: %+v", answer)
	}
	if changes.calls.Load() != 2 {
		t.Fatalf("range reread on send: %d", changes.calls.Load())
	}
	again, err := s.Prepare(question)
	if err != nil {
		t.Fatal(err)
	}
	id, err = s.Send(again.ID, again.Digest)
	if err != nil {
		t.Fatal(err)
	}
	waitAnswer(t, s, id)
	if _, err := s.Send(again.ID, again.Digest); !errors.Is(err, ErrStale) {
		t.Fatalf("replayed plan: %v", err)
	}
	third, err := s.Prepare(question)
	if err != nil {
		t.Fatal(err)
	}
	changes.files[0].Diff = "rewritten"
	if _, err := s.Send(third.ID, third.Digest); !errors.Is(err, ErrChanged) {
		t.Fatalf("rewritten range accepted: %v", err)
	}
	big := &fakeChanges{files: []DiffFile{{Path: "docs/big.md", Diff: strings.Repeat("x", 9000)}}}
	s.changes = big
	if _, err := s.Prepare(question); !errors.Is(err, ErrContext) {
		t.Fatalf("budget exceeded: %v", err)
	}
}

func TestCommandAvailabilityAndPolicyDenial(t *testing.T) {
	file := noteSnapshot("Команды/Обзор.md", "тело")
	file.Command = &document.Command{Name: "Architecture Review", Scope: "current-document", Provider: "local", Mode: ModeReview,
		Prompt: "Проверь архитектуру."}
	external := noteSnapshot("Команды/Внешняя.md", "тело")
	external.Command = &document.Command{Name: "External", Scope: "vault", Provider: RouterProfile, Mode: ModeQuestion,
		Prompt: "Внешний промпт."}
	broken := noteSnapshot("Команды/Сломанная.md", "тело")
	broken.Command = &document.Command{Name: "Broken", Scope: "vault", Provider: LocalProfile, Mode: ModeQuestion,
		Reason: "пустой промпт"}
	commands := &fakeCommands{entries: []index.CommandEntry{
		{Path: file.Path, Command: *file.Command}, {Path: external.Path, Command: *external.Command},
		{Path: broken.Path, Command: *broken.Command},
	}}
	s, calls := taskService(t, mapFiles{file.Path: file, external.Path: external, broken.Path: broken}, nil, "FINDING")
	s.commands = commands
	views, err := s.Commands()
	if err != nil || len(views) != 3 {
		t.Fatalf("command list: %+v %v", views, err)
	}
	byPath := map[string]CommandView{}
	for _, view := range views {
		byPath[view.Path] = view
	}
	if !byPath[file.Path].Available || byPath[file.Path].Reason != "" {
		t.Fatalf("local command unavailable: %+v", byPath[file.Path])
	}
	if byPath[external.Path].Available || byPath[external.Path].Reason == "" {
		t.Fatalf("external command under LOCAL_ONLY: %+v", byPath[external.Path])
	}
	if byPath[broken.Path].Available || byPath[broken.Path].Reason != "пустой промпт" {
		t.Fatalf("broken command: %+v", byPath[broken.Path])
	}
	if _, err := s.PrepareTask(Question{Text: "Проверь", Mode: ModeReview}, external.Path); !errors.Is(err, ErrPolicy) ||
		calls.Load() != 0 {
		t.Fatalf("external command reached HTTP: %v calls %d", err, calls.Load())
	}
	plan, err := s.PrepareTask(Question{Text: "Проверь", File: file.Path, Overview: true}, file.Path)
	if err != nil || plan.Mode != ModeReview {
		t.Fatalf("command task: %+v %v", plan, err)
	}
	if _, err := s.PrepareTask(Question{Text: "Проверь"}, file.Path); !errors.Is(err, ErrQuestion) {
		t.Fatalf("scope mismatch accepted: %v", err)
	}
	if _, err := s.PrepareTask(Question{Text: "Проверь", File: file.Path, Overview: true}, broken.Path); !errors.Is(err, ErrQuestion) {
		t.Fatalf("broken command launched: %v", err)
	}
}
