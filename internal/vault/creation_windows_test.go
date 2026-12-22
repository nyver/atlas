package vault

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

func TestPublishInitialContentAndExistingObjects(t *testing.T) {
	w, node := workspace(t, "original")
	root, err := w.ensureDirectory(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	before := readDisk(t, w, node)
	if _, err := publishVerified(t.Context(), root, "Запись.md", []byte("replacement")); !errors.Is(err, fs.ErrExist) {
		root.Close()
		t.Fatalf("occupied name accepted: %v", err)
	}
	if readDisk(t, w, node) != before {
		t.Fatal("occupied name was overwritten")
	}
	if _, err := publishVerified(t.Context(), root, "Новая.md", []byte("готовый текст")); err != nil {
		root.Close()
		t.Fatalf("initial publish failed: %v", err)
	}
	root.Close()
	if data, err := os.ReadFile(filepath.Join(w.RootPath, "Новая.md")); err != nil || string(data) != "готовый текст" {
		t.Fatalf("published content: %q, %v", data, err)
	}
	// The ordinary empty note path still creates a note without leftovers.
	created, err := w.Create(t.Context(), CreateInput{ParentID: w.RootID, Name: "Пустая", OperationID: uuid.NewString()}, false)
	if err != nil || created.Path != "Пустая.md" || readDisk(t, w, created) != "" {
		t.Fatalf("empty note creation: %+v, %v", created, err)
	}
	if _, err := w.Create(t.Context(), CreateInput{ParentID: w.RootID, Name: "Пустая", OperationID: uuid.NewString()}, false); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("duplicate empty note accepted: %v", err)
	}
	entries, err := os.ReadDir(w.RootPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if len(entry.Name()) > len(tempPrefix) && entry.Name()[:len(tempPrefix)] == tempPrefix {
			t.Fatalf("temporary file remains: %s", entry.Name())
		}
	}
}

func TestEnsureDirectoryNestedCreationRefusalsAndRetry(t *testing.T) {
	w, _ := workspace(t, "text")
	dir, err := w.ensureDirectory(context.Background(), "Daily/2027/01")
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Join(w.RootPath, "Daily", "2027", "01"); dir.Path != got {
		dir.Close()
		t.Fatalf("ensured directory path = %q", dir.Path)
	}
	dir.Close()
	if info, err := os.Stat(filepath.Join(w.RootPath, "Daily", "2027", "01")); err != nil || !info.IsDir() {
		t.Fatalf("nested directories missing: %v", err)
	}

	// Existing directories are reused, existing files and junctions are refused.
	if again, err := w.ensureDirectory(t.Context(), "Daily/2027"); err != nil {
		t.Fatalf("reuse existing directory: %v", err)
	} else {
		again.Close()
	}
	putFile(t, filepath.Join(w.RootPath, "Blocked.md"), "file")
	if _, err := w.ensureDirectory(t.Context(), "Blocked.md/Child"); err == nil {
		t.Fatal("file component accepted as directory")
	}
	outside := t.TempDir()
	junction(t, filepath.Join(w.RootPath, "Link"), outside)
	if _, err := w.ensureDirectory(t.Context(), "Link/Child"); !errors.Is(err, platform.ErrBoundary) {
		t.Fatalf("junction component accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "Child")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("outside directory was touched: %v", err)
	}
	entries, err := os.ReadDir(w.RootPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if len(entry.Name()) > len(tempPrefix) && entry.Name()[:len(tempPrefix)] == tempPrefix {
			t.Fatalf("temporary file remains: %s", entry.Name())
		}
	}

	// Replacing a registered directory with another object is rejected.
	if err := os.Rename(filepath.Join(w.RootPath, "Daily"), filepath.Join(w.RootPath, "Daily-old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(w.RootPath, "Daily"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ensureDirectory(t.Context(), "Daily/Sub"); !errors.Is(err, platform.ErrBoundary) {
		t.Fatalf("substituted directory accepted: %v", err)
	}
	if err := os.Remove(filepath.Join(w.RootPath, "Daily")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(w.RootPath, "Daily-old"), filepath.Join(w.RootPath, "Daily")); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureDirectoryPartialFailureCancellationAndRetry(t *testing.T) {
	w, _ := workspace(t, "text")
	injected := errors.New("injected directory failure")
	w.beforeCreateDir = func(relative string) error {
		if relative == "Daily" {
			return injected
		}
		return nil
	}
	if _, err := w.ensureDirectory(t.Context(), "Daily/2027"); !errors.Is(err, injected) {
		t.Fatalf("injected failure ignored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Daily")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("failed creation left directory: %v", err)
	}

	// Allow creating Daily, then block the month component with a file.
	w.beforeCreateDir = func(relative string) error {
		if relative == "Daily/2027" {
			return os.WriteFile(filepath.Join(w.RootPath, "Daily", "2027"), []byte("block"), 0600)
		}
		return nil
	}
	if _, err := w.ensureDirectory(t.Context(), "Daily/2027"); err == nil {
		t.Fatal("blocked component accepted")
	}
	if info, err := os.Stat(filepath.Join(w.RootPath, "Daily")); err != nil || !info.IsDir() {
		t.Fatalf("created directory was removed on partial failure: %v", err)
	}
	if err := os.Remove(filepath.Join(w.RootPath, "Daily", "2027")); err != nil {
		t.Fatal(err)
	}
	w.beforeCreateDir = nil
	dir, err := w.ensureDirectory(t.Context(), "Daily/2027")
	if err != nil {
		t.Fatalf("retry after partial failure: %v", err)
	}
	dir.Close()

	// Cancellation after a verified component stops before creating the next one.
	ctx, cancel := context.WithCancel(context.Background())
	w.beforeCreateDir = func(relative string) error {
		if relative == "Journal/2027" {
			cancel()
		}
		return nil
	}
	if _, err := w.ensureDirectory(ctx, "Journal/2027/01"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled creation accepted: %v", err)
	}
	w.beforeCreateDir = nil
	if info, err := os.Stat(filepath.Join(w.RootPath, "Journal")); err != nil || !info.IsDir() {
		t.Fatalf("verified directory lost after cancellation: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Journal", "2027", "01")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("cancellation continued creating directories: %v", err)
	}
}

func TestCancelNewNoteAtPublication(t *testing.T) {
	w, _ := workspace(t, "A")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w.beforePublish = func(string) error { cancel(); return nil }
	_, err := w.Create(ctx, CreateInput{ParentID: w.RootID, Name: "cancelled.md", OperationID: uuid.NewString()}, false)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "cancelled.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("unexpected publication: %v", err)
	}
	if matches, err := filepath.Glob(filepath.Join(w.RootPath, tempPrefix+"*")); err != nil || len(matches) != 0 {
		t.Fatal(matches, err)
	}
}

func TestRestoreGitVersionPublishesExactCopy(t *testing.T) {
	w, original := workspace(t, "original")
	copy, err := w.RestoreVersion(t.Context(), original.Path, []byte("old\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if copy.Path == original.Path || readDisk(t, w, copy) != "old\r\n" || readDisk(t, w, original) != "original" {
		t.Fatal("restore changed source or bytes")
	}
}
