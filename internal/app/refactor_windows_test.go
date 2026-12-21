package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func TestRefactorBridgeRejectsForeignPlanAndSession(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	note := "Заметка.md"
	original := "исходный текст\n"
	if err := os.WriteFile(filepath.Join(root, note), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}

	plan := require(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "set_property",
		Paths: []string{note}, Property: "status", Value: "Принято"}))
	if plan.PlanID == "" || plan.FileCount != 1 || plan.ReadyCount != 1 {
		t.Fatalf("preview plan: %+v", plan)
	}
	disk := func() string {
		data, err := os.ReadFile(filepath.Join(root, note))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if code := codeOf(t, a.RefactorApply(RefactorApplyRequest{SessionRef: SessionRef{"чужая-сессия"}, PlanID: plan.PlanID})); code != "SESSION_CLOSED" {
		t.Fatalf("foreign session code: %s", code)
	}
	if disk() != original {
		t.Fatal("foreign session changed disk")
	}
	foreign := uuid.NewString()
	for name, response := range map[string]Result[vault.RefactorReport]{
		"foreign apply":  a.RefactorApply(RefactorApplyRequest{SessionRef: ref, PlanID: foreign}),
		"foreign resume": a.RefactorResume(RefactorResumeRequest{SessionRef: ref, PlanID: foreign}),
	} {
		if code := codeOf(t, response); code != "REFACTOR_PLAN_UNAVAILABLE" {
			t.Fatalf("%s code: %s", name, code)
		}
	}
	if code := codeOf(t, a.RefactorDiff(RefactorDiffRequest{SessionRef: ref, PlanID: foreign, Path: note})); code != "REFACTOR_PLAN_UNAVAILABLE" {
		t.Fatalf("foreign diff code: %s", code)
	}
	if disk() != original {
		t.Fatal("foreign plan changed disk")
	}
	require(t, a.RefactorCancel(RefactorPlanRequest{SessionRef: ref, PlanID: plan.PlanID}))
	if code := codeOf(t, a.RefactorApply(RefactorApplyRequest{SessionRef: ref, PlanID: plan.PlanID})); code != "REFACTOR_PLAN_UNAVAILABLE" {
		t.Fatalf("cancelled plan apply code: %s", code)
	}
	if code := codeOf(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "replace", Pattern: "["})); code != "INVALID_PATTERN" {
		t.Fatalf("invalid pattern code: %s", code)
	}
	if code := codeOf(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "set_property",
		Paths: []string{note}, Property: "status", Value: "[broken"})); code != "INVALID_PROPERTY" {
		t.Fatalf("invalid property code: %s", code)
	}
}

