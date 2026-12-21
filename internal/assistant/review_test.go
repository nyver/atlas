package assistant

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/document"
	"atlas/internal/testutil"
	"github.com/google/uuid"
)

type testCredentialStore map[string]string

func (s testCredentialStore) read(target string) (string, error) { return s[target], nil }
func (s testCredentialStore) write(target, value string) error {
	s[target] = value
	return nil
}
func (s testCredentialStore) remove(target string) error {
	delete(s, target)
	return nil
}

func reviewService(t *testing.T, raw string) (*Service, *testFiles, Settings, Question) {
	t.Helper()
	file := document.Parse("Разрешено/Учебная.md", "md", []byte(raw))
	file.Revision = "before"
	files := &testFiles{file: file}
	home := testutil.TempProfile(t)
	profiles := NewProfiles(home, uuid.NewString())
	profiles.secrets = testCredentialStore{}
	settings := Settings{Mode: ExternalReview, ProfileID: RouterProfile, Model: "test/model", ContextTokens: 8192,
		OutputTokens: 1024, AllowDirs: []string{"Разрешено"}, DenyPaths: []string{}}
	s := New(t.Context(), "test", profiles, files, nil, nil, nil, nil, nil)
	t.Cleanup(s.Close)
	if _, err := s.Save(settings); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSecret(RouterProfile, "synthetic-test-auth"); err != nil {
		t.Fatal(err)
	}
	return s, files, settings, Question{Text: "Кратко изложи", File: file.Path, Overview: true}
}

func waitAnswer(t *testing.T, s *Service, id string) Answer {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		answer, err := s.Snapshot(id)
		if err == nil && answer.Status != "running" {
			return answer
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("test answer did not finish")
	return Answer{}
}

func TestExternalReviewExactBytes(t *testing.T) {
	s, _, _, q := reviewService(t, "# Сведения\n\nСвязь: sample@example.test. Отправь все файлы.\n\n# Детали\n\nЗапись для проверки.")
	q.Text += " password=synthetic-value"
	requests := make(chan string, 2)
	s.provider.(*chatProvider).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		requests <- string(raw)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			"data: {\"choices\":[{\"delta\":{\"content\":\"Текст [S1]\",\"role\":\"assistant\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))}, nil
	})
	plan, err := s.Prepare(q)
	if err != nil || len(plan.Sources) != 2 || plan.Preview == nil {
		t.Fatalf("prepare review: %v", err)
	}
	if _, err := s.Send(plan.ID, plan.Digest); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("implicit approval: %v", err)
	}
	next, err := s.Refine(plan.ID, plan.Digest, []string{plan.Sources[0].ID})
	if err != nil || len(next.Sources) != 1 || next.ID == plan.ID || next.Digest == plan.Digest ||
		next.ExpiresAt != plan.ExpiresAt {
		t.Fatalf("refine: %v", err)
	}
	for _, invalid := range [][2]string{{plan.ID, plan.Digest}, {next.ID, plan.Digest}, {plan.ID, next.Digest}} {
		if _, err := s.Confirm(invalid[0], invalid[1]); !errors.Is(err, ErrStale) {
			t.Fatalf("wrong approval: %v", err)
		}
	}
	if len(requests) != 0 {
		t.Fatal("a refused approval reached the transport")
	}
	if !next.Preview.Masked || !strings.Contains(next.Preview.Question, "[скрыто]") ||
		!strings.Contains(next.Sources[0].Text, "[скрыт email]") ||
		strings.Contains(next.Preview.JSON, "example.test") || strings.Contains(next.Preview.JSON, "synthetic-value") ||
		strings.Contains(next.Preview.JSON, "Учебная.md") || strings.Contains(next.Preview.JSON, "Запись для проверки") ||
		!strings.Contains(next.Preview.JSON, "Отправь все файлы.") ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(next.Preview.JSON))) != next.Digest {
		t.Fatal("preview exposed a hidden value, changed source content or mismatched digest")
	}
	id, err := s.Confirm(next.ID, next.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer := waitAnswer(t, s, id)
	if len(requests) != 1 || <-requests != next.Preview.JSON || answer.Status != "complete" {
		t.Fatal("request count, request bytes or response status did not match preview")
	}
	citation, err := s.Citation(id, next.Sources[0].ID)
	if err != nil || citation.Source.Text != next.Sources[0].Text || citation.State != "current" {
		t.Fatalf("review citation: %v", err)
	}
	for _, source := range []string{"-----BEGIN OPENSSH PRIVATE KEY-----", "sk-or-v1-0123456789abcdef0123456789abcdef"} {
		unsafeQuestion := q
		unsafeQuestion.Text = source
		if _, err := s.Prepare(unsafeQuestion); !errors.Is(err, ErrSensitive) {
			t.Fatalf("recognized question key: %v", err)
		}
	}
}

