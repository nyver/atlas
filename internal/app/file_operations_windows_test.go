package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

func codeOf[T any](t *testing.T, res Result[T]) string {
	t.Helper()
	if res.OK || res.Error == nil {
		t.Fatalf("expected failure, got %+v", res)
	}
	return res.Error.Code
}

func TestFileOperationBridgeCodes(t *testing.T) {
	root, home := fixture(t), t.TempDir()
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}

	folder := require(t, a.CreateDir(CreateRequest{ref, vault.CreateInput{ParentID: session.RootID, Name: "Операции", OperationID: uuid.NewString()}}))
	note := require(t, a.CreateNote(CreateRequest{ref, vault.CreateInput{ParentID: folder.ID, Name: "Заметка", OperationID: uuid.NewString()}}))
	other := require(t, a.CreateNote(CreateRequest{ref, vault.CreateInput{ParentID: folder.ID, Name: "Другая", OperationID: uuid.NewString()}}))

	preview := require(t, a.DeletePreview(NodeRequest{ref, note.ID}))
	if preview.Total != 1 || preview.Kind != "note" {
		t.Fatalf("preview: %+v", preview)
	}
	if code := codeOf(t, a.RenameNode(RenameNodeRequest{ref, vault.RenameInput{NodeID: note.ID, Name: "../побег", OperationID: uuid.NewString()}})); code != "INVALID_NAME" {
		t.Fatalf("invalid name code: %s", code)
	}
	if code := codeOf(t, a.RenameNode(RenameNodeRequest{ref, vault.RenameInput{NodeID: note.ID, Name: "Другая.md", OperationID: uuid.NewString()}})); code != "TARGET_CONFLICT" {
		t.Fatalf("conflict code: %s", code)
	}
	if code := codeOf(t, a.MoveNode(MoveNodeRequest{ref, vault.MoveInput{NodeID: folder.ID, TargetDirID: folder.ID, OperationID: uuid.NewString()}})); code != "TARGET_CONFLICT" {
		t.Fatalf("self move code: %s", code)
	}
	if code := codeOf(t, a.DeleteNode(DeleteNodeRequest{SessionRef{"чужая-сессия"}, vault.DeleteInput{NodeID: note.ID, OperationID: uuid.NewString()}})); code != "SESSION_CLOSED" {
		t.Fatalf("foreign session code: %s", code)
	}

	doc := require(t, a.ReadFile(FileRequest{ref, note.ID}))
	require(t, a.PutDraft(PutDraftRequest{ref, vault.DraftInput{FileID: note.ID, BaseRevision: doc.Revision, Text: "черновик", EditSeq: 1}}))
	if code := codeOf(t, a.DeletePreview(NodeRequest{ref, note.ID})); code != "NODE_BUSY" {
		t.Fatalf("busy preview code: %s", code)
	}
	if code := codeOf(t, a.DeleteNode(DeleteNodeRequest{ref, vault.DeleteInput{NodeID: note.ID, OperationID: uuid.NewString()}})); code != "NODE_BUSY" {
		t.Fatalf("busy delete code: %s", code)
	}
	if code := codeOf(t, a.RenameNode(RenameNodeRequest{ref, vault.RenameInput{NodeID: note.ID, Name: "Ещё.md", OperationID: uuid.NewString()}})); code != "NODE_BUSY" {
		t.Fatalf("busy rename code: %s", code)
	}
	require(t, a.DiscardBuffer(DiscardRequest{FileRequest{ref, note.ID}, 1}))

	operation := uuid.NewString()
	report := require(t, a.DeleteNode(DeleteNodeRequest{ref, vault.DeleteInput{NodeID: note.ID, OperationID: operation}}))
	if len(report.Removed) != 1 {
		t.Fatalf("delete report: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(note.Path))); !os.IsNotExist(err) {
		t.Fatalf("note still on disk: %v", err)
	}
	if replay := require(t, a.DeleteNode(DeleteNodeRequest{ref, vault.DeleteInput{NodeID: note.ID, OperationID: operation}})); len(replay.Removed) != 0 {
		t.Fatalf("replay deleted twice: %+v", replay)
	}
	if code := codeOf(t, a.DeletePreview(NodeRequest{ref, note.ID})); code != "FILE_MISSING" {
		t.Fatalf("deleted preview code: %s", code)
	}

	filename := filepath.Join(root, filepath.FromSlash(other.Path))
	if err := os.Chmod(filename, 0400); err != nil {
		t.Fatal(err)
	}
	deleteCode := codeOf(t, a.DeleteNode(DeleteNodeRequest{ref, vault.DeleteInput{NodeID: other.ID, OperationID: uuid.NewString()}}))
	if err := os.Chmod(filename, 0600); err != nil {
		t.Fatal(err)
	}
	if deleteCode != "READ_ONLY" {
		t.Fatalf("read-only delete code: %s", deleteCode)
	}
}

func TestRenameRewritesLinksThroughBridge(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{
		"Источник.md": "[[Цель]]\n[md](Цель.md)\n",
		"Цель.md":     "# Цель\n",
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
	waitReady()

	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20}))
	var target, source vault.Node
	for _, item := range page.Items {
		switch item.Name {
		case "Цель.md":
			target = item
		case "Источник.md":
			source = item
		}
	}
	if target.ID == "" || source.ID == "" {
		t.Fatalf("nodes not listed: %+v", page.Items)
	}
	result := require(t, a.RenameNode(RenameNodeRequest{ref, vault.RenameInput{NodeID: target.ID, Name: "Новое.md", OperationID: uuid.NewString()}}))
	if result.Node.Path != "Новое.md" {
		t.Fatalf("rename result: %+v", result.Node)
	}
	if len(result.Links.Updated) != 1 || result.Links.Updated[0] != "Источник.md" || len(result.Links.Skipped) != 0 {
		t.Fatalf("link report: %+v", result.Links)
	}
	doc := require(t, a.ReadFile(FileRequest{ref, source.ID}))
	if !strings.Contains(doc.Text, "[[Новое]]") || !strings.Contains(doc.Text, "[md](Новое.md)") {
		t.Fatalf("source not rewritten: %q", doc.Text)
	}
	waitReady()
}
