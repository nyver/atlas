package vault

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/platform"
	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

func workspace(t *testing.T, data string) (*Workspace, Node) {
	t.Helper()
	return workspaceFile(t, "Запись.md", data)
}

func workspaceFile(t *testing.T, name, data string) (*Workspace, Node) {
	t.Helper()
	root, home := t.TempDir(), t.TempDir()
	t.Cleanup(func() {
		// A recently closed NTFS file can remain pending deletion briefly.
		// Retry only the two directories that this test created.
		for _, directory := range []string{root, home} {
			resolved, err := filepath.EvalSymlinks(directory)
			if err != nil || !strings.EqualFold(resolved, directory) {
				continue
			}
			for attempt := 0; attempt < 8; attempt++ {
				if os.RemoveAll(directory) == nil {
					break
				}
				time.Sleep(25 * time.Millisecond)
			}
		}
	})
	putFile(t, filepath.Join(root, name), data)
	w, err := Open(root, uuid.NewString(), home)
	if err != nil {
		t.Fatal(err)
	}
	node, err := w.lookup(name)
	if err != nil {
		t.Fatal(err)
	}
	return w, node
}

func TestDiagramSaveAndRecovery(t *testing.T) {
	for _, ext := range []string{".mmd", ".mermaid", ".puml", ".plantuml", ".base"} {
		t.Run(ext, func(t *testing.T) {
			w, node := workspaceFile(t, "Схема"+ext, "\ufeffbase\r\nline\r\n")
			doc := readNote(t, w, node)
			input := SaveInput{node.ID, doc.Revision, "edited\nline\n", 1, uuid.NewString(), ""}
			if ext == ".base" {
				if _, err := w.Save(t.Context(), input); !doc.ReadOnly || !errors.Is(err, ErrReadOnly) {
					t.Fatalf(".base allowed editing: %v", err)
				}
				return
			}
			if doc.ReadOnly {
				t.Fatal(doc.ReadOnlyReason)
			}
			if _, err := w.Save(t.Context(), input); err != nil || readDisk(t, w, node) != "\ufeffedited\r\nline\r\n" {
				t.Fatalf("Save failed to preserve BOM and CRLF: %v", err)
			}
			input.OperationID = uuid.NewString()
			if _, err := w.Save(t.Context(), input); !errors.Is(err, ErrConflict) {
				t.Fatalf("Stale revision accepted: %v", err)
			}
			doc = readNote(t, w, node)
			file := filepath.Join(w.RootPath, node.Path)
			if err := os.Chmod(file, 0400); err != nil {
				t.Fatal(err)
			}
			input = SaveInput{node.ID, doc.Revision, "submitted", 2, uuid.NewString(), ""}
			_, saveErr := w.Save(t.Context(), input)
			if err := os.Chmod(file, 0600); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(saveErr, ErrReadOnly) {
				t.Fatalf("Read-only file accepted a save: %v", saveErr)
			}
			stop := errors.New("test interruption")
			w.replace = func(*platform.Directory, string, string, string) error { panic(stop) }
			input.OperationID = uuid.NewString()
			func() {
				defer func() {
					if recovered := recover(); recovered != stop {
						t.Fatalf("Expected interruption: %v", recovered)
					}
				}()
				_, _ = w.Save(t.Context(), input)
			}()
			reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			state, err := reopened.CollectRecovery()
			if err != nil || len(state.Drafts) != 1 || state.Drafts[0].Draft.Text != input.Text || state.Drafts[0].Status != "restore" {
				t.Fatalf("Expected recoverable diagram draft: %+v, %v", state, err)
			}
		})
	}
}