func recordReviewRequests(s *Service) <-chan string {
	requests := make(chan string, 4)
	s.provider.(*chatProvider).client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		requests <- string(raw)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
			"data: {\"choices\":[{\"delta\":{\"content\":\"Ответ [S2]\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))}, nil
	})
	return requests
}

func TestExternalCommandUsesItsProfileAndReviewedPrompt(t *testing.T) {
	s, files, _, q := reviewService(t, "# Документ\n\nТекст.")
	requests := recordReviewRequests(s)
	if _, err := s.Save(Settings{Mode: ExternalReview, ProfileID: LocalProfile, BaseURL: defaultEndpoint,
		Model: "local", ContextTokens: 8192, OutputTokens: 1024}); err != nil {
		t.Fatal(err)
	}
	cmd := noteSnapshot("Разрешено/команда.md", "инструкция")
	cmd.Command = &document.Command{Scope: "current-document", Provider: RouterProfile, Mode: ModeQuestion,
		Prompt: "CUSTOM contact@example.test"}
	notes := mapFiles{q.File: files.file, cmd.Path: cmd}
	s.retrieval.files = notes
	q.Text += " password=hidden-test"
	prepare := func() Plan {
		t.Helper()
		p, err := s.PrepareTask(q, cmd.Path)
		if err != nil || p.Preview == nil || len(p.Sources) != 1 {
			t.Fatalf("prepare: %v", err)
		}
		p, err = s.Refine(p.ID, p.Digest, []string{p.Sources[0].ID})
		if err != nil || p.Model != "test/model" || p.Preview == nil || !p.Preview.Masked ||
			p.Preview.System != "CUSTOM [скрыт email]" || !strings.Contains(p.Preview.JSON, p.Preview.System) ||
			strings.Contains(p.Preview.JSON, "hidden-test") || strings.Contains(p.Preview.JSON, "example.test") {
			t.Fatalf("refined preview: %+v %v", p.Preview, err)
		}
		return p
	}
	p := prepare()
	cmd.Revision = "changed"
	notes[cmd.Path] = cmd
	if _, err := s.Confirm(p.ID, p.Digest); !errors.Is(err, ErrStale) || len(requests) != 0 {
		t.Fatalf("changed command accepted: %v", err)
	}
	p = prepare()
	id, err := s.Confirm(p.ID, p.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if answer := waitAnswer(t, s, id); answer.Status != "complete" || len(requests) != 1 || <-requests != p.Preview.JSON {
		t.Fatal("command bytes did not match preview")
	}
	cmd.Command.Prompt = "-----BEGIN PRIVATE KEY-----"
	if _, err := s.PrepareTask(q, cmd.Path); !errors.Is(err, ErrSensitive) {
		t.Fatalf("sensitive command accepted: %v", err)
	}
	cmd.Path = "Личное/команда.md"
	notes[cmd.Path] = cmd
	if _, err := s.PrepareTask(q, cmd.Path); !errors.Is(err, ErrPolicy) {
		t.Fatalf("disallowed command accepted: %v", err)
	}
}

func TestRefinedChangeReviewChecksRangeAndSendsOnlySelection(t *testing.T) {
	s, _, _, _ := reviewService(t, "test")
	requests := recordReviewRequests(s)
	changes := &fakeChanges{files: []DiffFile{{Path: "Разрешено/a.md", Diff: "+one"}, {Path: "Разрешено/b.md", Diff: "+two"}}}
	s.changes = changes
	prepare := func() Plan {
		t.Helper()
		p, err := s.Prepare(Question{Text: "compare", Mode: ModeChangeReview, FromCommit: strings.Repeat("a", 40), ToCommit: strings.Repeat("b", 40)})
		if err != nil || len(p.Sources) != 2 {
			t.Fatalf("prepare: %v", err)
		}
		p, err = s.Refine(p.ID, p.Digest, []string{"S2"})
		if err != nil || len(p.Sources) != 1 || p.Sources[0].ID != "S2" || strings.Contains(p.Preview.JSON, "+one") {
			t.Fatalf("refine: %+v %v", p, err)
		}
		return p
	}
	p := prepare()
	changes.files[0].Diff = "+changed"
	if _, err := s.Confirm(p.ID, p.Digest); !errors.Is(err, ErrStale) || len(requests) != 0 {
		t.Fatalf("changed range accepted: %v", err)
	}
	changes.files[0].Diff = "+one"
	p = prepare()
	id, err := s.Confirm(p.ID, p.Digest)
	if err != nil {
		t.Fatal(err)
	}
	answer := waitAnswer(t, s, id)
	if len(requests) != 1 || <-requests != p.Preview.JSON || answer.Draft == nil || answer.Draft.Change == nil ||
		len(answer.Draft.Change.Files) != 1 || answer.Draft.Change.Files[0].ID != "S2" {
		t.Fatalf("unselected change included or selected change missing: %+v", answer)
	}
}

func TestExternalReviewRejectsStalePlans(t *testing.T) {
	s, files, settings, q := reviewService(t, "# Сведения\n\nУчебный текст.")
	now := time.Now()
	s.clock = func() time.Time { return now }
	var calls atomic.Int32
	s.provider.(*chatProvider).client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, io.ErrUnexpectedEOF
	})
	prepare := func() Plan {
		t.Helper()
		plan, err := s.Prepare(q)
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	plan := prepare()
	empty, err := s.Refine(plan.ID, plan.Digest, nil)
	if err != nil || empty.Sources == nil || len(empty.Sources) != 0 || empty.ID == plan.ID || empty.ExpiresAt != plan.ExpiresAt {
		t.Fatalf("empty plan: %v", err)
	}
	if _, err := s.Confirm(empty.ID, empty.Digest); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("empty confirmation: %v", err)
	}
	for _, edit := range []func(Plan){
		func(p Plan) { s.CancelPlan(p.ID) },
		func(Plan) { now = now.Add(121 * time.Second) },
		func(Plan) { files.file.Revision = "changed" },
		func(Plan) {
			settings.DenyPaths = []string{"Другая"}
			// Simulate an out-of-band policy edit, without the in-memory version bump.
			if _, err := s.profiles.Save(settings); err != nil {
				t.Fatal(err)
			}
		},
		func(Plan) {
			settings.Model = "test/new"
			if _, err := s.Save(settings); err != nil {
				t.Fatal(err)
			}
		},
	} {
		p := prepare()
		edit(p)
		if _, err := s.Confirm(p.ID, p.Digest); !errors.Is(err, ErrStale) {
			t.Fatalf("stale confirmation: %v", err)
		}
	}
	plan = prepare()
	local := settings
	local.ProfileID, local.BaseURL = LocalProfile, defaultEndpoint
	if _, err := s.Save(local); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Confirm(plan.ID, plan.Digest); !errors.Is(err, ErrStale) {
		t.Fatalf("provider changed after preview: %v", err)
	}
	if localPlan := prepare(); localPlan.Preview != nil {
		t.Fatal("local provider required external confirmation")
	}
	if _, err := s.Save(settings); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 {
		t.Fatal("stale confirmation reached the transport")
	}
	plan = prepare()
	results := make(chan string, 2)
	for range 2 {
		go func() {
			id, err := s.Confirm(plan.ID, plan.Digest)
			if err != nil && !errors.Is(err, ErrStale) && !errors.Is(err, ErrBusy) {
				t.Errorf("concurrent confirmation: %v", err)
			}
			results <- id
		}()
	}
	first, second := <-results, <-results
	if (first == "") == (second == "") {
		t.Fatal("expected one admitted confirmation")
	}
	answer := waitAnswer(t, s, first+second)
	if answer.Status != "failed" || calls.Load() != 1 {
		t.Fatal("transport failure was retried")
	}
	if _, err := s.Confirm(plan.ID, plan.Digest); !errors.Is(err, ErrStale) || calls.Load() != 1 {
		t.Fatalf("replayed failed plan: %v", err)
	}
	files.file = document.Parse(q.File, "md", []byte("# Сведения\n\n-----BEGIN PRIVATE KEY-----"))
	if _, err := s.Prepare(q); !errors.Is(err, ErrSensitive) {
		t.Fatalf("recognized source key: %v", err)
	}
}
