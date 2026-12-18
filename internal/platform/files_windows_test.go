package platform

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func tempRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Cleanup(func() {
		// A recently closed NTFS file can remain pending deletion briefly.
		for attempt := 0; attempt < 8; attempt++ {
			if os.RemoveAll(root) == nil {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
	})
	return root
}

func mkdir(t *testing.T, name string) {
	t.Helper()
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func openDir(t *testing.T, path string) *Directory {
	t.Helper()
	dir, err := OpenDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dir.Close)
	return dir
}

func TestMoveToBetweenDirectories(t *testing.T) {
	root := tempRoot(t)
	mkdir(t, filepath.Join(root, "a"))
	mkdir(t, filepath.Join(root, "b"))
	mkdir(t, filepath.Join(root, "a", "sub"))
	writeFile(t, filepath.Join(root, "a", "note.md"), "данные")
	writeFile(t, filepath.Join(root, "a", "sub", "inner.md"), "вложено")
	source := openDir(t, filepath.Join(root, "a"))
	target := openDir(t, filepath.Join(root, "b"))

	before, err := source.Stat("note.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := source.MoveTo("note.md", target, "moved.md"); err != nil {
		t.Fatalf("move failed: %v", err)
	}
	if _, err := source.Stat("note.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("source still present: %v", err)
	}
	after, err := target.Stat("moved.md")
	if err != nil || after.ID != before.ID {
		t.Fatalf("identity not preserved: %+v, %v", after, err)
	}
	data, err := os.ReadFile(filepath.Join(root, "b", "moved.md"))
	if err != nil || string(data) != "данные" {
		t.Fatalf("content lost: %q, %v", data, err)
	}

	folder, err := source.Stat("sub")
	if err != nil {
		t.Fatal(err)
	}
	if err := source.MoveTo("sub", target, "sub"); err != nil {
		t.Fatalf("folder move failed: %v", err)
	}
	moved, err := target.Stat("sub")
	if err != nil || moved.ID != folder.ID || !moved.Directory {
		t.Fatalf("folder identity not preserved: %+v, %v", moved, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "b", "sub", "inner.md")); err != nil || string(data) != "вложено" {
		t.Fatalf("nested content lost: %q, %v", data, err)
	}

	// Rename in place uses the same primitive with one directory.
	if err := target.MoveTo("moved.md", target, "renamed.md"); err != nil {
		t.Fatalf("rename failed: %v", err)
	}
	if _, err := target.Stat("renamed.md"); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
}

func TestMoveToRefusals(t *testing.T) {
	root := tempRoot(t)
	mkdir(t, filepath.Join(root, "a"))
	mkdir(t, filepath.Join(root, "b"))
	writeFile(t, filepath.Join(root, "a", "note.md"), "данные")
	writeFile(t, filepath.Join(root, "b", "taken.md"), "занято")
	source := openDir(t, filepath.Join(root, "a"))
	target := openDir(t, filepath.Join(root, "b"))

	if err := source.MoveTo("note.md", target, "taken.md"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("occupied target accepted: %v", err)
	}
	if err := source.MoveTo("absent.md", target, "x.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing source accepted: %v", err)
	}
	if err := source.MoveTo("note.md", target, "../escape.md"); !errors.Is(err, ErrBoundary) {
		t.Fatalf("path escape accepted: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "a", "note.md")); err != nil || string(data) != "данные" {
		t.Fatalf("refusals altered the source: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "b", "taken.md")); err != nil || string(data) != "занято" {
		t.Fatalf("refusals altered the target: %q, %v", data, err)
	}

	// The pinned target directory cannot be renamed away by another process.
	if err := os.Rename(filepath.Join(root, "b"), filepath.Join(root, "c")); err == nil {
		t.Fatal("pinned directory renamed from outside")
	}
	if err := source.MoveTo("note.md", target, "moved.md"); err != nil {
		t.Fatalf("move into pinned directory failed: %v", err)
	}
}

func TestMoveToRejectsReparseTarget(t *testing.T) {
	root, outside := tempRoot(t), tempRoot(t)
	mkdir(t, filepath.Join(root, "a"))
	writeFile(t, filepath.Join(root, "a", "note.md"), "данные")
	writeFile(t, filepath.Join(outside, "victim.md"), "внешний")
	junction(t, filepath.Join(root, "link"), outside)
	source := openDir(t, filepath.Join(root, "a"))

	if _, err := OpenDirectory(filepath.Join(root, "link")); !errors.Is(err, ErrBoundary) {
		t.Fatalf("junction target opened: %v", err)
	}
	if err := source.MoveTo("note.md", nil, "moved.md"); !errors.Is(err, ErrBoundary) {
		t.Fatalf("nil target accepted: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(outside, "victim.md")); err != nil || string(data) != "внешний" {
		t.Fatalf("outside object touched: %q, %v", data, err)
	}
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
