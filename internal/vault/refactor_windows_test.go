package vault

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

type stubRefactorIndex struct {
	incoming func(context.Context, string) ([]IncomingLink, error)
	broken   func(context.Context) ([]BrokenLink, error)
	tagged   func(context.Context, string) ([]TaggedFile, error)
	anchors  func(context.Context, string) ([]AnchorLink, error)
	cands    func(context.Context, string) ([]string, error)
}

func (s stubRefactorIndex) IncomingForRewrite(ctx context.Context, relative string) ([]IncomingLink, error) {
	if s.incoming != nil {
		return s.incoming(ctx, relative)
	}
	return nil, nil
}
func (s stubRefactorIndex) BrokenLinks(ctx context.Context) ([]BrokenLink, error) {
	if s.broken != nil {
		return s.broken(ctx)
	}
	return nil, nil
}
func (s stubRefactorIndex) FilesWithTag(ctx context.Context, tag string) ([]TaggedFile, error) {
	if s.tagged != nil {
		return s.tagged(ctx, tag)
	}
	return nil, nil
}
func (s stubRefactorIndex) AnchorLinks(ctx context.Context, relative string) ([]AnchorLink, error) {
	if s.anchors != nil {
		return s.anchors(ctx, relative)
	}
	return nil, nil
}
func (s stubRefactorIndex) TextCandidates(ctx context.Context, pattern string) ([]string, error) {
	if s.cands != nil {
		return s.cands(ctx, pattern)
	}
	return nil, nil
}

func TestRefactorPlanFullAndReasons(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"сток.md": "old",
	})
	files := map[string]string{}
	paths := []string{}
	for i := 0; i < 205; i++ {
		name := fmt.Sprintf("p%03d.md", i)
		content := "old value\n"
		files[name] = content
		paths = append(paths, name)
	}
	putTree(t, w, files)
	w.RefactorIndex = stubRefactorIndex{cands: func(context.Context, string) ([]string, error) {
		return paths, nil
	}}
	plan, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "old", Replacement: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 205 {
		t.Fatalf("plan files = %d, want 205", len(plan.Files))
	}
	for _, file := range plan.Files {
		if file.State != RefactorReady || file.Revision == "" || file.EditCount != 1 {
			t.Fatalf("unexpected ready file: %+v", file)
		}
	}

	putTree(t, w, map[string]string{"busy.md": "old", "readonly.md": "old"})
	busy := mustLookup(t, w, "busy.md")
	doc := readNote(t, w, busy)
	if err := w.PutDraft(DraftInput{busy.ID, doc.Revision, "draft", 1}); err != nil {
		t.Fatal(err)
	}
	readonlyFile := filepath.Join(w.RootPath, "readonly.md")
	if err := os.Chmod(readonlyFile, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(readonlyFile, 0600) })
	candidates := []refactorCandidate{
		{path: "busy.md"},
		{path: "readonly.md"},
		{path: "missing.md"},
		{path: "сток.md", expected: "sha256:" + strings.Repeat("0", 64)},
		{path: "сток.md"},
	}
	replan := func(_ string, _ []byte, doc Document) ([]RefactorEdit, error) {
		return []RefactorEdit{{Start: 0, End: len(doc.Text), Old: doc.Text, New: "new"}}, nil
	}
	reasons := w.buildRefactorPlan("test", candidates, replan)
	byPath := map[string]RefactorFile{}
	for _, file := range reasons.Files {
		byPath[file.Path] = file
	}
	for path, reason := range map[string]string{
		"busy.md": ReasonBusy, "readonly.md": ReasonReadOnly, "missing.md": ReasonMissing, "сток.md": ReasonConflict,
	} {
		if file, ok := byPath[path]; !ok || file.State != RefactorUnavailable || file.Reason != reason {
			t.Fatalf("reason for %s: %+v, present=%t", path, file, ok)
		}
	}
}