func putFile(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func readDisk(t *testing.T, w *Workspace, node Node) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(w.RootPath, node.Path))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readNote(t *testing.T, w *Workspace, node Node) Document {
	t.Helper()
	d, err := w.Read(node.ID)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestT03NativeReplacePreservesEncoding(t *testing.T) {
	for _, scenario := range []struct {
		name, original, edit, policy, want string
	}{
		{"LF", "Привет\n🌱\n", "Правка\n🌱\n", "", "Правка\n🌱\n"},
		{"BOM CRLF", "\ufeffПривет\r\n🌱\r\n", "Правка\n🌱\n", "", "\ufeffПравка\r\n🌱\r\n"},
		{"No final newline", "\ufeffПривет\r\n🌱", "Текст\n🌱", "", "\ufeffТекст\r\n🌱"},
		{"Mixed unchanged", "one\r\ntwo\nthree\r", "one\ntwo\nthree\n", "", "one\r\ntwo\nthree\r"},
		{"Mixed normalized", "one\r\ntwo\nthree", "one\n🌱\nthree", "CRLF", "one\r\n🌱\r\nthree"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			w, node := workspace(t, scenario.original)
			doc := readNote(t, w, node)
			req := SaveInput{node.ID, doc.Revision, scenario.edit, 2, uuid.NewString(), scenario.policy}
			receipt, err := w.Save(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if got := readDisk(t, w, node); got != scenario.want {
				t.Fatalf("disk = %q, want %q", got, scenario.want)
			}
			if receipt.EditSeq != 2 || receipt.FileID != node.ID || receipt.Revision != revision([]byte(scenario.want)) {
				t.Fatalf("bad receipt: %+v", receipt)
			}
			replay, err := w.Save(t.Context(), req)
			if err != nil || replay != receipt {
				t.Fatalf("idempotent save: %+v, %v", replay, err)
			}
			req.Text += "!"
			if _, err := w.Save(t.Context(), req); !errors.Is(err, ErrOperation) {
				t.Fatalf("operation allowed changed input: %v", err)
			}
			entries, err := os.ReadDir(w.RootPath)
			// A pending Windows deletion can briefly leave a .BAK.tmp
			// directory entry. Never remove it on behalf of the save.
			for deadline := time.Now().Add(time.Second); err == nil && len(entries) == 2 && time.Now().Before(deadline); {
				name := strings.ToLower(entries[0].Name())
				if !strings.HasPrefix(name, tempPrefix) || !strings.HasSuffix(name, ".bak.tmp") {
					break
				}
				time.Sleep(10 * time.Millisecond)
				entries, err = os.ReadDir(w.RootPath)
			}
			if err != nil || len(entries) != 1 || entries[0].Name() != node.Path {
				t.Fatalf("temporary files remain: %v, %v", entries, err)
			}
		})
	}
}

func TestT03WriteRefusalRetainsDraft(t *testing.T) {
	w, node := workspace(t, "before")
	doc := readNote(t, w, node)
	filename := filepath.Join(w.RootPath, node.Path)
	ptr, err := windows.UTF16PtrFromString(filename)
	if err != nil {
		t.Fatal(err)
	}
	lock, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(lock)
	req := SaveInput{node.ID, doc.Revision, "edited", 3, uuid.NewString(), ""}
	if _, err := w.Save(t.Context(), req); err == nil || errors.Is(err, ErrUncertain) {
		t.Fatalf("expected known sharing failure, got %v", err)
	}
	if readDisk(t, w, node) != "before" || w.Operation(req.OperationID).Status != "failed" {
		t.Fatal("original or failure record lost")
	}
	snapshot, err := w.CollectRecovery()
	if err != nil || len(snapshot.Drafts) != 1 || snapshot.Drafts[0].Draft.Text != "edited" {
		t.Fatalf("draft not recoverable: %+v, %v", snapshot, err)
	}
}

func TestT03UnsupportedEncodingAndHardLinks(t *testing.T) {
	for _, test := range []struct {
		label, value string
		hardlink     bool
	}{
		{"invalid UTF-8", "before\xff", false},
		{"hard-linked", "before", true},
	} {
		t.Run(test.label, func(t *testing.T) {
			w, node := workspace(t, test.value)
			if test.hardlink {
				if err := os.Link(filepath.Join(w.RootPath, node.Path), filepath.Join(t.TempDir(), "copy.md")); err != nil {
					t.Fatal(err)
				}
			}
			doc := readNote(t, w, node)
			if !doc.ReadOnly {
				t.Fatal("source should be read-only")
			}
			if _, err := w.Save(t.Context(), SaveInput{node.ID, doc.Revision, "after", 1, uuid.NewString(), ""}); !errors.Is(err, ErrReadOnly) {
				t.Fatalf("got %v, want read-only", err)
			}
			if readDisk(t, w, node) != test.value {
				t.Fatal("read-only document altered")
			}
		})
	}
}

func TestT04ConflictAndDraftSequence(t *testing.T) {
	w, node := workspace(t, "before")
	doc := readNote(t, w, node)
	if err := w.PutDraft(DraftInput{node.ID, doc.Revision, "recent draft", 13}); err != nil {
		t.Fatal(err)
	}
	if err := w.PutDraft(DraftInput{node.ID, doc.Revision, "outdated draft", 12}); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w.RootPath, node.Path), "external version")
	if _, err := w.Save(t.Context(), SaveInput{node.ID, doc.Revision, "recent draft", 13, uuid.NewString(), ""}); !errors.Is(err, ErrConflict) {
		t.Fatalf("external write missed: %v", err)
	}
	reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	result, err := reopened.CollectRecovery()
	if err != nil || len(result.Drafts) != 1 {
		t.Fatalf("missing conflict: %+v, %v", result, err)
	}
	got := result.Drafts[0]
	if got.Status != "conflict" || got.Draft.Text != "recent draft" || got.Disk == nil || got.Disk.Text != "external version" {
		t.Fatalf("wrong conflict versions: %+v", got)
	}
}

