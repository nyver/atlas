package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type attachmentDialogs struct {
	*testDialogs
	files []string
}

func (d *attachmentDialogs) ChooseFiles() ([]string, error) { return d.files, nil }

func testPNG(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestAttachmentSettingsBridge(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	initial := require(t, a.AttachmentSettings(ref))
	if initial.Settings.Folder != vault.Attachments || initial.Settings.Template != vault.DefaultAttachmentTemplate ||
		!strings.HasPrefix(initial.Example, vault.Attachments+"/") {
		t.Fatalf("initial attachment settings: %+v", initial)
	}
	preview := require(t, a.PreviewAttachmentSettings(AttachmentSettingsPreviewRequest{
		SessionRef: ref, Folder: "Материалы/Фото", Template: "{note}-{name}-{date}-{id}", SourceName: "снимок.png",
	}))
	if !strings.HasPrefix(preview.Example, "Материалы/Фото/") {
		t.Fatalf("settings preview: %+v", preview)
	}
	if _, err := os.Stat(filepath.Join(root, "Материалы")); !os.IsNotExist(err) {
		t.Fatal("settings preview created a folder")
	}
	updated := require(t, a.SetAttachmentSettings(AttachmentSettingsRequest{
		SessionRef: ref, Folder: "Материалы/Фото", Template: "{note}-{name}-{date}-{id}",
	}))
	if updated.Settings.Folder != "Материалы/Фото" || updated.Settings.Template != "{note}-{name}-{date}-{id}" {
		t.Fatalf("updated settings: %+v", updated)
	}
	expectCode(t, a.SetAttachmentSettings(AttachmentSettingsRequest{
		SessionRef: ref, Folder: "../побег", Template: "{id}",
	}), "INVALID_ATTACHMENT_SETTINGS")
	expectCode(t, a.PreviewAttachmentSettings(AttachmentSettingsPreviewRequest{
		SessionRef: ref, Folder: "ok", Template: "{unknown}",
	}), "INVALID_ATTACHMENT_SETTINGS")
	unchanged := require(t, a.AttachmentSettings(ref))
	if unchanged.Settings.Folder != "Материалы/Фото" || unchanged.Settings.Template != "{note}-{name}-{date}-{id}" {
		t.Fatalf("invalid settings changed profile: %+v", unchanged)
	}
	reset := require(t, a.ResetAttachmentSettings(ref))
	if reset.Settings.Folder != vault.Attachments || reset.Settings.Template != vault.DefaultAttachmentTemplate {
		t.Fatalf("reset settings: %+v", reset)
	}
}

func TestAttachmentImportBridgePickedBytesAndErrors(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	dialog := &attachmentDialogs{testDialogs: &testDialogs{directory: root}}
	a := New(t.Context(), home, dialog, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	note := require(t, a.ReadFile(FileRequest{ref, session.InitialFileID}))
	pngData := testPNG(t)

	source := filepath.Join(t.TempDir(), "Отчёт #1.png")
	if err := os.WriteFile(source, pngData, 0600); err != nil {
		t.Fatal(err)
	}
	dialog.files = []string{source}
	picked := require(t, a.ChooseAttachmentFiles(ref))
	if picked.Cancelled || len(picked.Items) != 1 || picked.Items[0].Name != "Отчёт #1.png" ||
		picked.Items[0].ID == "" || picked.Items[0].ID == source || strings.Contains(picked.Items[0].Name, string(os.PathSeparator)) {
		t.Fatalf("picked files: %+v", picked)
	}
	dialog.files = nil
	if cancelled := require(t, a.ChooseAttachmentFiles(ref)); !cancelled.Cancelled || len(cancelled.Items) != 0 {
		t.Fatalf("cancelled dialog: %+v", cancelled)
	}

	operationID := uuid.NewString()
	plan := require(t, a.PrepareAttachment(AttachmentPrepareRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: operationID, PickedID: picked.Items[0].ID,
	}))
	if plan.Path == "" || plan.Kind != "image" || plan.Link == "" {
		t.Fatalf("prepared plan: %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(root, strings.Split(plan.Path, "/")[0])); !os.IsNotExist(err) {
		t.Fatalf("prepare created destination folder: %v", err)
	}

	expectCode(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: uuid.NewString(),
		PickedID: picked.Items[0].ID, Base64: base64.StdEncoding.EncodeToString(pngData), Confirmed: true,
	}), "INVALID_OPERATION")
	expectCode(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: uuid.NewString(),
		PickedID: picked.Items[0].ID, Confirmed: false,
	}), "INVALID_OPERATION")

	imported := require(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: operationID,
		PickedID: picked.Items[0].ID, ExpectedNoteRevision: note.Revision, Confirmed: true,
	}))
	if imported.Attachment == nil || imported.Attachment.Path != plan.Path || imported.Attachment.Kind != "image" {
		t.Fatalf("picked import: %+v (plan %+v)", imported, plan)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("source was moved or deleted: %v", err)
	}
	// Replay returns the same path without creating a duplicate.
	replayed := require(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: operationID,
		PickedID: picked.Items[0].ID, ExpectedNoteRevision: note.Revision, Confirmed: true,
	}))
	if replayed.Attachment == nil || replayed.Attachment.Path != imported.Attachment.Path {
		t.Fatalf("replayed import: %+v", replayed)
	}
	files, err := os.ReadDir(filepath.Join(root, plan.Folder))
	if err != nil || len(files) != 1 {
		t.Fatalf("duplicate or missing attachment: %v, %v", files, err)
	}

	// Bytes from a DOM paste/drop are imported from base64 and the actual
	// format controls the extension.
	bytesOp := uuid.NewString()
	fromBytes := require(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: bytesOp,
		SourceName: "вставка.png", Base64: base64.StdEncoding.EncodeToString(pngData),
		ExpectedNoteRevision: note.Revision, Confirmed: true,
	}))
	if fromBytes.Attachment == nil || !strings.HasSuffix(fromBytes.Attachment.Path, ".png") ||
		fromBytes.Attachment.Width != 1 {
		t.Fatalf("bytes import: %+v", fromBytes)
	}
	if code := codeOf(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: uuid.NewString(),
		SourceName: "broken.png", Base64: base64.StdEncoding.EncodeToString([]byte("broken")), Confirmed: true,
	})); code != "UNSUPPORTED" {
		t.Fatalf("damaged image code: %s", code)
	}
	if code := codeOf(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: uuid.NewString(),
		SourceName: "file.bin", Base64: "***", Confirmed: true,
	})); code != "INVALID_OPERATION" {
		t.Fatalf("bad base64 code: %s", code)
	}

	// Source substitution after selection is rejected and leaves the vault
	// unchanged.
	before, err := os.ReadDir(filepath.Join(root, plan.Folder))
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other.png")
	if err := os.WriteFile(other, append(append([]byte{}, pngData...), 0), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, source); err != nil {
		t.Fatal(err)
	}
	if code := codeOf(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: uuid.NewString(),
		PickedID: picked.Items[0].ID, Confirmed: true,
	})); code != "FILE_MISSING" {
		t.Fatalf("substituted picked source code: %s", code)
	}
	after, err := os.ReadDir(filepath.Join(root, plan.Folder))
	if err != nil || len(after) != len(before) {
		t.Fatalf("substituted source changed vault: %v, %v", after, err)
	}
	// A picked identifier from another session is rejected even if the new
	// session is opened in the same profile root.
	foreignRoot := fixture(t)
	dialog.testDialogs.directory = foreignRoot
	second := require(t, a.ChooseVault(ChooseRequest{})).Session
	if _, err := os.Stat(filepath.Join(foreignRoot, "00 Главная.md")); err != nil {
		t.Fatal(err)
	}
	expectCode(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.FileID, OperationID: uuid.NewString(),
		PickedID: picked.Items[0].ID, Confirmed: true,
	}), "SESSION_CLOSED")
	expectCode(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: SessionRef{second.SessionID}, FromID: second.InitialFileID, OperationID: uuid.NewString(),
		PickedID: picked.Items[0].ID, Confirmed: true,
	}), "FILE_MISSING")
}