func TestRefactorLazyDiffAndRepeat(t *testing.T) {
	w, _ := workspaceFile(t, "diff.md", "line1\nold line\nline3\nline4\nline5\n")
	w.RefactorIndex = stubRefactorIndex{cands: func(context.Context, string) ([]string, error) {
		return []string{"diff.md"}, nil
	}}
	plan, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "old line", Replacement: "new line"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 1 {
		t.Fatalf("plan: %+v", plan.Files)
	}
	first, err := w.PlanFileDiff(plan, "diff.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"diff --git a/diff.md b/diff.md", "-old line", "+new line", " line1", " line3"} {
		if !strings.Contains(first, want) {
			t.Fatalf("diff missing %q:\n%s", want, first)
		}
	}
	second, err := w.PlanFileDiff(plan, "diff.md")
	if err != nil || second != first {
		t.Fatalf("repeat diff mismatch: %v\n%s", err, second)
	}
	page, err := w.PlanDiffPage(plan, "diff.md", 0, 3)
	if err != nil || !page.More || page.TotalLines <= 3 || len(strings.Split(page.Diff, "\n")) != 3 {
		t.Fatalf("diff page: %+v, %v", page, err)
	}
}

func TestApplyPlanRollsBackAndRejectsParallel(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{"a.md": "old", "b.md": "old", "c.md": "old"})
	w.RefactorIndex = stubRefactorIndex{cands: func(context.Context, string) ([]string, error) {
		return []string{"a.md", "b.md", "c.md"}, nil
	}}
	plan, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "old", Replacement: "new"})
	if err != nil {
		t.Fatal(err)
	}
	orig := w.replace
	boom := errors.New("boom")
	w.replace = func(dir *platform.Directory, name, stage, backup string) error {
		if name == "b.md" {
			return boom
		}
		return orig(dir, name, stage, backup)
	}
	report, err := w.ApplyPlan(t.Context(), plan, RefactorOptions{Operation: "replace", Record: true})
	w.replace = orig
	if err == nil || !errors.Is(err, ErrRefactorFailed) {
		t.Fatalf("apply failure: %v", err)
	}
	if report.State != "rolled_back" || report.Failed == nil || report.Failed.Path != "b.md" ||
		!slices.Contains(report.RolledBack, "a.md") {
		t.Fatalf("rollback report: %+v", report)
	}
	for _, name := range []string{"a.md", "b.md", "c.md"} {
		if got := readDisk(t, w, mustLookup(t, w, name)); got != "old" {
			t.Fatalf("%s after rollback = %q", name, got)
		}
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("failed apply journaled: %+v", w.Journal())
	}

	// Parallel apply on the same session is rejected.
	putTree(t, w, map[string]string{"d.md": "old"})
	plan1, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "old", Replacement: "one"})
	if err != nil {
		t.Fatal(err)
	}
	plan2, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "old", Replacement: "two"})
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	w.replace = func(dir *platform.Directory, name, stage, backup string) error {
		once.Do(func() { close(started); <-release })
		return orig(dir, name, stage, backup)
	}
	done := make(chan error, 1)
	go func() {
		_, err := w.ApplyPlan(t.Context(), plan1, RefactorOptions{})
		done <- err
	}()
	<-started
	_, busyErr := w.ApplyPlan(t.Context(), plan2, RefactorOptions{})
	if !errors.Is(busyErr, ErrRefactorBusy) {
		t.Fatalf("parallel apply accepted: %v", busyErr)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first apply: %v", err)
	}
	w.replace = orig
}