func TestT04InterruptedReplace(t *testing.T) {
	for _, phase := range []string{"before", "after", "after with external write"} {
		t.Run(phase, func(t *testing.T) {
			w, node := workspace(t, "base")
			doc := readNote(t, w, node)
			stop := errors.New("simulated process stop")
			w.replace = func(dir *platform.Directory, target, stage, backup string) error {
				if phase != "before" {
					if err := dir.Replace(target, stage, backup); err != nil {
						return err
					}
				}
				if phase == "after with external write" {
					putFile(t, filepath.Join(w.RootPath, node.Path), "external")
				}
				panic(stop)
			}
			func() {
				defer func() {
					if got := recover(); got != stop {
						t.Fatalf("did not reach interruption point: %v", got)
					}
				}()
				_, err := w.Save(t.Context(), SaveInput{node.ID, doc.Revision, "submitted", 12, uuid.NewString(), ""})
				t.Errorf("replacement completed without interruption: %v", err)
			}()
			entries, err := os.ReadDir(w.RootPath)
			if err != nil || len(entries) != 2 {
				t.Fatalf("expected recovery resource on disk: %v, %v", entries, err)
			}
			reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := reopened.CollectRecovery()
			if err != nil {
				t.Fatal(err)
			}
			switch phase {
			case "before":
				if readDisk(t, reopened, node) != "base" || len(snapshot.Drafts) != 1 || snapshot.Drafts[0].Draft.Text != "submitted" {
					t.Fatalf("pre-write recovery failed: %+v", snapshot)
				}
			case "after":
				if readDisk(t, reopened, node) != "submitted" || len(snapshot.Drafts) != 0 || len(snapshot.Uncertain) != 0 {
					t.Fatalf("committed revision not recognized: %+v", snapshot)
				}
			default:
				if readDisk(t, reopened, node) != "external" || len(snapshot.Drafts) != 1 || len(snapshot.Uncertain) != 1 {
					t.Fatalf("versions lost in reconciliation: %+v", snapshot)
				}
				versions := snapshot.Uncertain[0].Versions
				if len(versions) != 2 || versions[1].Text != "base" || snapshot.Drafts[0].Draft.Text != "submitted" {
					t.Fatalf("wrong preserved versions: %+v", snapshot)
				}
			}
		})
	}
}