func waitIndexReadyForTest(t *testing.T, a *App, ref SessionRef) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		status := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
		if !status.Running {
			if !status.Available || status.Code != "" {
				t.Fatalf("index failed: %+v", status)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("index did not become ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func findNode(t *testing.T, a *App, ref SessionRef, dirID, name string) vault.Node {
	t.Helper()
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: dirID, Limit: 100}))
	for _, node := range page.Items {
		if node.Name == name {
			return node
		}
	}
	t.Fatalf("node %q missing", name)
	return vault.Node{}
}

func TestAttachmentLinksRenameMoveUndoAndLargeCopy(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	if err := os.MkdirAll(filepath.Join(root, "Вложения"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "Архив"), 0700); err != nil {
		t.Fatal(err)
	}
	writeGitFixture(t, root, "Заметка.md", strings.Join([]string{
		"# Заметка",
		"",
		"[Документ](Вложения/docx%20файл.docx)",
		"![План](Вложения/План%20%281%29.png)",
		"",
	}, "\n"))
	if err := os.WriteFile(filepath.Join(root, "Вложения", "docx файл.docx"), []byte("docx-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	pngData := testPNG(t)
	if err := os.WriteFile(filepath.Join(root, "Вложения", "План (1).png"), pngData, 0600); err != nil {
		t.Fatal(err)
	}
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	waitIndexReadyForTest(t, a, ref)
	folder := findNode(t, a, ref, session.RootID, "Вложения")
	docx := findNode(t, a, ref, folder.ID, "docx файл.docx")
	previewMove := require(t, a.MovePreview(MovePreviewRequest{ref, vault.MovePreviewInput{NodeID: folder.ID, TargetDirID: findNode(t, a, ref, session.RootID, "Архив").ID}}))
	if previewMove.LinkCount != 2 {
		t.Fatalf("move preview did not count attachment links: %+v", previewMove)
	}

	renamed := require(t, a.RenameNode(RenameNodeRequest{ref, vault.RenameInput{NodeID: docx.ID, Name: "новый.docx", OperationID: uuid.NewString()}}))
	if len(renamed.Links.Updated) != 1 || renamed.Links.Updated[0] != "Заметка.md" {
		t.Fatalf("rename link report: %+v", renamed.Links)
	}
	notePath := filepath.Join(root, "Заметка.md")
	if data, err := os.ReadFile(notePath); err != nil ||
		!strings.Contains(string(data), "[Документ](Вложения/новый.docx)") ||
		!strings.Contains(string(data), "![План](Вложения/План%20%281%29.png)") {
		t.Fatalf("renamed attachment links or labels changed: %q, %v", data, err)
	}
	waitIndexReadyForTest(t, a, ref)

	notes := findNode(t, a, ref, session.RootID, "Заметка.md")
	// Undo rename brings back the original target and keeps labels.
	journal := require(t, a.OperationsJournal(ref))
	if len(journal) == 0 {
		t.Fatal("rename journal missing")
	}
	undoneRename := require(t, a.UndoOperation(UndoOperationRequest{ref, vault.UndoInput{EntryID: journal[0].ID}}))
	if len(undoneRename.Links.Updated) != 1 || undoneRename.Links.Updated[0] != "Заметка.md" {
		t.Fatalf("undo rename links: %+v", undoneRename)
	}
	if data, _ := os.ReadFile(notePath); !strings.Contains(string(data), "[Документ](Вложения/docx%20файл.docx)") {
		t.Fatalf("undo rename did not restore link: %q", data)
	}
	_ = notes
	waitIndexReadyForTest(t, a, ref)

	// Copy of an attachment larger than MaxText is allowed and reversible.
	big := bytes.Repeat([]byte("x"), vault.MaxText+1)
	if err := os.WriteFile(filepath.Join(root, "большой.bin"), big, 0600); err != nil {
		t.Fatal(err)
	}
	bigNode := findNode(t, a, ref, session.RootID, "большой.bin")
	copied := require(t, a.DuplicateNode(DuplicateNodeRequest{ref, vault.DuplicateInput{NodeID: bigNode.ID, OperationID: uuid.NewString()}}))
	if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(copied.Node.Path))); err != nil || info.Size() != int64(len(big)) {
		t.Fatalf("large attachment copy missing: %v", err)
	}
	journal = require(t, a.OperationsJournal(ref))
	if journal[0].Kind != "copy" || journal[0].NewPath != copied.Node.Path {
		t.Fatalf("copy journal entry: %+v", journal[0])
	}
	require(t, a.UndoOperation(UndoOperationRequest{ref, vault.UndoInput{EntryID: journal[0].ID}}))
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(copied.Node.Path))); !os.IsNotExist(err) {
		t.Fatalf("copied attachment remained after undo: %v", err)
	}
	if info, err := os.Stat(filepath.Join(root, "большой.bin")); err != nil || info.Size() != int64(len(big)) {
		t.Fatalf("original large attachment changed: %v", err)
	}

	// Moving the attachment folder updates both links with their labels.
	archive := findNode(t, a, ref, session.RootID, "Архив")
	moved := require(t, a.MoveNode(MoveNodeRequest{ref, vault.MoveInput{NodeID: folder.ID, TargetDirID: archive.ID, OperationID: uuid.NewString()}}))
	if len(moved.Links.Updated) != 1 || moved.Links.Updated[0] != "Заметка.md" {
		t.Fatalf("folder move link report: %+v", moved.Links)
	}
	if data, _ := os.ReadFile(notePath); !strings.Contains(string(data), "[Документ](Архив/Вложения/docx%20файл.docx)") ||
		!strings.Contains(string(data), "![План](Архив/Вложения/План%20%281%29.png)") {
		t.Fatalf("folder move links: %q", data)
	}
	waitIndexReadyForTest(t, a, ref)
	journal = require(t, a.OperationsJournal(ref))
	require(t, a.UndoOperation(UndoOperationRequest{ref, vault.UndoInput{EntryID: journal[0].ID}}))
	if data, _ := os.ReadFile(notePath); !strings.Contains(string(data), "[Документ](Вложения/docx%20файл.docx)") ||
		!strings.Contains(string(data), "![План](Вложения/План%20%281%29.png)") {
		t.Fatalf("undo folder move links: %q", data)
	}
}