func TestResumeRefactorAndJournalUndo(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{"a.md": "old", "b.md": "old", "c.md": "old"})
	w.RefactorIndex = stubRefactorIndex{cands: func(context.Context, string) ([]string, error) {
		return []string{"a.md", "b.md", "c.md"}, nil
	}}
	plan, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "old", Replacement: "new"})
	if err != nil {
		t.Fatal(err)
	}
	orig := w.replace
	boom := errors.New("boom")
	w.replace = func(dir *platform.Directory, name, stage, backup string) error {
		if name == "b.md" {
			return boom
		}
		return orig(dir, name, stage, backup)
	}
	partial, err := w.ApplyPlan(t.Context(), plan, RefactorOptions{Operation: "replace", KeepPartial: true, Record: true})
	if err != nil || partial.State != "partial" || !slices.Equal(partial.Applied, []string{"a.md"}) ||
		partial.Failed == nil || partial.Failed.Path != "b.md" {
		t.Fatalf("partial apply: %+v, %v", partial, err)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("partial apply journaled: %+v", w.Journal())
	}
	w.replace = orig
	// b changed externally before resume: resume replans against actual revision.
	if err := os.WriteFile(filepath.Join(w.RootPath, "b.md"), []byte("prefix old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	resumed, err := w.ResumePlan(t.Context(), plan, "b.md", RefactorOptions{Operation: "replace", KeepPartial: true, Record: true})
	if err != nil {
		t.Fatal(err)
	}
	if resumed.State != "applied" || !slices.Equal(resumed.Applied, []string{"a.md", "b.md", "c.md"}) {
		t.Fatalf("resume report: %+v", resumed)
	}
	if got := readDisk(t, w, mustLookup(t, w, "b.md")); got != "prefix new\n" {
		t.Fatalf("resumed b = %q", got)
	}
	journal := w.Journal()
	if len(journal) != 1 || journal[0].Kind != "refactor" || journal[0].Operation != "replace" ||
		journal[0].FileCount != 3 || len(journal[0].BeforeRevisions) != 3 || len(journal[0].Files) != 3 {
		t.Fatalf("refactor journal: %+v", journal)
	}
	undo, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || undo.Kind != "refactor" || len(undo.Files) != 3 || len(undo.Conflicts) != 0 {
		t.Fatalf("undo refactor: %+v, %v", undo, err)
	}
	for _, name := range []string{"a.md", "b.md", "c.md"} {
		want := "old"
		if name == "b.md" {
			want = "prefix old\n"
		}
		if got := readDisk(t, w, mustLookup(t, w, name)); got != want {
			t.Fatalf("%s restored = %q, want %q", name, got, want)
		}
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("undo left journal: %+v", w.Journal())
	}
}

func TestUndoRefactorConflictKeepsOtherRestores(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{"a.md": "old", "b.md": "old"})
	w.RefactorIndex = stubRefactorIndex{cands: func(context.Context, string) ([]string, error) {
		return []string{"a.md", "b.md"}, nil
	}}
	if _, err := w.ReplaceText(t.Context(), ReplaceInput{Pattern: "old", Replacement: "new"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.RootPath, "b.md"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Conflict == nil || report.Conflict.Path != "b.md" || !slices.Equal(report.Files, []string{"a.md"}) {
		t.Fatalf("conflict undo: %+v", report)
	}
	if got := readDisk(t, w, mustLookup(t, w, "a.md")); got != "old" {
		t.Fatalf("a restored = %q", got)
	}
	if got := readDisk(t, w, mustLookup(t, w, "b.md")); got != "changed" {
		t.Fatalf("conflict file overwritten = %q", got)
	}
	if journal := w.Journal(); len(journal) != 1 || journal[0].FileCount != 1 {
		t.Fatalf("journal after partial undo: %+v", journal)
	}
}

func TestReplaceRegexCaptureAndInvalidPattern(t *testing.T) {
	w, _ := workspaceFile(t, "note.md", "foo-123 and bar-7\n")
	before := readDisk(t, w, mustLookup(t, w, "note.md"))
	if _, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "[", Replacement: "x"}); !errors.Is(err, ErrPattern) {
		t.Fatalf("invalid pattern: %v", err)
	}
	if readDisk(t, w, mustLookup(t, w, "note.md")) != before {
		t.Fatal("invalid pattern touched disk")
	}
	report, err := w.ReplaceText(t.Context(), ReplaceInput{Pattern: `(\w+)-(\d+)`, Replacement: "$2:$1"})
	if err != nil || !slices.Equal(report.Applied, []string{"note.md"}) {
		t.Fatalf("replace report: %+v, %v", report, err)
	}
	if got := readDisk(t, w, mustLookup(t, w, "note.md")); got != "123:foo and 7:bar\n" {
		t.Fatalf("regex replacement = %q", got)
	}
}