func TestSaveInterruptionPhases(t *testing.T) {
	for _, scenario := range []struct {
		phase       string
		wantDisk    string
		wantDrafts  int
		wantDraft   string
		wantJournal bool
	}{
		{"draft", "base", 1, "submitted", false},
		{"journal", "base", 1, "submitted", false},
		{"stage", "base", 1, "submitted", false},
		{"replace", "submitted", 0, "", false},
		{"cleanup", "submitted", 0, "", false},
	} {
		t.Run(scenario.phase, func(t *testing.T) {
			w, node := workspace(t, "base")
			doc := readNote(t, w, node)
			stop := errors.New("simulated process stop at " + scenario.phase)
			w.savePhase = func(point string) {
				if point == scenario.phase {
					panic(stop)
				}
			}
			func() {
				defer func() {
					if got := recover(); got != stop {
						t.Fatalf("expected interruption at %s, got %v", scenario.phase, got)
					}
				}()
				_, err := w.Save(t.Context(), SaveInput{node.ID, doc.Revision, "submitted", 12, uuid.NewString(), ""})
				t.Fatalf("save completed without interruption: %v", err)
			}()
			reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, err := reopened.CollectRecovery()
			if err != nil {
				t.Fatal(err)
			}
			if got := readDisk(t, reopened, node); got != scenario.wantDisk {
				t.Fatalf("disk after recovery = %q, want %q", got, scenario.wantDisk)
			}
			if len(snapshot.Drafts) != scenario.wantDrafts || len(snapshot.Uncertain) != 0 || snapshot.Unreadable != 0 {
				t.Fatalf("recovery snapshot = %+v", snapshot)
			}
			if scenario.wantDrafts == 1 && snapshot.Drafts[0].Draft.Text != scenario.wantDraft {
				t.Fatalf("draft text = %q", snapshot.Drafts[0].Draft.Text)
			}
			entries, err := os.ReadDir(w.RootPath)
			if err != nil || len(entries) != 1 {
				t.Fatalf("recovery resources remained after reopen: %v, %v", entries, err)
			}
			// A repeated save after reconciliation must be able to proceed.
			nextNode, err := reopened.lookup(node.Path)
			if err != nil {
				t.Fatal(err)
			}
			next := readNote(t, reopened, nextNode)
			if _, err := reopened.Save(t.Context(), SaveInput{nextNode.ID, next.Revision, "after recovery", 13, uuid.NewString(), ""}); err != nil {
				t.Fatalf("save after recovery failed: %v", err)
			}
		})
	}
}

