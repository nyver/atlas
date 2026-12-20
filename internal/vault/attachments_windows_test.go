package vault

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func encodedImage(t *testing.T, format string) []byte {
	t.Helper()
	source := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var buffer bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&buffer, source)
	case "jpeg":
		err = jpeg.Encode(&buffer, source, nil)
	case "gif":
		err = gif.Encode(&buffer, source, nil)
	case "webp":
		raw, decodeErr := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		return raw
	}
	if err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func testAttachmentWorkspace(t *testing.T) (*Workspace, Node) {
	t.Helper()
	w, note := workspace(t, "# Заметка\n")
	w.clock = func() time.Time { return time.Date(2026, 12, 20, 10, 30, 0, 0, time.Local) }
	return w, note
}

func TestAttachmentImportFormatsDestinationsAndLimits(t *testing.T) {
	w, note := testAttachmentWorkspace(t)
	settings := AttachmentSettings{Folder: "Материалы/Фото", Template: "{note}-{name}-{date}-{id}"}
	if err := WriteAttachmentSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		format, source, ext, mime string
	}{
		{"png", "Снимок (1) #a.png", ".png", "image/png"},
		{"jpeg", "Фото.jpeg", ".jpg", "image/jpeg"},
		{"gif", "Анимация.gif", ".gif", "image/gif"},
		{"webp", "Кадр.webp", ".webp", "image/webp"},
	}
	for index, item := range cases {
		operationID := "11111111-2222-3333-4444-55555555555" + string(rune('0'+index))
		attachment, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
			FromID: note.ID, OperationID: operationID, SourceName: item.source, Data: encodedImage(t, item.format),
		})
		if err != nil {
			t.Fatalf("%s import: %v", item.format, err)
		}
		if !strings.HasSuffix(attachment.Path, item.ext) || attachment.MIME != item.mime || attachment.Kind != "image" {
			t.Fatalf("%s metadata: %+v", item.format, attachment)
		}
		if !strings.HasPrefix(attachment.Path, "Материалы/Фото/Запись-") || !strings.Contains(attachment.Path, "2026-12-20") {
			t.Fatalf("%s destination: %s", item.format, attachment.Path)
		}
		if strings.Contains(attachment.Link, " ") || strings.Contains(attachment.Link, "#") || strings.Contains(attachment.Link, "(") {
			t.Fatalf("%s escaped link: %s", item.format, attachment.Link)
		}
		resolved, err := w.Resolve(note.ID, attachment.Link)
		if err != nil || resolved.Path != attachment.Path {
			t.Fatalf("%s link does not resolve to copy: %+v, %v", item.format, resolved, err)
		}
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Материалы", "Фото")); err != nil {
		t.Fatalf("subfolders were not created: %v", err)
	}

	// A damaged raster is rejected and never downgraded to an ordinary file.
	before := countFiles(t, w, "Материалы/Фото")
	if _, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "broken.png", Data: []byte("not an image"),
	}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("damaged raster accepted: %v", err)
	}
	if _, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "CON.txt", Data: []byte("x"),
	}); !errors.Is(err, ErrName) {
		t.Fatalf("reserved source accepted: %v", err)
	}
	if _, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "big.bin", Data: make([]byte, MaxImage+1),
	}); !errors.Is(err, ErrExceeded) {
		t.Fatalf("oversized file accepted: %v", err)
	}
	if countFiles(t, w, "Материалы/Фото") != before {
		t.Fatal("rejected import created a file")
	}

	// Exactly MaxImage is accepted for an ordinary attachment.
	exact, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "exact.bin", Data: make([]byte, MaxImage),
	})
	if err != nil || exact.Kind != "file" || exact.Path == "" {
		t.Fatalf("exact limit import: %+v, %v", exact, err)
	}
}