func TestRenameTagMergePreservesBodyAndProperties(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"A.md": "---\ntags: [Kafka, old]\ntitle: Первая\n---\n# A\nbody old tag stays\n",
		"B.md": "---\ntags: [old]\nstatus: Принято\n---\nBody B\n",
		"C.md": "---\ntags:\n  - old\n  - other\n---\nBody C\n",
	})
	report, err := w.RenameTag(t.Context(), RenameTagInput{OldTag: "OLD", NewTag: "Kafka"})
	if err != nil || report.State != "applied" || len(report.Applied) != 3 {
		t.Fatalf("rename tag: %+v, %v", report, err)
	}
	a := readDisk(t, w, mustLookup(t, w, "A.md"))
	if a != "---\ntags: [Kafka]\ntitle: Первая\n---\n# A\nbody old tag stays\n" {
		t.Fatalf("A = %q", a)
	}
	b := readDisk(t, w, mustLookup(t, w, "B.md"))
	if b != "---\ntags: [Kafka]\nstatus: Принято\n---\nBody B\n" {
		t.Fatalf("B = %q", b)
	}
	c := readDisk(t, w, mustLookup(t, w, "C.md"))
	if c != "---\ntags:\n  - Kafka\n  - other\n---\nBody C\n" {
		t.Fatalf("C = %q", c)
	}
}

func TestRenameHeadingUpdatesOnlyMatchingAnchorLinks(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"Цель.md":         "# Цель\n## Старый заголовок\n## Другой\n",
		"Источник.md":     "[[Цель#Старый заголовок|текст]]\n[[Цель]]\n[[Цель#Другой]]\n[md](Цель.md#старый-заголовок)\n",
		"ТолькоСсылка.md": "[[Цель]]\n",
	})
	plan, err := w.PreviewRenameHeading(t.Context(), RenameHeadingInput{Path: "Цель.md", OldHeading: "Старый заголовок", NewHeading: "Новый раздел"})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(plan.Files, func(file RefactorFile) bool { return file.Path == "ТолькоСсылка.md" }) {
		t.Fatalf("unrelated source in plan: %+v", plan.Files)
	}
	report, err := w.ApplyPlan(t.Context(), plan, RefactorOptions{Operation: "rename_heading", Record: true})
	if err != nil || len(report.Applied) != 2 {
		t.Fatalf("rename heading apply: %+v, %v", report, err)
	}
	if got := readDisk(t, w, mustLookup(t, w, "Цель.md")); got != "# Цель\n## Новый раздел\n## Другой\n" {
		t.Fatalf("target = %q", got)
	}
	want := "[[Цель#новый-раздел|текст]]\n[[Цель]]\n[[Цель#Другой]]\n[md](Цель.md#новый-раздел)\n"
	if got := readDisk(t, w, mustLookup(t, w, "Источник.md")); got != want {
		t.Fatalf("source = %q, want %q", got, want)
	}
	if got := readDisk(t, w, mustLookup(t, w, "ТолькоСсылка.md")); got != "[[Цель]]\n" {
		t.Fatalf("unrelated source changed = %q", got)
	}
}

