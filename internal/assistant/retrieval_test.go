package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"atlas/internal/document"
	"atlas/internal/index"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type testFiles struct {
	file document.Snapshot
	err  error
}

func (f *testFiles) Read(context.Context, string) (document.Snapshot, error) {
	return f.file, f.err
}

func (*testFiles) VerifyDirectory(string) error { return nil }

type testIndex struct {
	hit       index.EvidenceChunk
	refreshes int
}

func (i *testIndex) Evidence(_ context.Context, _, _, _ string, linked []string, _ int, _ *index.EvidencePaths) (index.EvidenceResult, error) {
	result := index.EvidenceResult{Partial: true}
	if len(linked) == 0 {
		result.Chunks = []index.EvidenceChunk{i.hit}
	}
	return result, nil
}

func (i *testIndex) RefreshEvidence(_ context.Context, _ []string) error {
	i.refreshes++
	return nil
}

func TestRetrievalReportsRepeatedSourceChange(t *testing.T) {
	original := document.Parse("note.md", "md", []byte("Экземпляры рассчитываются."))
	changed := original
	changed.Revision = "new"
	file := &testFiles{file: changed}
	catalogue := &testIndex{hit: index.EvidenceChunk{Path: original.Path, Revision: "old", Hash: original.Chunks[0].Hash}}
	search := retrieval{index: catalogue, files: file}
	if _, _, _, err := search.pick(t.Context(), Question{Text: "Где рассчитываются экземпляры?"}); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if catalogue.refreshes != 1 {
		t.Fatalf("refreshed %d times", catalogue.refreshes)
	}
	catalogue.hit.Revision = file.file.Revision
	if sources, _, partial, err := search.pick(t.Context(), Question{Text: "Где рассчитываются экземпляры?"}); err != nil || len(sources) != 1 || !partial {
		t.Fatalf("partial results: %v %v %v", sources, partial, err)
	}
}

func TestSelectionAndLongUnicodeSource(t *testing.T) {
	file := document.Parse("note.md", "md", []byte("\ufeff---\r\ntags: test\r---\n# Заголовок\n\n"+strings.Repeat("🌿", 3000)))
	file.Revision = "revision"
	offset := strings.Index(file.Text, "🌿")
	text := "🌿🌿"
	sum := sha256.Sum256([]byte(text))
	source, err := selected(file, Selection{Text: text, Start: offset, Digest: hex.EncodeToString(sum[:]),
		Revision: file.Revision, FirstLine: 6, Column: 1})
	if err != nil || source.FirstLine != 6 || source.Text != text || source.Column != 1 || source.EndColumn != 3 {
		t.Fatalf("selected range: %+v %v", source, err)
	}
	var reconstructed strings.Builder
	first := file.Chunks[0].Offset
	for _, chunk := range file.Chunks {
		for _, part := range split(file, chunk) {
			reconstructed.WriteString(part.Text)
			if part.start < first || !utf8.ValidString(part.Text) || part.Text != file.Text[part.start:part.start+len(part.Text)] {
				t.Fatal("snapshot did not preserve the checked range")
			}
		}
	}
	if reconstructed.String() != file.Text[first:] {
		t.Fatal("long Unicode text was dropped or split between bytes")
	}
}

func TestOverviewBudgetAndPlanLifetime(t *testing.T) {
	raw := strings.Repeat("# Заголовок\n\nАбзац для контекста.\n\n", 12)
	snapshot := document.Parse("overview.md", "md", []byte(raw))
	snapshot.Revision = "before"
	profiles := NewProfiles(t.TempDir(), uuid.NewString())
	settings, err := profiles.View()
	if err != nil {
		t.Fatal(err)
	}
	settings.Model = "training"
	if _, err := profiles.Save(settings.Settings); err != nil {
		t.Fatal(err)
	}
	file := &testFiles{file: snapshot}
	app := New(t.Context(), "isolated", profiles, file, nil, nil, nil, nil, nil)
	t.Cleanup(app.Close)
	now := time.Now()
	app.clock = func() time.Time { return now }
	question := Question{Text: "Кратко изложи", File: snapshot.Path, Overview: true}
	plan, err := app.Prepare(question)
	if err != nil || plan.Total != 12 || len(plan.Sources) != 6 || plan.Sources[5].LastLine < 40 {
		t.Fatalf("overview coverage: %+v %v", plan, err)
	}
	now = now.Add(121 * time.Second)
	if _, err := app.Send(plan.ID, plan.Digest); !errors.Is(err, ErrStale) {
		t.Fatalf("expired plan: %v", err)
	}
	plan, err = app.Prepare(question)
	if err != nil {
		t.Fatal(err)
	}
	file.err = vault.ErrConflict
	if _, err := app.Send(plan.ID, plan.Digest); !errors.Is(err, ErrChanged) {
		t.Fatalf("changed file sent: %v", err)
	}
	file.err = nil
	settings.ContextTokens, settings.OutputTokens = 800, 720
	if _, err := app.Save(settings.Settings); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Prepare(question); !errors.Is(err, ErrContext) {
		t.Fatalf("context budget: %v", err)
	}
}
