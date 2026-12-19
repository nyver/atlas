package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecycleFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fmt.Sprintf("atlas-recycle-%d.txt", time.Now().UnixNano()))
	writeFile(t, path, "recycle content")
	started := time.Now()
	if err := SendToRecycleBin(path); err != nil {
		t.Fatalf("send to recycle bin: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("object still at original path: %v", err)
	}
	if err := RestoreFromRecycleBin(path, started); err != nil {
		t.Fatalf("restore from recycle bin: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "recycle content" {
		t.Fatalf("restored content = %q, %v", data, err)
	}
}

func TestRecycleFolderRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fmt.Sprintf("atlas-recycle-folder-%d", time.Now().UnixNano()))
	mkdir(t, path)
	writeFile(t, filepath.Join(path, "заметка.md"), "вложенная")
	started := time.Now()
	if err := SendToRecycleBin(path); err != nil {
		t.Fatalf("send folder: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder still at original path: %v", err)
	}
	if err := RestoreFromRecycleBin(path, started); err != nil {
		t.Fatalf("restore folder: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(path, "заметка.md"))
	if err != nil || string(data) != "вложенная" {
		t.Fatalf("restored folder content = %q, %v", data, err)
	}
}

func TestRecycleMissingItem(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fmt.Sprintf("atlas-recycle-absent-%d.txt", time.Now().UnixNano()))
	started := time.Now()
	err := RestoreFromRecycleBin(path, started)
	if !errors.Is(err, ErrRecycleItemNotFound) {
		t.Fatalf("absent item restore = %v, want ErrRecycleItemNotFound", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("absent restore created object: %v", statErr)
	}
}
