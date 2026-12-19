package vault

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode/utf16"

	"atlas/internal/platform"
	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

func putTree(t *testing.T, w *Workspace, files map[string]string) {
	t.Helper()
	for name, content := range files {
		filename := filepath.Join(w.RootPath, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
			t.Fatal(err)
		}
		putFile(t, filename, content)
		if _, err := w.lookup(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeletePreviewCountsAndBusy(t *testing.T) {
	w, _ := workspace(t, "корень")
	putTree(t, w, map[string]string{
		"Папка/a.md":     "заметка",
		"Папка/sub/b.md": "вложено",
		"Папка/pic.png":  "картинка",
	})
	folder, err := w.lookup("Папка")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := w.DeletePreview(folder.ID)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Total != 5 || preview.Counts["directory"] != 2 || preview.Counts["note"] != 2 || preview.Counts["image"] != 1 {
		t.Fatalf("wrong preview: %+v", preview)
	}
	if len(preview.Busy) != 0 {
		t.Fatalf("unexpected busy: %+v", preview.Busy)
	}
	note, err := w.lookup("Папка/a.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := readNote(t, w, note)
	if err := w.PutDraft(DraftInput{note.ID, doc.Revision, "черновик", 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.DeletePreview(note.ID); !errors.Is(err, ErrBusy) {
		t.Fatalf("draft file preview: %v", err)
	}
	preview, err = w.DeletePreview(folder.ID)
	if err != nil || len(preview.Busy) != 1 || preview.Busy[0].Path != "Папка/a.md" || preview.Busy[0].DraftID == "" {
		t.Fatalf("folder busy list: %+v, %v", preview, err)
	}
	if _, err := w.Delete(t.Context(), DeleteInput{folder.ID, uuid.NewString(), false}); !errors.Is(err, ErrBusy) {
		t.Fatalf("delete with draft: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Папка", "a.md")); err != nil {
		t.Fatalf("busy delete touched disk: %v", err)
	}
	if err := w.DiscardBuffer(note.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := w.DeletePreview(note.ID); err != nil {
		t.Fatalf("preview after discard: %v", err)
	}
}

func TestDeleteFileFolderAndReplay(t *testing.T) {
	w, note := workspace(t, "данные")
	operation := uuid.NewString()
	report, err := w.Delete(t.Context(), DeleteInput{note.ID, operation, true})
	if err != nil || !slices.Equal(report.Removed, []string{note.Path}) {
		t.Fatalf("file delete: %+v, %v", report, err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, note.Path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file still on disk: %v", err)
	}
	if _, err := w.node(note.ID); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("deleted node still registered: %v", err)
	}
	replay, err := w.Delete(t.Context(), DeleteInput{note.ID, operation, true})
	if err != nil || len(replay.Removed) != 0 {
		t.Fatalf("replay deleted twice: %+v, %v", replay, err)
	}

	putTree(t, w, map[string]string{"Дерево/a.md": "a", "Дерево/sub/b.md": "b"})
	folder, err := w.lookup("Дерево")
	if err != nil {
		t.Fatal(err)
	}
	child, err := w.lookup("Дерево/sub/b.md")
	if err != nil {
		t.Fatal(err)
	}
	report, err = w.Delete(t.Context(), DeleteInput{folder.ID, uuid.NewString(), true})
	if err != nil || len(report.Removed) != 4 {
		t.Fatalf("folder delete: %+v, %v", report, err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Дерево")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder still on disk: %v", err)
	}
	if _, err := w.node(child.ID); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("descendant still registered: %v", err)
	}
	if _, err := w.Delete(t.Context(), DeleteInput{uuid.NewString(), uuid.NewString(), true}); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("foreign id accepted: %v", err)
	}
}

func TestDeleteStaleAndPartial(t *testing.T) {
	w, _ := workspace(t, "корень")
	putTree(t, w, map[string]string{"Дерево/a.md": "a", "Дерево/b.md": "b"})
	folder, err := w.lookup("Дерево")
	if err != nil {
		t.Fatal(err)
	}
	// Substitute the folder with a different object under the same name.
	if err := os.Rename(filepath.Join(w.RootPath, "Дерево"), filepath.Join(w.RootPath, "Старое")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(w.RootPath, "Дерево"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Delete(t.Context(), DeleteInput{folder.ID, uuid.NewString(), true}); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("substituted folder accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Старое", "a.md")); err != nil {
		t.Fatalf("substitution lost data: %v", err)
	}

	// A locked file causes a partial removal with a remainder report.
	putTree(t, w, map[string]string{"Частичное/free.md": "free", "Частичное/locked.md": "locked"})
	partial, err := w.lookup("Частичное")
	if err != nil {
		t.Fatal(err)
	}
	ptr, err := windows.UTF16PtrFromString(filepath.Join(w.RootPath, "Частичное", "locked.md"))
	if err != nil {
		t.Fatal(err)
	}
	lock, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	report, err := w.Delete(t.Context(), DeleteInput{partial.ID, uuid.NewString(), true})
	if closeErr := windows.CloseHandle(lock); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err == nil {
		t.Fatal("locked file removed")
	}
	if !slices.Contains(report.Remaining, "Частичное/locked.md") {
		t.Fatalf("remainder missing locked file: %+v", report)
	}
	if _, err := w.Delete(t.Context(), DeleteInput{partial.ID, uuid.NewString(), true}); err != nil {
		t.Fatalf("retry after unlock: %v", err)
	}
}

func TestRenameAndMove(t *testing.T) {
	w, note := workspace(t, "данные")
	putTree(t, w, map[string]string{"other.md": "занято", "Цель/other.md": "тоже занято", "Цель/под/глубже.md": "глубже"})
	target, err := w.lookup("Цель")
	if err != nil {
		t.Fatal(err)
	}
	operation := uuid.NewString()
	result, err := w.Rename(t.Context(), RenameInput{note.ID, "Новое.md", operation})
	if err != nil || result.Node.Path != "Новое.md" || result.Node.ID == note.ID {
		t.Fatalf("rename: %+v, %v", result, err)
	}
	if readDisk(t, w, result.Node) != "данные" {
		t.Fatal("rename lost content")
	}
	if _, err := w.node(note.ID); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("old id still active: %v", err)
	}
	replay, err := w.Rename(t.Context(), RenameInput{note.ID, "Новое.md", operation})
	if err != nil || replay.Node.ID != result.Node.ID {
		t.Fatalf("rename replay: %+v, %v", replay, err)
	}
	for _, name := range []string{"../побег", ".git", "CON", "bad/name", ""} {
		if _, err := w.Rename(t.Context(), RenameInput{result.Node.ID, name, uuid.NewString()}); !errors.Is(err, ErrName) {
			t.Fatalf("invalid name %q accepted: %v", name, err)
		}
	}
	if _, err := w.Rename(t.Context(), RenameInput{result.Node.ID, "other.md", uuid.NewString()}); !errors.Is(err, ErrTarget) {
		t.Fatalf("occupied name accepted: %v", err)
	}
	if _, err := w.Rename(t.Context(), RenameInput{result.Node.ID, "Новое.md", uuid.NewString()}); !errors.Is(err, ErrTarget) {
		t.Fatalf("same name accepted: %v", err)
	}

	moved, err := w.Move(t.Context(), MoveInput{result.Node.ID, target.ID, uuid.NewString()})
	if err != nil || moved.Node.Path != "Цель/Новое.md" {
		t.Fatalf("move: %+v, %v", moved, err)
	}
	if readDisk(t, w, moved.Node) != "данные" {
		t.Fatal("move lost content")
	}
	if _, err := w.Move(t.Context(), MoveInput{moved.Node.ID, target.ID, uuid.NewString()}); !errors.Is(err, ErrTarget) {
		t.Fatalf("occupied move accepted: %v", err)
	}
	sub, err := w.lookup("Цель/под")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Move(t.Context(), MoveInput{target.ID, sub.ID, uuid.NewString()}); !errors.Is(err, ErrTarget) {
		t.Fatalf("move into own subtree accepted: %v", err)
	}
	if _, err := w.Move(t.Context(), MoveInput{target.ID, target.ID, uuid.NewString()}); !errors.Is(err, ErrTarget) {
		t.Fatalf("move into self accepted: %v", err)
	}
	if _, err := w.Move(t.Context(), MoveInput{moved.Node.ID, uuid.NewString(), uuid.NewString()}); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("foreign target accepted: %v", err)
	}

	// Draft protection and read-only refusal.
	doc := readNote(t, w, moved.Node)
	if err := w.PutDraft(DraftInput{moved.Node.ID, doc.Revision, "черновик", 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Rename(t.Context(), RenameInput{moved.Node.ID, "Ещё.md", uuid.NewString()}); !errors.Is(err, ErrBusy) {
		t.Fatalf("rename with draft: %v", err)
	}
	if err := w.DiscardBuffer(moved.Node.ID, 1); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(w.RootPath, filepath.FromSlash(moved.Node.Path))
	if err := os.Chmod(filename, 0400); err != nil {
		t.Fatal(err)
	}
	_, renameErr := w.Rename(t.Context(), RenameInput{moved.Node.ID, "Ещё.md", uuid.NewString()})
	if err := os.Chmod(filename, 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(renameErr, ErrReadOnly) {
		t.Fatalf("read-only rename: %v", renameErr)
	}
}

func TestOperationsRejectReparseAndReadOnlyTree(t *testing.T) {
	w, _ := workspace(t, "корень")
	outside := t.TempDir()
	putFile(t, filepath.Join(outside, "victim.md"), "внешний")
	putTree(t, w, map[string]string{"Папка/a.md": "a"})
	folder, err := w.lookup("Папка")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(w.RootPath, "Папка")); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(w.RootPath, "Папка"), outside)
	if _, err := w.DeletePreview(folder.ID); err == nil {
		t.Fatal("junction preview accepted")
	}
	if _, err := w.Delete(t.Context(), DeleteInput{folder.ID, uuid.NewString(), false}); err == nil {
		t.Fatal("junction delete accepted")
	}
	if _, err := w.Rename(t.Context(), RenameInput{folder.ID, "Другое", uuid.NewString()}); err == nil {
		t.Fatal("junction rename accepted")
	}
	if data, err := os.ReadFile(filepath.Join(outside, "victim.md")); err != nil || string(data) != "внешний" {
		t.Fatalf("outside object touched: %q, %v", data, err)
	}

	putTree(t, w, map[string]string{"Защита/a.md": "a", "Защита/ro.md": "ro"})
	protected, err := w.lookup("Защита")
	if err != nil {
		t.Fatal(err)
	}
	roFile := filepath.Join(w.RootPath, "Защита", "ro.md")
	if err := os.Chmod(roFile, 0400); err != nil {
		t.Fatal(err)
	}
	_, deleteErr := w.Delete(t.Context(), DeleteInput{protected.ID, uuid.NewString(), false})
	if err := os.Chmod(roFile, 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(deleteErr, ErrReadOnly) {
		t.Fatalf("read-only tree delete: %v", deleteErr)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Защита", "a.md")); err != nil {
		t.Fatalf("read-only refusal removed siblings: %v", err)
	}
}

func incomingFor(raw string, links ...IncomingLink) func(string) ([]IncomingLink, error) {
	return func(string) ([]IncomingLink, error) { return links, nil }
}

func TestRewriteLinksOnRenameAndMove(t *testing.T) {
	raw := "\ufeff[текст](Цель.md)\r\n[[Цель]]\r\n![[Цель.md]]\r\n[[Цель#Заголовок]]\r\n"
	w, _ := workspaceFile(t, "Источник.md", raw)
	putTree(t, w, map[string]string{"Цель.md": "# Цель\n"})
	source, err := w.lookup("Источник.md")
	if err != nil {
		t.Fatal(err)
	}
	target, err := w.lookup("Цель.md")
	if err != nil {
		t.Fatal(err)
	}
	w.Incoming = incomingFor(raw,
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель.md", Relation: "markdown", Line: 1},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель", Wiki: true, Relation: "wiki", Line: 2},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель.md", Wiki: true, Relation: "embed", Line: 3},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель#Заголовок", Wiki: true, Relation: "wiki", Line: 4},
	)
	result, err := w.Rename(t.Context(), RenameInput{target.ID, "Новое.md", uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	want := "\ufeff[текст](Новое.md)\r\n[[Новое]]\r\n![[Новое.md]]\r\n[[Новое#Заголовок]]\r\n"
	if got := readDisk(t, w, source); got != want {
		t.Fatalf("rewrite = %q, want %q", got, want)
	}
	if !slices.Equal(result.Links.Updated, []string{"Источник.md"}) || len(result.Links.Skipped) != 0 {
		t.Fatalf("link report: %+v", result.Links)
	}

	// Moving the target again updates path-style links; basename wiki stays.
	putTree(t, w, map[string]string{"Архив/placeholder.md": ""})
	archive, err := w.lookup("Архив")
	if err != nil {
		t.Fatal(err)
	}
	current := readDisk(t, w, source)
	w.Incoming = incomingFor(current,
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(current)), Raw: "Новое.md", Relation: "markdown", Line: 1},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(current)), Raw: "Новое", Wiki: true, Relation: "wiki", Line: 2},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(current)), Raw: "Новое.md", Wiki: true, Relation: "embed", Line: 3},
	)
	moved, err := w.Move(t.Context(), MoveInput{result.Node.ID, archive.ID, uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	want = "\ufeff[текст](Архив/Новое.md)\r\n[[Новое]]\r\n![[Архив/Новое.md]]\r\n[[Новое#Заголовок]]\r\n"
	if got := readDisk(t, w, source); got != want {
		t.Fatalf("move rewrite = %q, want %q", got, want)
	}
	if moved.Node.Path != "Архив/Новое.md" {
		t.Fatalf("move path: %+v", moved.Node)
	}
}

func TestRewriteEmbedAndRelativePaths(t *testing.T) {
	raw := "![картинка](../pic.png)\r\n[заметка](Цель.md)\r\n"
	w, _ := workspace(t, "корень")
	putTree(t, w, map[string]string{"Под/Источник.md": raw, "pic.png": "png", "Под/Цель.md": "# Цель\n"})
	source, err := w.lookup("Под/Источник.md")
	if err != nil {
		t.Fatal(err)
	}
	image, err := w.lookup("pic.png")
	if err != nil {
		t.Fatal(err)
	}
	w.Incoming = func(old string) ([]IncomingLink, error) {
		if old == "pic.png" {
			return []IncomingLink{{SourcePath: "Под/Источник.md", Revision: revision([]byte(raw)), Raw: "../pic.png", Relation: "embed", Line: 1}}, nil
		}
		return nil, nil
	}
	if _, err := w.Rename(t.Context(), RenameInput{image.ID, "logo.png", uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	if got := readDisk(t, w, source); got != "![картинка](../logo.png)\r\n[заметка](Цель.md)\r\n" {
		t.Fatalf("embed rewrite = %q", got)
	}

	note, err := w.lookup("Под/Цель.md")
	if err != nil {
		t.Fatal(err)
	}
	current := readDisk(t, w, source)
	w.Incoming = func(old string) ([]IncomingLink, error) {
		if old == "Под/Цель.md" {
			return []IncomingLink{{SourcePath: "Под/Источник.md", Revision: revision([]byte(current)), Raw: "Цель.md", Relation: "markdown", Line: 2}}, nil
		}
		return nil, nil
	}
	putTree(t, w, map[string]string{"Архив/placeholder.md": ""})
	archive, err := w.lookup("Архив")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Move(t.Context(), MoveInput{note.ID, archive.ID, uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	if got := readDisk(t, w, source); got != "![картинка](../logo.png)\r\n[заметка](../Архив/Цель.md)\r\n" {
		t.Fatalf("relative rewrite = %q", got)
	}
}

func TestRewriteKeepsEscapingStyle(t *testing.T) {
	raw := "[смешанный](Цель%20файл.md)\n[полный](%D0%A6%D0%B5%D0%BB%D1%8C%20%D1%84%D0%B0%D0%B9%D0%BB.md)\n"
	w, _ := workspaceFile(t, "Источник.md", raw)
	putTree(t, w, map[string]string{"Цель файл.md": "# Цель\n"})
	source := mustLookup(t, w, "Источник.md")
	target := mustLookup(t, w, "Цель файл.md")
	w.Incoming = incomingFor(raw,
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель%20файл.md", Relation: "markdown", Line: 1},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "%D0%A6%D0%B5%D0%BB%D1%8C%20%D1%84%D0%B0%D0%B9%D0%BB.md", Relation: "markdown", Line: 2},
	)
	if _, err := w.Rename(t.Context(), RenameInput{target.ID, "Новое имя.md", uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	want := "[смешанный](Новое%20имя.md)\n[полный](%D0%9D%D0%BE%D0%B2%D0%BE%D0%B5%20%D0%B8%D0%BC%D1%8F.md)\n"
	if got := readDisk(t, w, source); got != want {
		t.Fatalf("escaping style = %q, want %q", got, want)
	}
}

func TestRewriteSkipsAndLimit(t *testing.T) {
	raw := "[текст](Цель.md)\n"
	w, _ := workspaceFile(t, "Источник.md", raw)
	putTree(t, w, map[string]string{"Цель.md": "# Цель\n"})
	target, err := w.lookup("Цель.md")
	if err != nil {
		t.Fatal(err)
	}
	source, err := w.lookup("Источник.md")
	if err != nil {
		t.Fatal(err)
	}

	// Revision conflict.
	w.Incoming = incomingFor(raw, IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte("другое")), Raw: "Цель.md", Relation: "markdown", Line: 1})
	result, err := w.Rename(t.Context(), RenameInput{target.ID, "Новое.md", uuid.NewString()})
	if err != nil || len(result.Links.Updated) != 0 || len(result.Links.Skipped) != 1 || result.Links.Skipped[0].Reason != "conflict" {
		t.Fatalf("conflict skip: %+v, %v", result.Links, err)
	}
	if readDisk(t, w, source) != raw {
		t.Fatal("conflicting source rewritten")
	}

	// Read-only source.
	target, err = w.lookup("Новое.md")
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(w.RootPath, "Источник.md")
	if err := os.Chmod(filename, 0400); err != nil {
		t.Fatal(err)
	}
	w.Incoming = incomingFor(raw, IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Новое.md", Relation: "markdown", Line: 1})
	result, err = w.Rename(t.Context(), RenameInput{target.ID, "Ещё.md", uuid.NewString()})
	if err := os.Chmod(filename, 0600); err != nil {
		t.Fatal(err)
	}
	if err != nil || len(result.Links.Skipped) != 1 || result.Links.Skipped[0].Reason != "read_only" {
		t.Fatalf("read-only skip: %+v, %v", result.Links, err)
	}

	// Draft source.
	target, err = w.lookup("Ещё.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := readNote(t, w, source)
	if err := w.PutDraft(DraftInput{source.ID, doc.Revision, "черновик", 1}); err != nil {
		t.Fatal(err)
	}
	w.Incoming = incomingFor(raw, IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Ещё.md", Relation: "markdown", Line: 1})
	result, err = w.Rename(t.Context(), RenameInput{target.ID, "Финал.md", uuid.NewString()})
	if err != nil || len(result.Links.Skipped) != 1 || result.Links.Skipped[0].Reason != "busy" {
		t.Fatalf("draft skip: %+v, %v", result.Links, err)
	}
	if err := w.DiscardBuffer(source.ID, 1); err != nil {
		t.Fatal(err)
	}

	// Every one of 201 distinct sources is processed without a source cap.
	target, err = w.lookup("Финал.md")
	if err != nil {
		t.Fatal(err)
	}
	links := make([]IncomingLink, 0, 201)
	sources := map[string]string{}
	for i := 0; i < 201; i++ {
		name := fmt.Sprintf("s%03d.md", i)
		content := "[x](Финал.md)\n"
		sources[name] = content
		links = append(links, IncomingLink{SourcePath: name,
			Revision: revision([]byte(content)), Raw: "Финал.md", Relation: "markdown", Line: 1})
	}
	putTree(t, w, sources)
	w.Incoming = func(string) ([]IncomingLink, error) { return links, nil }
	result, err = w.Rename(t.Context(), RenameInput{target.ID, "Итог.md", uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Links.Skipped) != 0 || len(result.Links.Updated) != 201 {
		t.Fatalf("source cap report: %d updated, %d skipped %+v", len(result.Links.Updated), len(result.Links.Skipped), result.Links.Skipped)
	}
	if got := readDisk(t, w, mustLookup(t, w, "s200.md")); got != "[x](Итог.md)\n" {
		t.Fatalf("last source rewrite = %q", got)
	}
}

func TestMoveFolderRewritesNestedLinks(t *testing.T) {
	w, _ := workspace(t, "корень")
	putTree(t, w, map[string]string{
		"Папка/Вложенная.md":   "# Вложенная\n",
		"Папка/Вторая.md":      "[x](Вложенная.md)\n[[Вложенная]]\n",
		"Внешняя.md":           "[y](Папка/Вложенная.md)\n![[Папка/Вложенная.md]]\n",
		"Архив/placeholder.md": "",
	})
	folder, err := w.lookup("Папка")
	if err != nil {
		t.Fatal(err)
	}
	archive, err := w.lookup("Архив")
	if err != nil {
		t.Fatal(err)
	}
	external := "Внешняя.md"
	externalRaw := readDisk(t, w, mustLookup(t, w, external))
	internal := "Папка/Вторая.md"
	internalRaw := readDisk(t, w, mustLookup(t, w, internal))
	w.Incoming = func(old string) ([]IncomingLink, error) {
		if old == "Папка/Вложенная.md" {
			return []IncomingLink{
				{SourcePath: external, Revision: revision([]byte(externalRaw)), Raw: "Папка/Вложенная.md", Relation: "markdown", Line: 1},
				{SourcePath: external, Revision: revision([]byte(externalRaw)), Raw: "Папка/Вложенная.md", Wiki: true, Relation: "embed", Line: 2},
				{SourcePath: internal, Revision: revision([]byte(internalRaw)), Raw: "Вложенная.md", Relation: "markdown", Line: 1},
				{SourcePath: internal, Revision: revision([]byte(internalRaw)), Raw: "Вложенная", Wiki: true, Relation: "wiki", Line: 2},
			}, nil
		}
		return nil, nil
	}
	result, err := w.Move(t.Context(), MoveInput{folder.ID, archive.ID, uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	if result.Node.Path != "Архив/Папка" {
		t.Fatalf("folder move: %+v", result.Node)
	}
	if got := readDisk(t, w, mustLookup(t, w, external)); got != "[y](Архив/Папка/Вложенная.md)\n![[Архив/Папка/Вложенная.md]]\n" {
		t.Fatalf("external rewrite = %q", got)
	}
	// Internal relative links keep their form: both files moved together.
	if got := readDisk(t, w, mustLookup(t, w, "Архив/Папка/Вторая.md")); got != internalRaw {
		t.Fatalf("internal rewrite = %q, want unchanged %q", got, internalRaw)
	}
	if !slices.Equal(result.Links.Updated, []string{external}) {
		t.Fatalf("folder link report: %+v", result.Links)
	}
}

func mustLookup(t *testing.T, w *Workspace, relative string) Node {
	t.Helper()
	node, err := w.lookup(relative)
	if err != nil {
		t.Fatal(err)
	}
	return node
}

func junction(t *testing.T, name, target string) {
	t.Helper()
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(name) })
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(ptr, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	substitute := utf16.Encode([]rune(`\??\` + target))
	printed := utf16.Encode([]rune(target))
	data := make([]byte, 16+2*(len(substitute)+len(printed)+2))
	binary.LittleEndian.PutUint32(data, windows.IO_REPARSE_TAG_MOUNT_POINT)
	binary.LittleEndian.PutUint16(data[4:], uint16(len(data)-8))
	binary.LittleEndian.PutUint16(data[10:], uint16(2*len(substitute)))
	binary.LittleEndian.PutUint16(data[12:], uint16(2*(len(substitute)+1)))
	binary.LittleEndian.PutUint16(data[14:], uint16(2*len(printed)))
	for i, unit := range append(append(substitute, 0), printed...) {
		binary.LittleEndian.PutUint16(data[16+i*2:], unit)
	}
	var returned uint32
	if err := windows.DeviceIoControl(handle, windows.FSCTL_SET_REPARSE_POINT, &data[0], uint32(len(data)), nil, 0, &returned, nil); err != nil {
		t.Fatal(err)
	}
}

func TestCopyAndDuplicate(t *testing.T) {
	w, _ := workspace(t, "корень")
	putTree(t, w, map[string]string{
		"Дерево/a.md":     "a",
		"Дерево/sub/b.md": "b",
		"Цель/other.md":   "other",
	})
	folder := mustLookup(t, w, "Дерево")
	target := mustLookup(t, w, "Цель")
	copied, err := w.Copy(t.Context(), CopyInput{folder.ID, target.ID, uuid.NewString()})
	if err != nil || copied.Node.Path != "Цель/Дерево" {
		t.Fatalf("folder copy: %+v, %v", copied, err)
	}
	if data, err := os.ReadFile(filepath.Join(w.RootPath, "Цель", "Дерево", "sub", "b.md")); err != nil || string(data) != "b" {
		t.Fatalf("copied nested file = %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(w.RootPath, "Дерево", "a.md")); err != nil || string(data) != "a" {
		t.Fatalf("source changed after copy = %q, %v", data, err)
	}
	if _, err := w.Copy(t.Context(), CopyInput{folder.ID, target.ID, uuid.NewString()}); !errors.Is(err, ErrTarget) {
		t.Fatalf("occupied copy target accepted: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(w.RootPath, "Цель", "Дерево", "a.md")); err != nil || string(data) != "a" {
		t.Fatalf("conflict overwrote copy: %q, %v", data, err)
	}
	sub := mustLookup(t, w, "Дерево/sub")
	if _, err := w.Copy(t.Context(), CopyInput{folder.ID, sub.ID, uuid.NewString()}); !errors.Is(err, ErrTarget) {
		t.Fatalf("copy into own subtree accepted: %v", err)
	}

	file := mustLookup(t, w, "Дерево/a.md")
	first, err := w.Duplicate(t.Context(), DuplicateInput{file.ID, uuid.NewString()})
	if err != nil || first.Node.Path != "Дерево/a (копия).md" {
		t.Fatalf("first duplicate: %+v, %v", first, err)
	}
	second, err := w.Duplicate(t.Context(), DuplicateInput{file.ID, uuid.NewString()})
	if err != nil || second.Node.Path != "Дерево/a (копия 2).md" {
		t.Fatalf("second duplicate: %+v, %v", second, err)
	}
	if data, err := os.ReadFile(filepath.Join(w.RootPath, "Дерево", "a (копия 2).md")); err != nil || string(data) != "a" {
		t.Fatalf("duplicate content = %q, %v", data, err)
	}
	fileCopy, err := w.Copy(t.Context(), CopyInput{file.ID, target.ID, uuid.NewString()})
	if err != nil || fileCopy.Node.Path != "Цель/a.md" {
		t.Fatalf("file copy: %+v, %v", fileCopy, err)
	}

	doc := readNote(t, w, file)
	if err := w.PutDraft(DraftInput{file.ID, doc.Revision, "черновик", 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Duplicate(t.Context(), DuplicateInput{file.ID, uuid.NewString()}); !errors.Is(err, ErrBusy) {
		t.Fatalf("duplicate with draft: %v", err)
	}
	if err := w.DiscardBuffer(file.ID, 1); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(w.RootPath, filepath.FromSlash(file.Path))
	if err := os.Chmod(filename, 0400); err != nil {
		t.Fatal(err)
	}
	_, duplicateErr := w.Duplicate(t.Context(), DuplicateInput{file.ID, uuid.NewString()})
	if err := os.Chmod(filename, 0600); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(duplicateErr, ErrReadOnly) {
		t.Fatalf("read-only duplicate: %v", duplicateErr)
	}
}

func TestDeleteRecycleJournalAndUndo(t *testing.T) {
	w, note := workspace(t, "данные")
	report, err := w.Delete(t.Context(), DeleteInput{note.ID, uuid.NewString(), false})
	if err != nil || !slices.Equal(report.Removed, []string{note.Path}) {
		t.Fatalf("recycle delete: %+v, %v", report, err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, note.Path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recycled file still on disk: %v", err)
	}
	journal := w.Journal()
	if len(journal) != 1 || journal[0].Kind != "delete" || journal[0].OldPath != note.Path || journal[0].NewPath != "" {
		t.Fatalf("delete journal: %+v", journal)
	}
	undone, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || undone.Kind != "delete" || undone.Path != note.Path {
		t.Fatalf("undo delete: %+v, %v", undone, err)
	}
	if data, err := os.ReadFile(filepath.Join(w.RootPath, note.Path)); err != nil || string(data) != "данные" {
		t.Fatalf("restored content = %q, %v", data, err)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("undo left journal: %+v", w.Journal())
	}
	if _, err := w.UndoLast(t.Context(), UndoInput{}); !errors.Is(err, ErrUndoEmpty) {
		t.Fatalf("empty undo = %v", err)
	}

	putTree(t, w, map[string]string{"Папка/a.md": "a", "Папка/sub/b.md": "b"})
	folder := mustLookup(t, w, "Папка")
	child := mustLookup(t, w, "Папка/a.md")
	if _, err := w.Delete(t.Context(), DeleteInput{folder.ID, uuid.NewString(), false}); err != nil {
		t.Fatalf("recycle folder: %v", err)
	}
	if _, err := w.node(child.ID); !errors.Is(err, ErrStaleNode) {
		t.Fatalf("recycled descendant still registered: %v", err)
	}
	if len(w.Journal()) != 1 || w.Journal()[0].Kind != "delete" {
		t.Fatalf("folder delete journal: %+v", w.Journal())
	}
	if _, err := w.UndoLast(t.Context(), UndoInput{}); err != nil {
		t.Fatalf("undo folder delete: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(w.RootPath, "Папка", "sub", "b.md")); err != nil || string(data) != "b" {
		t.Fatalf("restored folder content = %q, %v", data, err)
	}

	permanentFile := filepath.Join(w.RootPath, "Безвозвратно.md")
	putFile(t, permanentFile, "gone")
	permanentNode := mustLookup(t, w, "Безвозвратно.md")
	if _, err := w.Delete(t.Context(), DeleteInput{permanentNode.ID, uuid.NewString(), true}); err != nil {
		t.Fatalf("permanent delete: %v", err)
	}
	if _, err := os.Stat(permanentFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("permanent delete left file: %v", err)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("permanent delete was journaled: %+v", w.Journal())
	}
}

func TestDeleteRecycleLockedRefusal(t *testing.T) {
	w, note := workspace(t, "данные")
	filename := filepath.Join(w.RootPath, filepath.FromSlash(note.Path))
	ptr, err := windows.UTF16PtrFromString(filename)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, deleteErr := w.Delete(t.Context(), DeleteInput{note.ID, uuid.NewString(), false})
	if closeErr := windows.CloseHandle(lock); closeErr != nil {
		t.Fatal(closeErr)
	}
	if deleteErr == nil {
		t.Fatal("locked file was recycled")
	}
	if !errors.Is(deleteErr, ErrRecycle) {
		t.Fatalf("locked recycle error = %v", deleteErr)
	}
	if _, err := os.Stat(filename); err != nil {
		t.Fatalf("locked file disappeared: %v", err)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("failed delete was journaled: %+v", w.Journal())
	}
	if _, err := w.Delete(t.Context(), DeleteInput{note.ID, uuid.NewString(), false}); err != nil {
		t.Fatalf("recycle after unlock: %v", err)
	}
	if _, err := w.UndoLast(t.Context(), UndoInput{}); err != nil {
		t.Fatalf("undo after unlock: %v", err)
	}
}

func TestUndoDeleteNameConflict(t *testing.T) {
	w, note := workspace(t, "данные")
	if _, err := w.Delete(t.Context(), DeleteInput{note.ID, uuid.NewString(), false}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.RootPath, note.Path), []byte("занято"), 0600); err != nil {
		t.Fatal(err)
	}
	entry := w.Journal()[0]
	conflict, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || conflict.Conflict == nil || conflict.Conflict.Kind != "name" ||
		conflict.Conflict.ProposedName != "Запись (копия).md" || conflict.Conflict.Path != note.Path {
		t.Fatalf("name conflict report: %+v, %v", conflict, err)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, note.Path)); string(data) != "занято" {
		t.Fatalf("conflict proposal changed disk: %q", data)
	}
	if len(w.Journal()) != 1 {
		t.Fatalf("conflict proposal removed journal: %+v", w.Journal())
	}
	declined, err := w.UndoEntry(t.Context(), UndoInput{EntryID: entry.ID})
	if err != nil || declined.Conflict == nil || len(w.Journal()) != 1 {
		t.Fatalf("declined alternative changed state: %+v, %v, journal=%d", declined, err, len(w.Journal()))
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Запись (копия).md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("declined restore created file: %v", err)
	}
	accepted, err := w.UndoEntry(t.Context(), UndoInput{EntryID: entry.ID, AcceptAlternative: true})
	if err != nil || accepted.Conflict != nil || accepted.Path != "Запись (копия).md" {
		t.Fatalf("accepted alternative: %+v, %v", accepted, err)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, "Запись (копия).md")); string(data) != "данные" {
		t.Fatalf("alternative restored content = %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, note.Path)); string(data) != "занято" {
		t.Fatalf("occupied file touched = %q", data)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("accepted restore left journal: %+v", w.Journal())
	}
}

func TestUndoDeleteRecycleItemMissing(t *testing.T) {
	w, note := workspace(t, "данные")
	if _, err := w.Delete(t.Context(), DeleteInput{note.ID, uuid.NewString(), false}); err != nil {
		t.Fatal(err)
	}
	entry := w.Journal()[0]
	absolute := filepath.Join(w.RootPath, filepath.FromSlash(note.Path))
	if err := platform.RestoreFromRecycleBin(absolute, entry.deletedAt); err != nil {
		t.Fatalf("external restore: %v", err)
	}
	if _, err := w.UndoLast(t.Context(), UndoInput{}); !errors.Is(err, ErrUndoUnavailable) {
		t.Fatalf("undo after external restore = %v", err)
	}
	if data, err := os.ReadFile(absolute); err != nil || string(data) != "данные" {
		t.Fatalf("external restored file changed: %q, %v", data, err)
	}
	if len(w.Journal()) != 1 {
		t.Fatalf("missing recycle item removed journal: %+v", w.Journal())
	}
}

func TestUndoRenameAndMoveLinks(t *testing.T) {
	raw := "[текст](Цель.md)\n[[Цель]]\n"
	w, _ := workspaceFile(t, "Источник.md", raw)
	putTree(t, w, map[string]string{"Цель.md": "# Цель\n"})
	source := mustLookup(t, w, "Источник.md")
	target := mustLookup(t, w, "Цель.md")
	w.Incoming = incomingFor(raw,
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель.md", Relation: "markdown", Line: 1},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель", Wiki: true, Relation: "wiki", Line: 2},
	)
	if _, err := w.Rename(t.Context(), RenameInput{target.ID, "Новое.md", uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	updated := readDisk(t, w, source)
	if updated != "[текст](Новое.md)\n[[Новое]]\n" {
		t.Fatalf("rename rewrite = %q", updated)
	}
	journal := w.Journal()
	if len(journal) != 1 || journal[0].Kind != "rename" || journal[0].OldPath != "Цель.md" || journal[0].NewPath != "Новое.md" ||
		journal[0].OperationID == "" || journal[0].OperationID != journal[0].ID {
		t.Fatalf("rename journal: %+v", journal)
	}
	w.Incoming = incomingFor(updated,
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(updated)), Raw: "Новое.md", Relation: "markdown", Line: 1},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(updated)), Raw: "Новое", Wiki: true, Relation: "wiki", Line: 2},
	)
	undone, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || undone.Kind != "rename" || undone.Path != "Цель.md" || undone.PreviousPath != "Новое.md" {
		t.Fatalf("undo rename: %+v, %v", undone, err)
	}
	if len(undone.Links.Updated) != 1 || undone.Links.Updated[0] != "Источник.md" || len(undone.Links.Skipped) != 0 {
		t.Fatalf("undo rename links: %+v", undone.Links)
	}
	if got := readDisk(t, w, source); got != raw {
		t.Fatalf("undo rename rewrite = %q, want %q", got, raw)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Новое.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("undo rename left new path: %v", err)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("undo rename left journal: %+v", w.Journal())
	}

	// Move round trip through the journal.
	putTree(t, w, map[string]string{"Архив/placeholder.md": ""})
	target = mustLookup(t, w, "Цель.md")
	archive := mustLookup(t, w, "Архив")
	w.Incoming = incomingFor(raw,
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель.md", Relation: "markdown", Line: 1},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель", Wiki: true, Relation: "wiki", Line: 2},
	)
	if _, err := w.Move(t.Context(), MoveInput{target.ID, archive.ID, uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	movedRaw := readDisk(t, w, source)
	if movedRaw != "[текст](Архив/Цель.md)\n[[Цель]]\n" {
		t.Fatalf("move rewrite = %q", movedRaw)
	}
	journal = w.Journal()
	if len(journal) != 1 || journal[0].Kind != "move" || journal[0].OldPath != "Цель.md" || journal[0].NewPath != "Архив/Цель.md" {
		t.Fatalf("move journal: %+v", journal)
	}
	w.Incoming = incomingFor(movedRaw,
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(movedRaw)), Raw: "Архив/Цель.md", Relation: "markdown", Line: 1},
		IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(movedRaw)), Raw: "Цель", Wiki: true, Relation: "wiki", Line: 2},
	)
	undone, err = w.UndoLast(t.Context(), UndoInput{})
	if err != nil || undone.Kind != "move" || undone.Path != "Цель.md" || undone.PreviousPath != "Архив/Цель.md" {
		t.Fatalf("undo move: %+v, %v", undone, err)
	}
	if got := readDisk(t, w, source); got != raw {
		t.Fatalf("undo move rewrite = %q, want %q", got, raw)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("undo move left journal: %+v", w.Journal())
	}
}

func TestUndoMoveNameConflict(t *testing.T) {
	w, note := workspaceFile(t, "Цель.md", "# Цель\n")
	if _, err := w.Rename(t.Context(), RenameInput{note.ID, "Новое.md", uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.RootPath, "Цель.md"), []byte("занято"), 0600); err != nil {
		t.Fatal(err)
	}
	entry := w.Journal()[0]
	conflict, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || conflict.Conflict == nil || conflict.Conflict.ProposedName != "Цель (копия).md" {
		t.Fatalf("move name conflict: %+v, %v", conflict, err)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, "Новое.md")); string(data) != "# Цель\n" {
		t.Fatalf("conflict proposal moved object: %q", data)
	}
	accepted, err := w.UndoEntry(t.Context(), UndoInput{EntryID: entry.ID, AcceptAlternative: true})
	if err != nil || accepted.Path != "Цель (копия).md" {
		t.Fatalf("accepted move alternative: %+v, %v", accepted, err)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, "Цель (копия).md")); string(data) != "# Цель\n" {
		t.Fatalf("alternative content = %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, "Цель.md")); string(data) != "занято" {
		t.Fatalf("occupied target touched = %q", data)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("move alternative left journal: %+v", w.Journal())
	}
}

func TestUndoMoveSkipsChangedSource(t *testing.T) {
	raw := "[x](Цель.md)\n"
	w, _ := workspaceFile(t, "Источник.md", raw)
	putTree(t, w, map[string]string{"Цель.md": "# Цель\n"})
	source := mustLookup(t, w, "Источник.md")
	target := mustLookup(t, w, "Цель.md")
	w.Incoming = incomingFor(raw, IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(raw)), Raw: "Цель.md", Relation: "markdown", Line: 1})
	if _, err := w.Rename(t.Context(), RenameInput{target.ID, "Новое.md", uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	changed := "[x](Новое.md)\nдобавлено\n"
	putFile(t, filepath.Join(w.RootPath, "Источник.md"), changed)
	w.Incoming = incomingFor(changed, IncomingLink{SourcePath: "Источник.md", Revision: revision([]byte(changed)), Raw: "Новое.md", Relation: "markdown", Line: 1})
	undone, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || undone.Path != "Цель.md" {
		t.Fatalf("undo with changed source: %+v, %v", undone, err)
	}
	if len(undone.Links.Updated) != 0 || len(undone.Links.Skipped) != 1 || undone.Links.Skipped[0].Path != "Источник.md" ||
		undone.Links.Skipped[0].Reason != "conflict" {
		t.Fatalf("changed source report: %+v", undone.Links)
	}
	if got := readDisk(t, w, source); got != changed {
		t.Fatalf("changed source overwritten: %q", got)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("changed source left journal: %+v", w.Journal())
	}
}

func TestUndoCopyChangedConfirmation(t *testing.T) {
	w, note := workspace(t, "данные")
	copied, err := w.Duplicate(t.Context(), DuplicateInput{note.ID, uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	journal := w.Journal()
	if len(journal) != 1 || journal[0].Kind != "copy" || journal[0].OldPath != note.Path || journal[0].NewPath != copied.Node.Path {
		t.Fatalf("copy journal: %+v", journal)
	}
	entry := journal[0]
	copyFile := filepath.Join(w.RootPath, filepath.FromSlash(copied.Node.Path))
	putFile(t, copyFile, "изменено")
	conflict, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || conflict.Conflict == nil || conflict.Conflict.Kind != "changed_copy" || conflict.Conflict.Path != copied.Node.Path {
		t.Fatalf("changed copy conflict: %+v, %v", conflict, err)
	}
	if data, _ := os.ReadFile(copyFile); string(data) != "изменено" {
		t.Fatalf("changed copy touched before confirmation: %q", data)
	}
	if len(w.Journal()) != 1 {
		t.Fatalf("changed copy removed journal: %+v", w.Journal())
	}
	accepted, err := w.UndoEntry(t.Context(), UndoInput{EntryID: entry.ID, ConfirmChangedCopy: true})
	if err != nil || accepted.Conflict != nil || accepted.PreviousPath != copied.Node.Path {
		t.Fatalf("confirmed copy undo: %+v, %v", accepted, err)
	}
	if _, err := os.Stat(copyFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("confirmed copy undo left copy: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, note.Path)); string(data) != "данные" {
		t.Fatalf("copy undo touched original = %q", data)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("copy undo left journal: %+v", w.Journal())
	}
}

func TestUndoCopyUnchanged(t *testing.T) {
	w, note := workspace(t, "данные")
	copied, err := w.Duplicate(t.Context(), DuplicateInput{note.ID, uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	undone, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || undone.Conflict != nil || undone.Kind != "copy" || undone.PreviousPath != copied.Node.Path {
		t.Fatalf("undo unchanged copy: %+v, %v", undone, err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, filepath.FromSlash(copied.Node.Path))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("undo copy left copy: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, note.Path)); string(data) != "данные" {
		t.Fatalf("undo copy changed original = %q", data)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("undo copy left journal: %+v", w.Journal())
	}
}

func TestJournalReplayAndEviction(t *testing.T) {
	w, note := workspace(t, "данные")
	operation := uuid.NewString()
	first, err := w.Duplicate(t.Context(), DuplicateInput{note.ID, operation})
	if err != nil {
		t.Fatal(err)
	}
	replay, err := w.Duplicate(t.Context(), DuplicateInput{note.ID, operation})
	if err != nil || replay.Node.ID != first.Node.ID {
		t.Fatalf("duplicate replay: %+v, %v", replay, err)
	}
	journal := w.Journal()
	if len(journal) != 1 || journal[0].Kind != "copy" {
		t.Fatalf("replay duplicated journal: %+v", journal)
	}
	// Start a fresh workspace to count only the eviction operations.
	w, note = workspace(t, "данные")
	paths := make([]string, 0, 101)
	for i := 0; i < 101; i++ {
		copied, err := w.Duplicate(t.Context(), DuplicateInput{note.ID, uuid.NewString()})
		if err != nil {
			t.Fatalf("duplicate %d: %v", i, err)
		}
		paths = append(paths, copied.Node.Path)
	}
	journal = w.Journal()
	if len(journal) != journalLimit {
		t.Fatalf("journal size = %d, want %d", len(journal), journalLimit)
	}
	if journal[0].NewPath != paths[100] || journal[len(journal)-1].NewPath != paths[1] {
		t.Fatalf("journal eviction order: newest=%s oldest=%s", journal[0].NewPath, journal[len(journal)-1].NewPath)
	}
	if journal[0].Kind != "copy" || journal[0].OldPath != note.Path {
		t.Fatalf("journal entry fields: %+v", journal[0])
	}
}

func TestMovePreviewCountsLinks(t *testing.T) {
	w, _ := workspace(t, "корень")
	putTree(t, w, map[string]string{
		"Папка/a.md":     "a",
		"Папка/sub/b.md": "b",
		"Цель/other.md":  "other",
	})
	folder := mustLookup(t, w, "Папка")
	target := mustLookup(t, w, "Цель")
	sub := mustLookup(t, w, "Папка/sub")
	w.Incoming = func(old string) ([]IncomingLink, error) {
		switch old {
		case "Папка/a.md":
			return []IncomingLink{{}, {}}, nil
		case "Папка/sub/b.md":
			return []IncomingLink{{}}, nil
		}
		return nil, nil
	}
	preview, err := w.MovePreview(MovePreviewInput{folder.ID, target.ID})
	if err != nil || preview.LinkCount != 3 {
		t.Fatalf("move preview: %+v, %v", preview, err)
	}
	if _, err := w.MovePreview(MovePreviewInput{folder.ID, sub.ID}); !errors.Is(err, ErrTarget) {
		t.Fatalf("preview own subtree accepted: %v", err)
	}
	putTree(t, w, map[string]string{"Цель/Папка/занято.md": "занято"})
	if _, err := w.MovePreview(MovePreviewInput{folder.ID, target.ID}); !errors.Is(err, ErrTarget) {
		t.Fatalf("preview occupied target accepted: %v", err)
	}
}
