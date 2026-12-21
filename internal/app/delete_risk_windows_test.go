package app

import (
	"os"
	"path/filepath"
	"testing"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

func writeDeleteFixture(t *testing.T, root, name, text string) {
	t.Helper()
	filename := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func deleteNodeNamed(t *testing.T, a *App, ref SessionRef, dirID, name string) vault.Node {
	t.Helper()
	return findNode(t, a, ref, dirID, name)
}

func TestUndoCopyRiskPreviewChangedAndPartial(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	writeDeleteFixture(t, root, "00.md", "# База\n")
	writeDeleteFixture(t, root, "Оригинал.md", "оригинал\n")
	writeDeleteFixture(t, root, "Источник/Файл.txt", "исходный")
	writeDeleteFixture(t, root, "Копии/placeholder.md", "")
	writeDeleteFixture(t, root, "Ссылка.md", "[файл](Копии/Источник/Файл.txt)\n")
	writeDeleteFixture(t, root, "Ссылка2.md", "[копия](Копии/Оригинал.md)\n")
	writeDeleteFixture(t, root, "БезСсылок.txt", "без ссылок")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	source := deleteNodeNamed(t, a, ref, session.RootID, "Источник")
	copies := deleteNodeNamed(t, a, ref, session.RootID, "Копии")
	original := deleteNodeNamed(t, a, ref, session.RootID, "Оригинал.md")
	unused := deleteNodeNamed(t, a, ref, session.RootID, "БезСсылок.txt")

	// Links to a copied folder and its files require the preview warning.
	require(t, a.CopyNode(CopyNodeRequest{SessionRef: ref, CopyInput: vault.CopyInput{
		NodeID: source.ID, TargetDirID: copies.ID, OperationID: uuid.NewString(),
	}}))
	report := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	if report.Conflict == nil || report.Conflict.Kind != "delete_risk" || report.DeletePreview == nil ||
		report.DeletePreview.PlanID == "" || report.DeletePreview.LinkCount != 1 ||
		len(report.DeletePreview.Links) != 1 || report.DeletePreview.Links[0].SourcePath != "Ссылка.md" ||
		report.DeletePreview.Links[0].Target != "Копии/Источник/Файл.txt" {
		t.Fatalf("folder copy risk report: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(root, "Копии", "Источник", "Файл.txt")); err != nil {
		t.Fatalf("refused undo removed copy: %v", err)
	}
	if journal := require(t, a.OperationsJournal(ref)); len(journal) != 1 {
		t.Fatalf("refused undo removed journal: %+v", journal)
	}
	accepted := require(t, a.UndoOperation(UndoOperationRequest{SessionRef: ref, UndoInput: vault.UndoInput{
		EntryID: report.EntryID, PlanID: report.DeletePreview.PlanID, AcceptRisk: true,
	}}))
	if accepted.Kind != "copy" || accepted.PreviousPath != "Копии/Источник" {
		t.Fatalf("accepted copy undo: %+v", accepted)
	}
	if _, err := os.Stat(filepath.Join(root, "Копии", "Источник")); !os.IsNotExist(err) {
		t.Fatalf("accepted undo left folder copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Источник", "Файл.txt")); err != nil {
		t.Fatalf("undo copy touched original: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Ссылка.md")); string(data) != "[файл](Копии/Источник/Файл.txt)\n" {
		t.Fatalf("undo copy rewrote note: %q", data)
	}
	if journal := require(t, a.OperationsJournal(ref)); len(journal) != 0 {
		t.Fatalf("accepted undo left journal: %+v", journal)
	}

	// A changed copy asks for confirmation first, then shows the link warning.
	original = deleteNodeNamed(t, a, ref, session.RootID, "Оригинал.md")
	copies = deleteNodeNamed(t, a, ref, session.RootID, "Копии")
	require(t, a.CopyNode(CopyNodeRequest{SessionRef: ref, CopyInput: vault.CopyInput{
		NodeID: original.ID, TargetDirID: copies.ID, OperationID: uuid.NewString(),
	}}))
	copiedPath := filepath.Join(root, "Копии", "Оригинал.md")
	if err := os.WriteFile(copiedPath, []byte("изменено"), 0600); err != nil {
		t.Fatal(err)
	}
	changed := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	if changed.Conflict == nil || changed.Conflict.Kind != "changed_copy" {
		t.Fatalf("changed copy conflict: %+v", changed)
	}
	second := require(t, a.UndoOperation(UndoOperationRequest{SessionRef: ref, UndoInput: vault.UndoInput{
		EntryID: changed.EntryID, ConfirmChangedCopy: true,
	}}))
	if second.Conflict == nil || second.Conflict.Kind != "delete_risk" || second.DeletePreview == nil ||
		second.DeletePreview.LinkCount != 1 || len(second.DeletePreview.Links) != 1 ||
		second.DeletePreview.Links[0].SourcePath != "Ссылка2.md" {
		t.Fatalf("changed copy link risk: %+v", second)
	}
	if _, err := os.Stat(copiedPath); err != nil {
		t.Fatalf("unconfirmed changed copy removed: %v", err)
	}
	require(t, a.UndoOperation(UndoOperationRequest{SessionRef: ref, UndoInput: vault.UndoInput{
		EntryID: changed.EntryID, ConfirmChangedCopy: true, PlanID: second.DeletePreview.PlanID, AcceptRisk: true,
	}}))
	if _, err := os.Stat(copiedPath); !os.IsNotExist(err) {
		t.Fatalf("confirmed changed copy remained: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Оригинал.md")); string(data) != "оригинал\n" {
		t.Fatalf("copy undo changed original: %q", data)
	}

	// A copy without its own links still requires explicit risk consent when
	// the full check is incomplete; a changed check requires a fresh preview.
	unused = deleteNodeNamed(t, a, ref, session.RootID, "БезСсылок.txt")
	copies = deleteNodeNamed(t, a, ref, session.RootID, "Копии")
	require(t, a.CopyNode(CopyNodeRequest{SessionRef: ref, CopyInput: vault.CopyInput{
		NodeID: unused.ID, TargetDirID: copies.ID, OperationID: uuid.NewString(),
	}}))
	lockedPath := filepath.Join(root, "Ссылка.md")
	ptr, err := windows.UTF16PtrFromString(lockedPath)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(ptr, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	partial := require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	_ = windows.CloseHandle(handle)
	if partial.Conflict == nil || partial.Conflict.Kind != "delete_risk" || partial.DeletePreview == nil ||
		!partial.DeletePreview.Partial || partial.DeletePreview.LinkCount != 0 {
		t.Fatalf("incomplete check risk: %+v", partial)
	}
	if journal := require(t, a.OperationsJournal(ref)); len(journal) != 1 {
		t.Fatalf("incomplete check removed journal: %+v", journal)
	}
	expectCode(t, a.UndoOperation(UndoOperationRequest{SessionRef: ref, UndoInput: vault.UndoInput{
		EntryID: partial.EntryID, PlanID: partial.DeletePreview.PlanID, AcceptRisk: true,
	}}), "DELETE_PLAN_UNAVAILABLE")
	if _, err := os.Stat(filepath.Join(root, "Копии", "БезСсылок.txt")); err != nil {
		t.Fatalf("stale incomplete plan removed copy: %v", err)
	}
	if journal := require(t, a.OperationsJournal(ref)); len(journal) != 1 {
		t.Fatalf("stale incomplete plan removed journal: %+v", journal)
	}
	require(t, a.UndoLastOperation(UndoOperationRequest{SessionRef: ref}))
	if _, err := os.Stat(filepath.Join(root, "Копии", "БезСсылок.txt")); !os.IsNotExist(err) {
		t.Fatalf("fresh complete undo left copy: %v", err)
	}
}

func TestDeletePlanRiskStaleAndSubstitution(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	writeDeleteFixture(t, root, "00 Главная.md", "# Главная\n")
	writeDeleteFixture(t, root, "Цель.md", "# Цель\n")
	writeDeleteFixture(t, root, "Ссылка.md", "[цель](Цель.md)\n")
	writeDeleteFixture(t, root, "Папка/вложено.txt", "вложено")
	writeDeleteFixture(t, root, "Внешняя.md", "[файл](Папка/вложено.txt)\n")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	target := deleteNodeNamed(t, a, ref, session.RootID, "Цель.md")
	source := deleteNodeNamed(t, a, ref, session.RootID, "Ссылка.md")
	folder := deleteNodeNamed(t, a, ref, session.RootID, "Папка")

	// Direct call without a preview plan is rejected.
	expectCode(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: target.ID, OperationID: uuid.NewString(), Permanent: true}}),
		"DELETE_PLAN_UNAVAILABLE")
	if _, err := os.Stat(filepath.Join(root, target.Path)); err != nil {
		t.Fatalf("direct delete touched target: %v", err)
	}

	plain := require(t, a.DeletePreview(NodeRequest{SessionRef: ref, NodeID: target.ID, Permanent: true}))
	if plain.PlanID == "" || plain.LinkCount != 1 || len(plain.Links) != 1 ||
		plain.Links[0].SourcePath != "Ссылка.md" || plain.Links[0].Line != 1 || len(plain.Paths) != 1 {
		t.Fatalf("preview with reference: %+v", plain)
	}
	// Changing the delete method invalidates the plan.
	expectCode(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: target.ID, OperationID: uuid.NewString(), Permanent: false},
		PlanID:      plain.PlanID, AcceptRisk: true}), "DELETE_PLAN_UNAVAILABLE")

	// A new link after the preview rejects the old plan.
	writeDeleteFixture(t, root, "Ссылка.md", "[цель](Цель.md)\n[ещё раз](Цель.md)\n")
	expectCode(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: target.ID, OperationID: uuid.NewString(), Permanent: true},
		PlanID:      plain.PlanID, AcceptRisk: true}), "DELETE_PLAN_UNAVAILABLE")
	if _, err := os.Stat(filepath.Join(root, target.Path)); err != nil {
		t.Fatalf("stale plan deleted target: %v", err)
	}

	fresh := require(t, a.DeletePreview(NodeRequest{SessionRef: ref, NodeID: target.ID, Permanent: true}))
	if fresh.LinkCount != 2 {
		t.Fatalf("fresh preview links: %+v", fresh)
	}
	// Links require explicit risk consent.
	expectCode(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: target.ID, OperationID: uuid.NewString(), Permanent: true},
		PlanID:      fresh.PlanID}), "DELETE_RISK_REQUIRED")
	if _, err := os.Stat(filepath.Join(root, target.Path)); err != nil {
		t.Fatalf("unconfirmed delete touched target: %v", err)
	}
	require(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: target.ID, OperationID: uuid.NewString(), Permanent: true},
		PlanID:      fresh.PlanID, AcceptRisk: true}))
	if _, err := os.Stat(filepath.Join(root, target.Path)); !os.IsNotExist(err) {
		t.Fatalf("confirmed delete left target: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "Ссылка.md")); string(data) != "[цель](Цель.md)\n[ещё раз](Цель.md)\n" {
		t.Fatalf("delete rewrote remaining note: %q", data)
	}

	// Buffer references are shown with their version and invalidate a plan
	// when the buffer version changes.
	writeDeleteFixture(t, root, "БуферЦель.md", "# Цель\n")
	// Refresh the root registration by listing again.
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 100}))
	var bufferTarget vault.Node
	for _, item := range page.Items {
		if item.Name == "БуферЦель.md" {
			bufferTarget = item
		}
	}
	if bufferTarget.ID == "" {
		t.Fatal("buffer target missing")
	}
	doc := require(t, a.ReadFile(FileRequest{ref, source.ID}))
	bufferPlan := require(t, a.DeletePreview(NodeRequest{SessionRef: ref, NodeID: bufferTarget.ID, Permanent: true,
		Buffers: []vault.OpenNoteBuffer{{TabID: "tab-1", FileID: source.ID, BaseRevision: doc.Revision,
			EditSeq: 4, Text: "[буфер](БуферЦель.md)\n"}}}))
	if bufferPlan.LinkCount != 1 || len(bufferPlan.Links) != 1 || !bufferPlan.Links[0].Unsaved ||
		bufferPlan.Links[0].SourceKind != "buffer" || bufferPlan.Links[0].TabID != "tab-1" || bufferPlan.Links[0].EditSeq != 4 {
		t.Fatalf("buffer reference preview: %+v", bufferPlan)
	}
	expectCode(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: bufferTarget.ID, OperationID: uuid.NewString(), Permanent: true},
		PlanID:      bufferPlan.PlanID, AcceptRisk: true,
		Buffers: []vault.OpenNoteBuffer{{TabID: "tab-1", FileID: source.ID, BaseRevision: doc.Revision,
			EditSeq: 5, Text: "[буфер](БуферЦель.md)\n"}}}), "DELETE_PLAN_UNAVAILABLE")
	require(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: bufferTarget.ID, OperationID: uuid.NewString(), Permanent: true},
		PlanID:      bufferPlan.PlanID, AcceptRisk: true,
		Buffers: []vault.OpenNoteBuffer{{TabID: "tab-1", FileID: source.ID, BaseRevision: doc.Revision,
			EditSeq: 4, Text: "[буфер](БуферЦель.md)\n"}}}))

	// Folder preview includes links to descendants.
	folderPreview := require(t, a.DeletePreview(NodeRequest{SessionRef: ref, NodeID: folder.ID, Permanent: true}))
	if folderPreview.LinkCount != 1 || folderPreview.Links[0].SourcePath != "Внешняя.md" ||
		folderPreview.Links[0].Target != "Папка/вложено.txt" || len(folderPreview.Paths) != 2 {
		t.Fatalf("folder preview: %+v", folderPreview)
	}
	require(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: folder.ID, OperationID: uuid.NewString(), Permanent: true},
		PlanID:      folderPreview.PlanID, AcceptRisk: true}))
	if _, err := os.Stat(filepath.Join(root, "Папка")); !os.IsNotExist(err) {
		t.Fatalf("folder remained after delete: %v", err)
	}

	// Substituted target is rejected.
	writeDeleteFixture(t, root, "Подмена.md", "исходный")
	page = require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 100}))
	var substitute vault.Node
	for _, item := range page.Items {
		if item.Name == "Подмена.md" {
			substitute = item
		}
	}
	subPreview := require(t, a.DeletePreview(NodeRequest{SessionRef: ref, NodeID: substitute.ID, Permanent: true}))
	replacement := filepath.Join(root, "replacement.tmp")
	writeDeleteFixture(t, root, "replacement.tmp", "подменённый")
	if err := os.Rename(replacement, filepath.Join(root, "Подмена.md")); err != nil {
		t.Fatal(err)
	}
	expectCode(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: substitute.ID, OperationID: uuid.NewString(), Permanent: true},
		PlanID:      subPreview.PlanID, AcceptRisk: true}), "DELETE_PLAN_UNAVAILABLE")
	if data, _ := os.ReadFile(filepath.Join(root, "Подмена.md")); string(data) != "подменённый" {
		t.Fatalf("substituted target changed: %q", data)
	}

	// Draft blocks deletion even with an accepted plan.
	writeDeleteFixture(t, root, "ЧерновикЦель.md", "цель")
	page = require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 100}))
	var draftNode vault.Node
	for _, item := range page.Items {
		if item.Name == "ЧерновикЦель.md" {
			draftNode = item
		}
	}
	plan := require(t, a.DeletePreview(NodeRequest{SessionRef: ref, NodeID: draftNode.ID, Permanent: true}))
	draftDoc := require(t, a.ReadFile(FileRequest{ref, draftNode.ID}))
	require(t, a.PutDraft(PutDraftRequest{ref, vault.DraftInput{FileID: draftNode.ID, BaseRevision: draftDoc.Revision, Text: "черновик", EditSeq: 1}}))
	expectCode(t, a.DeleteNode(DeleteNodeRequest{SessionRef: ref,
		DeleteInput: vault.DeleteInput{NodeID: draftNode.ID, OperationID: uuid.NewString(), Permanent: true},
		PlanID:      plan.PlanID, AcceptRisk: true}), "NODE_BUSY")
	if _, err := os.Stat(filepath.Join(root, draftNode.Path)); err != nil {
		t.Fatalf("draft blocked delete touched file: %v", err)
	}
}
