package app

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
	"golang.org/x/sys/windows"
)

func closedProfile(t *testing.T, a *App, dialog *testDialogs, root string) (RecentRequest, string) {
	t.Helper()
	dialog.directory = root
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	doc := require(t, a.ReadFile(FileRequest{ref, opened.InitialFileID}))
	require(t, a.PutDraft(PutDraftRequest{SessionRef: ref, DraftInput: vault.DraftInput{
		FileID: doc.FileID, BaseRevision: doc.Revision, Text: "Черновик A8", EditSeq: 1,
	}}))
	require(t, a.CloseVault(ref))
	return RecentRequest{opened.VaultID}, filepath.Join(a.profiles.Home, "vaults", opened.VaultID)
}

func TestForgetPreviewRequiresCurrentConsent(t *testing.T) {
	dialog := &testDialogs{}
	a := New(t.Context(), testutil.TempProfile(t), dialog, false)
	root := fixture(t)
	profile, _ := closedProfile(t, a, dialog, root)
	if response := a.PreviewForget(RecentRequest{VaultID: "..\\.."}); response.OK {
		t.Fatal("unregistered id accepted")
	}
	preview := require(t, a.PreviewForget(profile))
	if !slices.Equal(preview.Drafts, []string{"00 Главная.md"}) {
		t.Fatalf("preview did not include draft: %+v", preview)
	}
	request := ForgetRequest{profile.VaultID, preview.ConfirmationID}
	if response := a.ForgetVault(ForgetRequest{VaultID: uuid.NewString(), ConfirmationID: preview.ConfirmationID}); response.OK {
		t.Fatal("consent applied to another profile")
	}
	require(t, a.CancelForget(request))
	if a.ForgetVault(request).OK {
		t.Fatal("used cancelled consent")
	}
	request.ConfirmationID = require(t, a.PreviewForget(profile)).ConfirmationID
	opened := require(t, a.OpenRecent(profile)).Session
	if a.PreviewForget(profile).OK {
		t.Fatal("preview accepted an active profile")
	}
	ref := SessionRef{opened.SessionID}
	doc := require(t, a.ReadFile(FileRequest{ref, opened.InitialFileID}))
	require(t, a.PutDraft(PutDraftRequest{SessionRef: ref, DraftInput: vault.DraftInput{
		FileID: doc.FileID, BaseRevision: doc.Revision, Text: "Более свежий черновик", EditSeq: 2,
	}}))
	require(t, a.CloseVault(ref))
	if a.ForgetVault(request).OK {
		t.Fatal("used consent after reopening")
	}
	request.ConfirmationID = require(t, a.PreviewForget(profile)).ConfirmationID
	home := filepath.Join(a.profiles.Home, "vaults", profile.VaultID, "drafts")
	if err := os.WriteFile(filepath.Join(home, "unknown.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if response := a.ForgetVault(request); response.OK || response.Error.Code != "FORGET_STALE" {
		t.Fatalf("changed draft inventory accepted: %+v", response)
	}
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(root, moved); err != nil {
		t.Fatal(err)
	}
	preview = require(t, a.PreviewForget(profile))
	if !slices.Equal(preview.Drafts, []string{"00 Главная.md", "00 Главная.md"}) || preview.Unreadable != 1 {
		t.Fatalf("preview needed original catalogue: %+v", preview)
	}
	request.ConfirmationID = preview.ConfirmationID
	results := make(chan bool, 2)
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() { results <- a.ForgetVault(request).OK })
	}
	group.Wait()
	if <-results == <-results {
		t.Fatal("one token must allow exactly one confirmation")
	}
}