func TestDraftGenerationsSurviveReopen(t *testing.T) {
	w, node := workspace(t, "base")
	doc := readNote(t, w, node)
	// A legacy record must remain readable after upgrading the application.
	legacy := Draft{ID: draftID(node.Path), VaultID: w.VaultID, Path: node.Path,
		BaseRevision: doc.Revision, Text: "old draft", EditSeq: 10, UpdatedAt: time.Now().UTC()}
	legacy.Checksum = legacy.checksum()
	if err := WriteJSON(filepath.Join(w.DataDir, "drafts", legacy.ID+".json"), legacy); err != nil {
		t.Fatal(err)
	}
	w, err := Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	node, err = w.lookup(node.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PutDraft(DraftInput{node.ID, doc.Revision, "new draft", 1}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := w.CollectRecovery()
	if err != nil || len(snapshot.Drafts) != 2 {
		t.Fatalf("both generations must survive: %+v, %v", snapshot, err)
	}
	receipt, err := w.Save(t.Context(), SaveInput{node.ID, doc.Revision, "new draft", 1, uuid.NewString(), ""})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.PutDraft(DraftInput{node.ID, doc.Revision, "new draft", 1}); err != nil {
		t.Fatal(err)
	}
	snapshot, err = w.CollectRecovery()
	if err != nil || len(snapshot.Drafts) != 1 || snapshot.Drafts[0].Draft.ID != legacy.ID {
		t.Fatalf("save removed a different generation: %+v, %v", snapshot, err)
	}
	restored, err := w.RestoreDraft(legacy.ID, legacy.Checksum)
	if err != nil || restored.Status != "conflict" || restored.Disk.Revision != receipt.Revision {
		t.Fatalf("restore used stale disk state: %+v, %v", restored, err)
	}
	if _, err := w.Save(t.Context(), SaveInput{node.ID, receipt.Revision, "resolved draft", 11, uuid.NewString(), ""}); err != nil {
		t.Fatal(err)
	}
	snapshot, err = w.CollectRecovery()
	if err != nil || len(snapshot.Drafts) != 0 {
		t.Fatalf("restored draft was not cleared: %+v, %v", snapshot, err)
	}
}

func TestLegacyPartiallyCleanedRecovery(t *testing.T) {
	w, node := workspace(t, "after")
	dir, err := w.directory(".")
	if err != nil {
		t.Fatal(err)
	}
	stem := tempPrefix + uuid.NewString()
	record := Recovery{ID: uuid.NewString(), Path: node.Path, ParentID: dir.Info.ID,
		Before: revision([]byte("before")), After: revision([]byte("after")), Stage: stem + ".tmp", Backup: stem + ".bak", EditSeq: 1}
	dir.Close()
	if err := w.writeRecovery(record); err != nil {
		t.Fatal(err)
	}
	snapshot, err := w.CollectRecovery()
	if err != nil || len(snapshot.Uncertain) != 0 {
		t.Fatalf("legacy cleanup was not recognized: %+v, %v", snapshot, err)
	}
	if _, err := w.Save(t.Context(), SaveInput{node.ID, record.After, "later", 2, uuid.NewString(), ""}); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryCleanupAfterLockedJournal(t *testing.T) {
	w, node := workspace(t, "before")
	id := uuid.NewString()
	var handle windows.Handle
	w.replace = func(dir *platform.Directory, target, stage, backup string) error {
		name, err := windows.UTF16PtrFromString(filepath.Join(w.DataDir, "recovery", id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		handle, err = windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return dir.Replace(target, stage, backup)
	}
	receipt, err := w.Save(t.Context(), SaveInput{node.ID, readNote(t, w, node).Revision, "after", 1, id, ""})
	if handle != 0 {
		if closeErr := windows.CloseHandle(handle); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	w, err = Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := w.CollectRecovery()
	if err != nil || len(snapshot.Uncertain) != 0 {
		t.Fatalf("confirmed save is blocked: %+v, %v", snapshot, err)
	}
	node, err = w.lookup(node.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Save(t.Context(), SaveInput{node.ID, receipt.Revision, "later", 2, uuid.NewString(), ""}); err != nil {
		t.Fatal(err)
	}
}

func TestAttachmentAndExclusiveCreate(t *testing.T) {
	w, node := workspace(t, "# Note")
	req := CreateInput{w.RootID, "Новая", uuid.NewString()}
	newNode, err := w.Create(t.Context(), req, false)
	if err != nil || newNode.Path != "Новая.md" {
		t.Fatalf("creation failed: %+v, %v", newNode, err)
	}
	req.OperationID = uuid.NewString()
	if _, err := w.Create(t.Context(), req, false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("duplicate must fail: %v", err)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ImportImage(t.Context(), node.ID, pngData.Bytes()[:20]); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("corrupt image accepted: %v", err)
	}
	image, err := w.ImportImage(t.Context(), node.ID, pngData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(image.Link, "98%20") {
		t.Fatalf("wrong link: %s", image.Link)
	}
	resource, err := w.Resolve(node.ID, image.Link)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := w.ReadAsset(resource.ID, "")
	if err != nil || asset.MIME != "image/png" || asset.Width != 1 {
		t.Fatalf("wrong asset: %+v, %v", asset, err)
	}
}