func TestAttachmentImportIndexNotifyAndAutoCommitModes(t *testing.T) {
	root := t.TempDir()
	writeGitFixture(t, root, "note.md", "initial\n")
	a, opened, job := openGit(t, root, false)
	ref := SessionRef{opened.SessionID}
	require(t, a.InitRepository(GitInitRequest{job(), root, "main"}))
	gitIdentity(t, root)
	testGit(t, root, "add", "--", "note.md")
	testGit(t, root, "commit", "-m", "initial")
	require(t, a.SetGitAutoCommit(GitAutoCommitRequest{job(), true, false, "{file} - {date}"}))
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: opened.RootID, Limit: 30}))
	var note vault.Node
	for _, node := range page.Items {
		if node.Path == "note.md" {
			note = node
		}
	}
	if note.ID == "" {
		t.Fatal("note missing")
	}
	pngData := testPNG(t)
	beforeHead := testGit(t, root, "rev-parse", "HEAD")
	manualID := uuid.NewString()
	imported := require(t, a.ImportAttachment(AttachmentImportRequest{
		SessionRef: ref, FromID: note.ID, OperationID: manualID,
		SourceName: "manual.png", Base64: base64.StdEncoding.EncodeToString(pngData), Confirmed: true,
	}))
	if imported.Attachment == nil {
		t.Fatal("manual import failed")
	}
	if head := testGit(t, root, "rev-parse", "HEAD"); head != beforeHead {
		t.Fatal("manual auto-commit mode committed an attachment without a save")
	}
	if op := require(t, a.GetOperation(OperationRequest{SessionRef: ref, OperationID: manualID})); op.Receipt == nil ||
		op.Receipt.AutoCommit != nil {
		t.Fatalf("manual import unexpectedly scheduled auto-commit: %+v", op)
	}

	// In AutoCommitAll mode a confirmed attachment import is committed once.
	allRoot := t.TempDir()
	writeGitFixture(t, allRoot, "note.md", "initial\n")
	allApp, allOpened, _, events := openAllAutoCommit(t, allRoot, false, nil)
	allRef := SessionRef{allOpened.SessionID}
	testGit(t, allRoot, "add", "--", "note.md")
	testGit(t, allRoot, "commit", "-m", "initial")
	allPage := require(t, allApp.ListDir(ListRequest{SessionRef: allRef, DirID: allOpened.RootID, Limit: 30}))
	var allNote vault.Node
	for _, node := range allPage.Items {
		if node.Path == "note.md" {
			allNote = node
		}
	}
	if allNote.ID == "" {
		t.Fatal("auto-commit note missing")
	}
	compat := require(t, allApp.ImportImage(ImportRequest{SessionRef: allRef, FromID: allNote.ID,
		Base64: base64.StdEncoding.EncodeToString(pngData), Confirmed: true}))
	if compat.Attachment == nil {
		t.Fatal("compat import failed")
	}
	select {
	case event := <-events:
		if event.Outcome.Status != "committed" || event.Path != compat.Attachment.Path {
			t.Fatalf("unexpected auto-commit event: %+v", event)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("AutoCommitAll did not commit the imported attachment")
	}
	if !gitTreeHas(t, allRoot, compat.Attachment.Path) {
		t.Fatal("imported attachment was not committed")
	}
}