func countFiles(t *testing.T, w *Workspace, relative string) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(w.RootPath, filepath.FromSlash(relative)))
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestAttachmentCollisionsCompetingWriteAndReparse(t *testing.T) {
	w, note := testAttachmentWorkspace(t)
	if err := WriteAttachmentSettings(w.DataDir, AttachmentSettings{Folder: "Вложения", Template: "{note}"}); err != nil {
		t.Fatal(err)
	}
	first, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "data.bin", Data: []byte("first"),
	})
	if err != nil || first.Path != "Вложения/Запись.bin" {
		t.Fatalf("first import: %+v, %v", first, err)
	}
	second, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "data.bin", Data: []byte("second"),
	})
	if err != nil || second.Path != "Вложения/Запись-2.bin" {
		t.Fatalf("collision suffix: %+v, %v", second, err)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, first.Path)); string(data) != "first" {
		t.Fatalf("existing attachment was overwritten: %q", data)
	}

	// A competing write between the collision check and publication must not be
	// overwritten; publication retries the next numeric suffix.
	competing := filepath.Join(w.RootPath, "Вложения", "Запись-3.bin")
	called := false
	w.beforePublish = func(string) error {
		if !called {
			called = true
			return os.WriteFile(competing, []byte("competitor"), 0600)
		}
		return nil
	}
	third, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "data.bin", Data: []byte("third"),
	})
	w.beforePublish = nil
	if err != nil || third.Path != "Вложения/Запись-4.bin" {
		t.Fatalf("competing write: %+v, %v", third, err)
	}
	if data, _ := os.ReadFile(competing); string(data) != "competitor" {
		t.Fatalf("competing target overwritten: %q", data)
	}

	// A reparse point at a destination component is refused and the outside
	// directory stays untouched.
	outside := t.TempDir()
	junction(t, filepath.Join(w.RootPath, "Link"), outside)
	if err := WriteAttachmentSettings(w.DataDir, AttachmentSettings{Folder: "Link", Template: "{id}"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "data.bin", Data: []byte("outside"),
	}); err == nil {
		t.Fatal("junction destination accepted an attachment")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("outside directory modified: %v, %v", entries, err)
	}

	if err := WriteAttachmentSettings(w.DataDir, AttachmentSettings{Folder: "Вложения", Template: "{note}"}); err != nil {
		t.Fatal(err)
	}
	// Read-only destination folder is refused without changing its contents.
	readOnly := filepath.Join(w.RootPath, "Вложения")
	if err := os.Chmod(readOnly, 0500); err != nil {
		t.Fatal(err)
	}
	_, err = w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: uuid.NewString(), SourceName: "data.bin", Data: []byte("denied"),
	})
	_ = os.Chmod(readOnly, 0700)
	if err == nil {
		t.Fatal("read-only folder accepted an attachment")
	}
}