func TestForgetResumesAfterFailures(t *testing.T) {
	home, first, second := testutil.TempProfile(t), fixture(t), fixture(t)
	dialog := &testDialogs{}
	a := New(t.Context(), home, dialog, false)
	profile, files := closedProfile(t, a, dialog, first)
	other, otherFiles := closedProfile(t, a, dialog, second)
	for _, root := range []string{first, second} {
		if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	beforeFirst, beforeSecond, beforeOther := snapshot(t, first), snapshot(t, second), snapshot(t, otherFiles)
	secretPending := true
	removeSecrets := func(id string) error {
		if id != profile.VaultID {
			t.Fatal("other credential targeted")
		}
		if secretPending {
			return errors.New("injected credential failure")
		}
		return nil
	}
	a.removeProfileSecrets = removeSecrets
	blocked := filepath.Join(files, "blocked")
	if err := os.WriteFile(blocked, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	handle := holdForRead(t, blocked)
	preview := require(t, a.PreviewForget(profile))
	res := a.ForgetVault(ForgetRequest{profile.VaultID, preview.ConfirmationID})
	if err := windows.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	partial := require(t, res)
	if partial.Complete || !slices.Equal(partial.Remaining, []string{"files", "credentials"}) {
		t.Fatalf("partial cleanup not reported: %+v", partial)
	}
	a = New(t.Context(), home, dialog, false)
	a.removeProfileSecrets = removeSecrets
	if opened := a.OpenRecent(profile); opened.OK || opened.Error.Code != "FORGET_PENDING" {
		t.Fatalf("pending profile opened: %+v", opened)
	}
	dialog.directory = first
	if opened := a.ChooseVault(ChooseRequest{Rebind: true}); opened.OK || opened.Error.Code != "FORGET_PENDING" {
		t.Fatalf("pending profile opened through picker: %+v", opened)
	}
	preview = require(t, a.PreviewForget(profile))
	if !preview.ForgetPending || !preview.FilesRemain {
		t.Fatalf("missing persisted cleanup state: %+v", preview)
	}
	secretPending = false
	handle = holdForRead(t, filepath.Join(home, "profiles.json"))
	res = a.ForgetVault(ForgetRequest{profile.VaultID, preview.ConfirmationID})
	if err := windows.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	partial = require(t, res)
	if partial.Complete || !slices.Equal(partial.Remaining, []string{"catalogue"}) {
		t.Fatalf("catalogue failure not reported: %+v", partial)
	}
	preview = require(t, a.PreviewForget(profile))
	if !preview.ForgetPending || preview.FilesRemain || !require(t, a.ForgetVault(ForgetRequest{profile.VaultID, preview.ConfirmationID})).Complete {
		t.Fatal("cleanup did not resume after tree removal")
	}
	recent := require(t, a.RecentProfiles())
	if len(recent) != 1 || recent[0].VaultID != other.VaultID || recent[0].ForgetPending {
		t.Fatalf("unexpected remaining profiles: %+v", recent)
	}
	if !maps.Equal(beforeFirst, snapshot(t, first)) || !maps.Equal(beforeSecond, snapshot(t, second)) ||
		!maps.Equal(beforeOther, snapshot(t, otherFiles)) {
		t.Fatal("cleanup changed originals or another profile")
	}
}

func TestForgetRejectsReplacedServiceDirectory(t *testing.T) {
	dialog := &testDialogs{}
	a := New(t.Context(), testutil.TempProfile(t), dialog, false)
	root := fixture(t)
	profile, files := closedProfile(t, a, dialog, root)
	preview := require(t, a.PreviewForget(profile))
	before := snapshot(t, root)
	if err := os.Rename(files, files+"-old"); err != nil {
		t.Fatal(err)
	}
	junction(t, files, root)
	if response := a.ForgetVault(ForgetRequest{profile.VaultID, preview.ConfirmationID}); response.OK {
		t.Fatal("accepted junction replacing the service directory")
	}
	if !maps.Equal(before, snapshot(t, root)) {
		t.Fatal("cleanup followed the junction")
	}
}

func holdForRead(t *testing.T, path string) windows.Handle {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return handle
}
