package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func TestOpenTodayAppCreatesReusesAndRespectsReadOnly(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	writeNotesFile(t, filepath.Join(root, "Заметка.md"), "текст\n")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: "Notes/YYYY/MM/YYYY-MM-DD.md", CaptureDestination: vault.CaptureInbox,
	}))
	expected, err := vault.ResolveDailyPath("Notes/YYYY/MM/YYYY-MM-DD.md", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	opID := uuid.NewString()
	created := require(t, a.OpenToday(OpenTodayRequest{SessionRef: ref, OperationID: opID}))
	if !created.Created || created.Node.Path != expected {
		t.Fatalf("created today: %+v", created)
	}
	replay := require(t, a.OpenToday(OpenTodayRequest{SessionRef: ref, OperationID: opID}))
	if !replay.Created || replay.Node.ID != created.Node.ID || replay.Revision != created.Revision {
		t.Fatalf("replayed today: %+v", replay)
	}
	existing := require(t, a.OpenToday(OpenTodayRequest{SessionRef: ref, OperationID: uuid.NewString()}))
	if existing.Created || existing.Node.ID != created.Node.ID {
		t.Fatalf("existing today: %+v", existing)
	}
	if _, err := os.Stat(filepath.Join(root, expected)); err != nil {
		t.Fatal(err)
	}

	a.mu.Lock()
	a.current.gitUnsafe = true
	a.mu.Unlock()
	readOnlyExisting := require(t, a.OpenToday(OpenTodayRequest{SessionRef: ref, OperationID: uuid.NewString()}))
	if readOnlyExisting.Created || readOnlyExisting.Node.ID != created.Node.ID {
		t.Fatalf("read-only existing today: %+v", readOnlyExisting)
	}
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: "Other/YYYY-MM-DD.md", CaptureDestination: vault.CaptureInbox,
	}))
	expectCode(t, a.OpenToday(OpenTodayRequest{SessionRef: ref, OperationID: uuid.NewString()}), "GIT_UNCERTAIN")
	if _, err := os.Stat(filepath.Join(root, "Other")); !os.IsNotExist(err) {
		t.Fatalf("read-only creation changed vault: %v", err)
	}
	a.mu.Lock()
	a.current.gitUnsafe = false
	a.mu.Unlock()
	other := require(t, a.OpenToday(OpenTodayRequest{SessionRef: ref, OperationID: uuid.NewString()}))
	if !other.Created || filepath.Dir(other.Node.Path) != "Other" {
		t.Fatalf("created other today: %+v", other)
	}
}
