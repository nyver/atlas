package app

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

type testDialogs struct {
	directory       string
	exportFile      string
	exportDirectory string
}

func (d *testDialogs) ChooseDirectory() (string, error) { return d.directory, nil }
func (*testDialogs) ChooseImage() (string, error)       { return "", nil }
func (*testDialogs) ChooseFiles() ([]string, error)     { return nil, nil }
func (*testDialogs) SaveCopy() (string, error)          { return "", nil }
func (d *testDialogs) SaveExportFile(format, defaultName string) (string, error) {
	return d.exportFile, nil
}
func (d *testDialogs) ChooseExportDirectory() (string, error) { return d.exportDirectory, nil }
func (*testDialogs) Exit()                                    {}

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../tests/fixtures/training")); err != nil {
		t.Fatal(err)
	}
	return root
}

func require[T any](t *testing.T, res Result[T]) T {
	t.Helper()
	if !res.OK || res.Value == nil {
		t.Fatalf("bridge operation failed: %+v", res.Error)
	}
	return *res.Value
}

func snapshot(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	files := map[string][32]byte{}
	if err := fs.WalkDir(os.DirFS(root), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			files[path+"/"] = [32]byte{}
			return nil
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		files[path] = sha256.Sum256(data)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func TestT01BrowseLeavesVaultUntouched(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	before := snapshot(t, root)
	dialog := &testDialogs{directory: root}
	a := New(t.Context(), home, dialog, false)
	t.Cleanup(func() { Shutdown(a) })
	first := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{first.SessionID}
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: first.RootID, Limit: 2}))
	if len(page.Items) != 2 || page.NextCursor == "" {
		t.Fatalf("unexpected page: %+v", page)
	}
	next := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: first.RootID, Limit: 2, Cursor: page.NextCursor}))
	if len(next.Items) != 2 || next.NextCursor != "" {
		t.Fatalf("unexpected second page: %+v", next)
	}
	doc := require(t, a.ReadFile(FileRequest{ref, first.InitialFileID}))
	if doc.Path != "00 Главная.md" || !strings.Contains(doc.Text, "Учебная база") {
		t.Fatalf("incorrect initial file: %q", doc.Path)
	}
	link := require(t, a.ResolveLink(LinkRequest{ref, doc.FileID, "Заметки/ADR-007.md"}))
	if !strings.Contains(require(t, a.ReadFile(FileRequest{ref, link.ID})).Text, "7 дней") {
		t.Fatal("linked note unavailable")
	}
	dialog.directory = ""
	if !require(t, a.ChooseVault(ChooseRequest{})).Cancelled {
		t.Fatal("dialog cancelled without reporting cancellation")
	}
	require(t, a.ReadFile(FileRequest{ref, doc.FileID}))
	require(t, a.CloseVault(ref))
	reopened := require(t, a.OpenRecent(RecentRequest{first.VaultID})).Session
	if reopened.VaultID != first.VaultID || reopened.SessionID == first.SessionID {
		t.Fatal("opening recent did not create an isolated session")
	}
	if after := snapshot(t, root); !maps.Equal(before, after) {
		t.Fatal("reading modified the vault")
	}
	if _, err := os.Stat(filepath.Join(home, "vaults", first.VaultID, "index.sqlite")); !os.IsNotExist(err) {
		t.Fatal("reading created an index on A1")
	}
}

func TestT02BridgeRejectsOutsideObjects(t *testing.T) {
	root, outside, home := fixture(t), t.TempDir(), testutil.TempProfile(t)
	sentinel := "другой-профиль-999"
	if err := os.WriteFile(filepath.Join(outside, "00 Главная.md"), []byte(sentinel), 0600); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(root, "Выход"), outside)
	dialog := &testDialogs{directory: root}
	a := New(t.Context(), home, dialog, true)
	t.Cleanup(func() { Shutdown(a) })
	first := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{first.SessionID}
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: first.RootID, Limit: 20}))
	var notes vault.Node
	for _, entry := range page.Items {
		switch entry.Name {
		case "Выход":
			t.Fatal("junction exposed by listing")
		case "Заметки":
			notes = entry
		}
	}
	require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: notes.ID, Limit: 20}))
	requests := []Result[vault.Node]{
		a.ResolveLink(LinkRequest{ref, first.InitialFileID, "../00%20Главная.md"}),
		a.ResolveLink(LinkRequest{ref, first.InitialFileID, "%2e%2e/00%20Главная.md"}),
		a.ResolveLink(LinkRequest{ref, first.InitialFileID, "Выход/00%20Главная.md"}),
		a.ResolveLink(LinkRequest{ref, first.InitialFileID, "C:%5CWindows%5Cwin.ini"}),
		a.CreateNote(CreateRequest{ref, vault.CreateInput{ParentID: first.RootID, Name: "../escape.md", OperationID: uuid.NewString()}}),
	}
	for _, response := range requests {
		if response.OK || strings.Contains(response.Error.Message, outside) || strings.Contains(response.Error.Message, sentinel) {
			t.Fatalf("unsafe bridge response: %+v", response)
		}
	}
	if response := a.ReadFile(FileRequest{ref, filepath.Join(outside, "00 Главная.md")}); response.OK {
		t.Fatal("absolute path accepted as an ID")
	}
	if err := os.Rename(filepath.Join(root, "Заметки"), filepath.Join(root, "Старые заметки")); err != nil {
		t.Fatal(err)
	}
	junction(t, filepath.Join(root, "Заметки"), outside)
	if response := a.ListDir(ListRequest{SessionRef: ref, DirID: notes.ID, Limit: 20}); response.OK {
		t.Fatal("replaced directory accepted")
	}
	dialog.directory = outside
	second := require(t, a.ChooseVault(ChooseRequest{})).Session
	doc := require(t, a.ReadFile(FileRequest{SessionRef{second.SessionID}, second.InitialFileID}))
	if doc.Text != sentinel {
		t.Fatal("second vault selected incorrect note")
	}
	if a.ReadFile(FileRequest{ref, second.InitialFileID}).OK ||
		a.ReadFile(FileRequest{SessionRef{second.SessionID}, first.InitialFileID}).OK {
		t.Fatal("session boundary not enforced")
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
	// A live index scan may still have the newly created directory open.
	// Keep the exclusive access requirement for setting the reparse point.
	var handle windows.Handle
	for deadline := time.Now().Add(2 * time.Second); ; {
		handle, err = windows.CreateFile(ptr, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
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