func TestBulkPropertySetUpdateRemoveValidation(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"A.md": "Body A\n",
		"B.md": "---\ntitle: B\n---\nBody B\n",
		"C.md": "Body C\n",
	})
	if _, err := w.PreviewProperty(t.Context(), PropertyInput{Paths: []string{"A.md"}, Property: "status", Value: "[broken"}); !errors.Is(err, ErrProperty) {
		t.Fatalf("invalid property value: %v", err)
	}
	if _, err := w.PreviewProperty(t.Context(), PropertyInput{Paths: []string{"A.md"}, Property: "bad name", Value: "x"}); !errors.Is(err, ErrProperty) {
		t.Fatalf("invalid property name: %v", err)
	}
	report, err := w.SetProperty(t.Context(), PropertyInput{Paths: []string{"A.md", "B.md"}, Property: "status", Value: "Принято"})
	if err != nil || len(report.Applied) != 2 {
		t.Fatalf("set property: %+v, %v", report, err)
	}
	if got := readDisk(t, w, mustLookup(t, w, "A.md")); got != "---\nstatus: Принято\n---\nBody A\n" {
		t.Fatalf("A = %q", got)
	}
	if got := readDisk(t, w, mustLookup(t, w, "B.md")); got != "---\ntitle: B\nstatus: Принято\n---\nBody B\n" {
		t.Fatalf("B = %q", got)
	}
	report, err = w.SetProperty(t.Context(), PropertyInput{Paths: []string{"A.md", "B.md"}, Property: "status", Value: "Новый"})
	if err != nil || len(report.Applied) != 2 {
		t.Fatalf("update property: %+v, %v", report, err)
	}
	if got := readDisk(t, w, mustLookup(t, w, "A.md")); got != "---\nstatus: Новый\n---\nBody A\n" {
		t.Fatalf("A updated = %q", got)
	}
	removePlan, err := w.PreviewProperty(t.Context(), PropertyInput{Paths: []string{"A.md", "B.md", "C.md"}, Property: "status", Remove: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(removePlan.Files) != 2 || slices.ContainsFunc(removePlan.Files, func(file RefactorFile) bool { return file.Path == "C.md" }) {
		t.Fatalf("remove plan includes unchanged note: %+v", removePlan.Files)
	}
	report, err = w.ApplyPlan(t.Context(), removePlan, RefactorOptions{Operation: "remove_property", Record: true})
	if err != nil || len(report.Applied) != 2 {
		t.Fatalf("remove property: %+v, %v", report, err)
	}
	if got := readDisk(t, w, mustLookup(t, w, "A.md")); got != "---\n---\nBody A\n" {
		t.Fatalf("A removed = %q", got)
	}
	if got := readDisk(t, w, mustLookup(t, w, "B.md")); got != "---\ntitle: B\n---\nBody B\n" {
		t.Fatalf("B removed = %q", got)
	}
	if got := readDisk(t, w, mustLookup(t, w, "C.md")); got != "Body C\n" {
		t.Fatalf("C changed = %q", got)
	}
}

func TestFixBrokenLinksOnlySelected(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"Источник.md": "[a](Нет.md)\n[[Нет]]\n",
		"Цель.md":     "# Цель\n",
	})
	report, err := w.FixBrokenLinks(t.Context(), []BrokenLinkFix{
		{SourcePath: "Источник.md", Line: 1, Raw: "Нет.md", NewTarget: "Цель.md"},
	})
	if err != nil || !slices.Equal(report.Applied, []string{"Источник.md"}) {
		t.Fatalf("fix subset: %+v, %v", report, err)
	}
	if got := readDisk(t, w, mustLookup(t, w, "Источник.md")); got != "[a](Цель.md)\n[[Нет]]\n" {
		t.Fatalf("fixed source = %q", got)
	}
}

func TestRefactorBoundariesEmptyAndUnavailable(t *testing.T) {
	w, _ := workspace(t, "root")
	emptyPlan, err := w.PreviewProperty(t.Context(), PropertyInput{Paths: nil, Property: "status", Value: "x"})
	if err != nil {
		t.Fatal(err)
	}
	report, err := w.ApplyPlan(t.Context(), emptyPlan, RefactorOptions{Operation: "set_property", Record: true})
	if err != nil || report.State != "applied" || len(report.Applied) != 0 || len(report.Skipped) != 0 || len(w.Journal()) != 0 {
		t.Fatalf("empty plan apply: %+v, %v", report, err)
	}
	missing, err := w.PreviewProperty(t.Context(), PropertyInput{Paths: []string{"нет.md"}, Property: "status", Value: "x"})
	if err != nil {
		t.Fatal(err)
	}
	report, err = w.ApplyPlan(t.Context(), missing, RefactorOptions{Operation: "set_property", Record: true})
	if err != nil || len(report.Applied) != 0 || len(report.Skipped) != 1 || report.Skipped[0].Reason != ReasonMissing {
		t.Fatalf("unavailable plan apply: %+v, %v", report, err)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("unavailable apply journaled: %+v", w.Journal())
	}
}

func TestApplyPlanExcludesChosenFileAndJournalsOnlyApplied(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{"a.md": "old", "b.md": "old", "c.md": "old"})
	w.RefactorIndex = stubRefactorIndex{cands: func(context.Context, string) ([]string, error) {
		return []string{"a.md", "b.md", "c.md"}, nil
	}}
	plan, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "old", Replacement: "new"})
	if err != nil {
		t.Fatal(err)
	}
	report, err := w.ApplyPlan(t.Context(), plan, RefactorOptions{Operation: "replace", Exclude: []string{"a.md"}, Record: true})
	if err != nil || report.State != "applied" || !slices.Equal(report.Applied, []string{"b.md", "c.md"}) {
		t.Fatalf("exclude apply: %+v, %v", report, err)
	}
	foundExcluded := false
	for _, item := range report.Skipped {
		if item.Path == "a.md" && item.Reason == ReasonExcluded {
			foundExcluded = true
		}
	}
	if !foundExcluded {
		t.Fatalf("excluded source not reported: %+v", report.Skipped)
	}
	if got := readDisk(t, w, mustLookup(t, w, "a.md")); got != "old" {
		t.Fatalf("excluded file changed: %q", got)
	}
	journal := w.Journal()
	if len(journal) != 1 || journal[0].FileCount != 2 || len(journal[0].BeforeRevisions) != 2 {
		t.Fatalf("journal should reflect applied files only: %+v", journal)
	}
}

