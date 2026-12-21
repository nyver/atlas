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
	"golang.org/x/sys/windows"
)

func TestRefactorBridgeExtractMergeUndoIndex(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{
		"Notes/A.md":      "Первый абзац.\n\nВторой абзац markerx с [целью](Target.md).\n\nТретий.\n",
		"Notes/Target.md": "# Цель\n",
		"B.md":            "Текст B.\n",
		"C.md":            "Текст C.\n",
	})
	if err := os.MkdirAll(filepath.Join(root, "Out"), 0700); err != nil {
		t.Fatal(err)
	}
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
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
	waitReady()
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 50}))
	nodes := map[string]vault.Node{}
	for _, item := range page.Items {
		nodes[item.Path] = item
	}
	outDir := nodes["Out"]
	notesDir := nodes["Notes"]
	notesPage := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: notesDir.ID, Limit: 50}))
	for _, item := range notesPage.Items {
		nodes[item.Path] = item
	}
	sourceNode := nodes["Notes/A.md"]
	if sourceNode.ID == "" || outDir.ID == "" {
		t.Fatalf("nodes missing: %+v", nodes)
	}
	doc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: sourceNode.ID}))
	selection := "Второй абзац markerx с [целью](Target.md)."
	start := len([]rune(doc.Text[:strings.Index(doc.Text, selection)]))
	// JS UTF-16 offsets: this selection contains only BMP characters, so units == runes.
	plan := require(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "extract",
		NodeID: sourceNode.ID, Start: start, End: start + len([]rune(selection)), TargetDirID: outDir.ID, Name: "Выдержка"}))
	if plan.Create == nil || plan.Create.State != "ready" || plan.ReadyCount != 2 {
		t.Fatalf("extract preview: %+v create=%+v", plan, plan.Create)
	}
	report := require(t, a.RefactorApply(RefactorApplyRequest{SessionRef: ref, PlanID: plan.PlanID}))
	if report.State != "applied" || report.Created != "Out/Выдержка.md" {
		t.Fatalf("extract apply: %+v", report)
	}
	if data, err := os.ReadFile(filepath.Join(root, "Out", "Выдержка.md")); err != nil || !strings.Contains(string(data), "(../Notes/Target.md)") {
		t.Fatalf("extracted file: %q %v", data, err)
	}
	waitIndexedPath(t, a, ref, "markerx", "Out/Выдержка.md", true)
	undone := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	if undone.Conflict != nil || len(undone.Removed) != 1 || undone.Removed[0] != "Out/Выдержка.md" {
		t.Fatalf("undo extract: %+v", undone)
	}
	waitIndexedPath(t, a, ref, "markerx", "Out/Выдержка.md", false)
	if _, err := os.Stat(filepath.Join(root, "Out", "Выдержка.md")); !os.IsNotExist(err) {
		t.Fatalf("undo left created note: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Notes", "A.md")); strings.Contains(string(data), "](../Out/Выдержка.md)") {
		t.Fatalf("undo source link: %q", data)
	}

	// Merge in B, C order and undo through one journal entry (source files untouched).
	bNode, cNode := nodes["B.md"], nodes["C.md"]
	bDoc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: bNode.ID}))
	cDoc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: cNode.ID}))
	merge := require(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "merge",
		TargetDirID: outDir.ID, Name: "Сборник", Sources: []vault.MergeSource{
			{NodeID: bNode.ID, Revision: bDoc.Revision}, {NodeID: cNode.ID, Revision: cDoc.Revision},
		}}))
	if merge.Create == nil || merge.Create.State != "ready" || !strings.Contains(merge.Create.Content, "(../B.md)") {
		t.Fatalf("merge preview: %+v", merge)
	}
	mergeReport := require(t, a.RefactorApply(RefactorApplyRequest{SessionRef: ref, PlanID: merge.PlanID}))
	if mergeReport.State != "applied" || mergeReport.Created != "Out/Сборник.md" {
		t.Fatalf("merge apply: %+v", mergeReport)
	}
	beforeB, _ := os.ReadFile(filepath.Join(root, "B.md"))
	mergeUndo := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	if mergeUndo.Conflict != nil || len(mergeUndo.Removed) != 1 {
		t.Fatalf("undo merge: %+v", mergeUndo)
	}
	afterB, _ := os.ReadFile(filepath.Join(root, "B.md"))
	if string(beforeB) != string(afterB) {
		t.Fatal("merge undo changed source")
	}
	if _, err := os.Stat(filepath.Join(root, "Out", "Сборник.md")); !os.IsNotExist(err) {
		t.Fatalf("merge undo left file: %v", err)
	}
	// A locked created note keeps the journal entry and reports trash failure.
	extract2 := require(t, a.RefactorPreview(RefactorPreviewRequest{SessionRef: ref, Operation: "extract",
		NodeID: sourceNode.ID, Start: start, End: start + len([]rune(selection)), TargetDirID: outDir.ID, Name: "Locked"}))
	require(t, a.RefactorApply(RefactorApplyRequest{SessionRef: ref, PlanID: extract2.PlanID}))
	waitIndexedPath(t, a, ref, "markerx", "Out/Locked.md", true)
	lockedPath := filepath.Join(root, "Out", "Locked.md")
	ptr, err := windows.UTF16PtrFromString(lockedPath)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	lockedUndo := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	_ = windows.CloseHandle(handle)
	if lockedUndo.Conflict == nil || lockedUndo.Conflict.Kind != "trash_failed" {
		t.Fatalf("locked undo: %+v", lockedUndo)
	}
	// Journal remains one entry; retry recycles it.
	journal := require(t, a.OperationsJournal(ref))
	if len(journal) != 1 || journal[0].CreatedPath != "Out/Locked.md" {
		t.Fatalf("journal after locked undo: %+v", journal)
	}
	retry := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	if retry.Conflict != nil || len(retry.Removed) != 1 {
		t.Fatalf("retry undo: %+v", retry)
	}
	waitIndexedPath(t, a, ref, "markerx", "Out/Locked.md", false)
}

func waitIndexedPath(t *testing.T, a *App, ref SessionRef, query, path string, present bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		page := require(t, a.Search(SearchRequest{SessionRef: ref, Query: query, RequestID: uuid.NewString(), Limit: 30}))
		found := false
		for _, item := range page.Items {
			if strings.EqualFold(item.Path, path) {
				found = true
				break
			}
		}
		if found == present {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("indexed path %s present=%v expected %v (results: %+v)", path, found, present, page.Items)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