func TestAttachmentOperationInterruptionAndReconciliation(t *testing.T) {
	w, note := testAttachmentWorkspace(t)
	if err := WriteAttachmentSettings(w.DataDir, AttachmentSettings{Folder: "Вложения", Template: "{note}"}); err != nil {
		t.Fatal(err)
	}
	interrupt := errors.New("test interruption")
	w.beforePublish = func(string) error { return interrupt }
	beforeID := uuid.NewString()
	if _, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: beforeID, SourceName: "before.bin", Data: []byte("before"),
	}); !errors.Is(err, interrupt) {
		t.Fatalf("interruption before publication: %v", err)
	}
	if countFiles(t, w, "Вложения") != 0 {
		t.Fatal("failed operation before publish created a file")
	}
	if op := w.Operation(beforeID); op.Status != "failed" || op.Receipt != nil {
		t.Fatalf("failed operation status: %+v", op)
	}
	// Repeating the same ID replays the confirmed failure without a write.
	if _, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: beforeID, SourceName: "before.bin", Data: []byte("before"),
	}); !errors.Is(err, interrupt) || countFiles(t, w, "Вложения") != 0 {
		t.Fatalf("failed replay wrote: %v", err)
	}

	// Interruption after publication is uncertain until reconciliation checks
	// the exact bytes at the expected path.
	w.beforePublish = nil
	w.afterPublish = func(string) error { return interrupt }
	afterID := uuid.NewString()
	attachment, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: afterID, SourceName: "after.bin", Data: []byte("after"),
	})
	w.afterPublish = nil
	if !errors.Is(err, ErrUncertain) || attachment.Path != "Вложения/Запись.bin" {
		t.Fatalf("interruption after publication: %+v, %v", attachment, err)
	}
	if countFiles(t, w, "Вложения") != 1 {
		t.Fatal("published file missing")
	}
	if op := w.Operation(afterID); op.Status != "uncertain" {
		// Operation reconciles immediately when the exact bytes are present.
		if op.Status != "saved" || op.Receipt == nil || op.Receipt.Attachment == nil ||
			op.Receipt.Attachment.Path != attachment.Path {
			t.Fatalf("reconciled operation: %+v", op)
		}
	}
	op := w.Operation(afterID)
	if op.Status != "saved" || op.Receipt == nil || op.Receipt.Attachment == nil ||
		op.Receipt.Attachment.Path != attachment.Path {
		t.Fatalf("confirmed operation: %+v", op)
	}
	// Lost reply + repeat must not create a second copy or link.
	again, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: afterID, SourceName: "after.bin", Data: []byte("after"),
	})
	if err != nil || again.Path != attachment.Path || countFiles(t, w, "Вложения") != 1 {
		t.Fatalf("lost reply retry: %+v, %v, files=%d", again, err, countFiles(t, w, "Вложения"))
	}
	// Different input with the same operation ID is rejected.
	if _, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: afterID, SourceName: "after.bin", Data: []byte("other"),
	}); !errors.Is(err, ErrOperation) {
		t.Fatalf("changed input replayed: %v", err)
	}

	// A replaced destination never gets blindly confirmed or overwritten.
	w.afterPublish = func(string) error { return interrupt }
	replaceID := uuid.NewString()
	replaced, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: replaceID, SourceName: "replace.bin", Data: []byte("original"),
	})
	w.afterPublish = nil
	if !errors.Is(err, ErrUncertain) {
		t.Fatalf("expected uncertain: %+v, %v", replaced, err)
	}
	if err := os.WriteFile(filepath.Join(w.RootPath, replaced.Path), []byte("tampered-content"), 0600); err != nil {
		t.Fatal(err)
	}
	if op := w.Operation(replaceID); op.Status != "uncertain" {
		t.Fatalf("replaced target confirmed: %+v", op)
	}
	if _, err := w.ImportAttachment(t.Context(), AttachmentImportInput{
		FromID: note.ID, OperationID: replaceID, SourceName: "replace.bin", Data: []byte("original"),
	}); !errors.Is(err, ErrUncertain) {
		t.Fatalf("blind retry after replaced target: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(w.RootPath, replaced.Path)); string(data) != "tampered-content" {
		t.Fatalf("replaced target modified: %q", data)
	}
	filesBefore := countFiles(t, w, "Вложения")
	if filesBefore != 2 {
		t.Fatalf("unexpected attachment count: %d", filesBefore)
	}
}

func TestAttachmentLinkEncodingSharedExamples(t *testing.T) {
	cases := []struct {
		from, target, want string
	}{
		{".md", "Files/a b (1) #2.png", "Files/a%20b%20%281%29%20%232.png"},
		{"Папка/Заметка.md", "Files/Файл (итог).pdf", "../Files/%D0%A4%D0%B0%D0%B9%D0%BB%20%28%D0%B8%D1%82%D0%BE%D0%B3%29.pdf"},
		{"Папка/Под/Заметка.md", "Files/100%.docx", "../../Files/100%25.docx"},
	}
	for _, item := range cases {
		got, err := AttachmentLink(item.from, item.target)
		if err != nil || got != item.want {
			t.Fatalf("link %s -> %s: %q, %v", item.from, item.target, got, err)
		}
	}
}