func TestPreviewRenameAndMoveLinksBeforeDiskChange(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"Цель.md":     "# Цель\n",
		"Источник.md": "[x](Цель.md)\n",
		"Архив/a.md":  "a\n",
	})
	raw := "[x](Цель.md)\n"
	w.Incoming = incomingFor(raw, IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель.md", Relation: "markdown", Line: 1})
	target := mustLookup(t, w, "Цель.md")
	archive := mustLookup(t, w, "Архив")
	renamePlan, err := w.PreviewRenameLinks(t.Context(), RenameInput{NodeID: target.ID, Name: "Новое.md", OperationID: uuid.NewString()})
	if err != nil || len(renamePlan.Files) != 1 || renamePlan.Files[0].Path != "Источник.md" {
		t.Fatalf("rename preview plan: %+v, %v", renamePlan, err)
	}
	diff, err := w.PlanFileDiff(renamePlan, "Источник.md")
	if err != nil || !strings.Contains(diff, "+[x](Новое.md)") {
		t.Fatalf("rename preview diff: %q, %v", diff, err)
	}
	if got := readDisk(t, w, mustLookup(t, w, "Цель.md")); got != "# Цель\n" {
		t.Fatalf("preview changed disk: %q", got)
	}
	movePlan, err := w.PreviewMoveLinks(t.Context(), MoveInput{NodeID: target.ID, TargetDirID: archive.ID, OperationID: uuid.NewString()})
	if err != nil || len(movePlan.Files) != 1 {
		t.Fatalf("move preview plan: %+v, %v", movePlan, err)
	}
	moveDiff, err := w.PlanFileDiff(movePlan, "Источник.md")
	if err != nil || !strings.Contains(moveDiff, "+[x](Архив/Цель.md)") {
		t.Fatalf("move preview diff: %q, %v", moveDiff, err)
	}
}

func TestRenameReportsAmbiguousSourceReason(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"Цель.md":     "# Цель\n",
		"Источник.md": "[[Цель]]\n",
	})
	target := mustLookup(t, w, "Цель.md")
	raw := "[[Цель]]\n"
	w.Incoming = func(string) ([]IncomingLink, error) {
		return []IncomingLink{{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель", Wiki: true, Relation: "wiki", Line: 1, Ambiguous: true}}, nil
	}
	result, err := w.Rename(t.Context(), RenameInput{target.ID, "Новое.md", uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Links.Updated) != 0 || len(result.Links.Skipped) != 1 || result.Links.Skipped[0].Reason != ReasonAmbiguous {
		t.Fatalf("ambiguous link report: %+v", result.Links)
	}
	if got := readDisk(t, w, mustLookup(t, w, "Источник.md")); got != raw {
		t.Fatalf("ambiguous source rewritten = %q", got)
	}
}

func TestCancelAfterFirstReplacementStillRollsBack(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{"a.md": "old", "b.md": "old"})
	w.RefactorIndex = stubRefactorIndex{cands: func(context.Context, string) ([]string, error) { return []string{"a.md", "b.md"}, nil }}
	plan, err := w.PreviewReplace(t.Context(), ReplaceInput{Pattern: "old", Replacement: "new"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w.savePhase = func(phase string) {
		if phase == "replace" {
			cancel()
		}
	}
	report, err := w.ApplyPlan(ctx, plan, RefactorOptions{Operation: "replace", Record: true})
	if !errors.Is(err, context.Canceled) || !slices.Contains(report.RolledBack, "a.md") {
		t.Fatalf("expected rollback after cancellation: %+v %v", report, err)
	}
	for _, name := range []string{"a.md", "b.md"} {
		if got := readDisk(t, w, mustLookup(t, w, name)); got != "old" {
			t.Fatalf("after rollback %s = %q", name, got)
		}
	}
}