func TestRefactorBridgeRenameOver200LinksAndUndo(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	if err := os.WriteFile(filepath.Join(root, "Цель.md"), []byte("# Цель\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sourceDir := filepath.Join(root, "Источники")
	if err := os.MkdirAll(sourceDir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 201; i++ {
		name := filepath.Join(sourceDir, "s"+pad3(i)+".md")
		if err := os.WriteFile(name, []byte("[x](../Цель.md)\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitReady := func() {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			status := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
			if status.State == "error" {
				t.Fatalf("index failed: %+v", status)
			}
			if !status.Running && status.Available {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("index did not become ready")
	}
	waitReady()
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20}))
	var target vault.Node
	for _, item := range page.Items {
		if item.Path == "Цель.md" {
			target = item
		}
	}
	if target.ID == "" {
		t.Fatalf("target not listed: %+v", page.Items)
	}
	plan := require(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "rename",
		NodeID: target.ID, Name: "Новое.md"}))
	if plan.FileCount != 201 || plan.ReadyCount != 201 || plan.EditCount != 201 {
		t.Fatalf("rename preview plan: %+v", plan)
	}
	diffPage := require(t, a.RefactorDiff(RefactorDiffRequest{SessionRef: ref, PlanID: plan.PlanID, Path: "Источники/s000.md", Limit: 200}))
	if !strings.Contains(diffPage.Diff, "+[x](../Новое.md)") {
		t.Fatalf("rename preview diff: %q", diffPage.Diff)
	}
	require(t, a.RefactorCancel(RefactorPlanRequest{SessionRef: ref, PlanID: plan.PlanID}))
	report := require(t, a.RenameNode(RenameNodeRequest{SessionRef: ref, RenameInput: vault.RenameInput{
		NodeID: target.ID, Name: "Новое.md", OperationID: uuid.NewString(),
	}}))
	if report.Node.Path != "Новое.md" || len(report.Links.Updated) != 201 || len(report.Links.Skipped) != 0 {
		t.Fatalf("rename report: %+v", report)
	}
	data, err := os.ReadFile(filepath.Join(root, "Источники", "s200.md"))
	if err != nil || string(data) != "[x](../Новое.md)\n" {
		t.Fatalf("last source rewrite = %q, %v", data, err)
	}
	journal := require(t, a.OperationsJournal(ref))
	if len(journal) != 1 || journal[0].Kind != "rename" || journal[0].OperationID == "" ||
		journal[0].OperationID != journal[0].ID {
		t.Fatalf("rename journal: %+v", journal)
	}
	// Undo immediately, before the debounced index update, restores file and links together.
	undone := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	if undone.Kind != "rename" || undone.Path != "Цель.md" || len(undone.Links.Updated) != 201 {
		t.Fatalf("rename undo: %+v", undone)
	}
	data, err = os.ReadFile(filepath.Join(root, "Источники", "s200.md"))
	if err != nil || string(data) != "[x](../Цель.md)\n" {
		t.Fatalf("undo did not restore links: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(root, "Новое.md")); !os.IsNotExist(err) {
		t.Fatalf("undo left renamed file: %v", err)
	}
	if len(require(t, a.OperationsJournal(ref))) != 0 {
		t.Fatal("rename journal not removed after undo")
	}
}

func pad3(value int) string {
	return string([]byte{'0' + byte(value/100), '0' + byte(value/10%10), '0' + byte(value%10)})
}

func TestRefactorBridgeTagRenameUpdatesIndex(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	for name, text := range map[string]string{
		"A.md": "---\ntags: [old]\n---\n# A\n",
		"B.md": "---\ntags: [other, old]\n---\n# B\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitReady := func() {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			status := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
			if !status.Running && status.Available && status.State != "error" {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("index did not become ready")
	}
	count := func(query string) int {
		t.Helper()
		page := require(t, a.Search(SearchRequest{SessionRef: ref, Query: query, RequestID: uuid.NewString(), Limit: 10}))
		return len(page.Items)
	}
	waitReady()
	plan := require(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "rename_tag", OldTag: "OLD", NewTag: "new"}))
	if plan.FileCount != 2 || plan.ReadyCount != 2 {
		t.Fatalf("tag rename plan: %+v", plan)
	}
	report := require(t, a.RefactorApply(RefactorApplyRequest{SessionRef: ref, PlanID: plan.PlanID}))
	if report.State != "applied" || len(report.Applied) != 2 {
		t.Fatalf("tag rename report: %+v", report)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && (count("tag:old") != 0 || count("tag:new") != 2) {
		time.Sleep(25 * time.Millisecond)
	}
	if old, updated := count("tag:old"), count("tag:new"); old != 0 || updated != 2 {
		t.Fatalf("tag search after rename: old=%d new=%d", old, updated)
	}
}

func TestRefactorBridgeApplyUpdatesIndexAndJournal(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	for name, text := range map[string]string{"A.md": "alpha beta\n", "B.md": "alpha gamma\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitReady := func() {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			status := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
			if status.State == "error" {
				t.Fatalf("index failed: %+v", status)
			}
			if !status.Running && status.Available {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("index did not become ready")
	}
	searchCount := func(query string) int {
		t.Helper()
		page := require(t, a.Search(SearchRequest{SessionRef: ref, Query: query, RequestID: uuid.NewString(), Limit: 10}))
		return len(page.Items)
	}
	waitReady()

	plan := require(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "replace",
		Pattern: "alpha", Replacement: "omega"}))
	if plan.FileCount != 2 || plan.ReadyCount != 2 || plan.EditCount != 2 {
		t.Fatalf("replace plan: %+v", plan)
	}
	page := require(t, a.RefactorDiff(RefactorDiffRequest{SessionRef: ref, PlanID: plan.PlanID, Path: "A.md", Limit: 200}))
	if !strings.Contains(page.Diff, "-alpha") || !strings.Contains(page.Diff, "+omega") {
		t.Fatalf("plan diff: %q", page.Diff)
	}
	report := require(t, a.RefactorApply(RefactorApplyRequest{SessionRef: ref, PlanID: plan.PlanID}))
	if report.State != "applied" || len(report.Applied) != 2 || len(report.Skipped) != 0 {
		t.Fatalf("apply report: %+v", report)
	}
	for _, name := range []string{"A.md", "B.md"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !strings.Contains(string(data), "omega") {
			t.Fatalf("%s content = %q, %v", name, data, err)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && searchCount("omega") != 2 {
		time.Sleep(25 * time.Millisecond)
	}
	if count := searchCount("omega"); count != 2 {
		t.Fatalf("indexed changed files = %d, want 2", count)
	}
	journal := require(t, a.OperationsJournal(ref))
	if len(journal) != 1 || journal[0].Kind != "refactor" || journal[0].Operation != "replace" ||
		journal[0].FileCount != 2 || len(journal[0].BeforeRevisions) != 2 {
		t.Fatalf("refactor journal: %+v", journal)
	}
	undone := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	if undone.Kind != "refactor" || len(undone.Files) != 2 {
		t.Fatalf("undo refactor: %+v", undone)
	}
	for _, name := range []string{"A.md", "B.md"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || !strings.Contains(string(data), "alpha") {
			t.Fatalf("%s restored = %q, %v", name, data, err)
		}
	}
	if len(require(t, a.OperationsJournal(ref))) != 0 {
		t.Fatal("refactor journal not removed after undo")
	}
}
