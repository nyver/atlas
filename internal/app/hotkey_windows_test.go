package app

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"atlas/internal/platform"
	"atlas/internal/testutil"
	"atlas/internal/vault"
)

type fakeHotkey struct {
	mu      sync.Mutex
	current string
	log     []string
	closed  bool
	onPress func()
	fail    map[string]error
}

func (f *fakeHotkey) Set(value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, value)
	if err := f.fail[value]; err != nil {
		return err
	}
	f.current = value
	return nil
}

func (f *fakeHotkey) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, "<close>")
	f.current = ""
	f.closed = true
}

func (f *fakeHotkey) setFailure(value string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail[value] = err
}

func (f *fakeHotkey) state() (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current, f.closed
}

func (f *fakeHotkey) press() {
	f.mu.Lock()
	callback := f.onPress
	f.mu.Unlock()
	if callback != nil {
		callback()
	}
}

type fakeHotkeyPool struct {
	mu    sync.Mutex
	fail  map[string]error
	items []*fakeHotkey
}

func (p *fakeHotkeyPool) install(a *App) {
	a.newHotkeys = func(onPress func()) hotkeyRegistrar {
		p.mu.Lock()
		defer p.mu.Unlock()
		failures := make(map[string]error, len(p.fail))
		for key, value := range p.fail {
			failures[key] = value
		}
		item := &fakeHotkey{onPress: onPress, fail: failures}
		p.items = append(p.items, item)
		return item
	}
}

func (p *fakeHotkeyPool) item(index int) *fakeHotkey {
	p.mu.Lock()
	defer p.mu.Unlock()
	if index >= len(p.items) {
		return nil
	}
	return p.items[index]
}

func TestHotkeySettingsConflictRollbackDisableAndSwitch(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	writeNotesFile(t, filepath.Join(root, "base.md"), "base\n")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	pool := &fakeHotkeyPool{}
	pool.install(a)
	events := []CaptureHotkeyEvent{}
	SetHotkeyPublisher(a, func(event CaptureHotkeyEvent) { events = append(events, event) })
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	first := pool.item(0)
	if first == nil {
		t.Fatal("hotkey handler was not created")
	}

	view := require(t, a.NotesSettings(ref))
	if view.Settings != vault.DefaultNotesSettings() || view.Hotkey.Registered || view.Hotkey.Configured != "" {
		t.Fatalf("initial hotkey view: %+v", view)
	}
	updated := require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "ctrl+alt+shift+n",
	}))
	if updated.Settings.Hotkey != "Ctrl+Alt+Shift+N" || updated.Hotkey.Configured != "Ctrl+Alt+Shift+N" ||
		!updated.Hotkey.Registered || updated.Hotkey.Problem != nil {
		t.Fatalf("registered hotkey view: %+v", updated)
	}
	if current, _ := first.state(); current != "Ctrl+Alt+Shift+N" {
		t.Fatalf("handler current = %q", current)
	}
	// Changing the combination keeps the handler on the same owner.
	changed := require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+Alt+Shift+M",
	}))
	if !changed.Hotkey.Registered || changed.Hotkey.Configured != "Ctrl+Alt+Shift+M" {
		t.Fatalf("changed hotkey view: %+v", changed)
	}
	if current, _ := first.state(); current != "Ctrl+Alt+Shift+M" {
		t.Fatalf("handler after change = %q", current)
	}

	// A registration conflict preserves the previous working registration and setting.
	first.setFailure("Ctrl+Alt+Shift+X", platform.ErrHotkeyConflict)
	expectCode(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+Alt+Shift+X",
	}), "HOTKEY_CONFLICT")
	if current, _ := first.state(); current != "Ctrl+Alt+Shift+M" {
		t.Fatalf("conflict lost working registration: %q", current)
	}
	persisted, err := vault.ReadNotesSettings(a.current.vault.DataDir)
	if err != nil || persisted.Hotkey != "Ctrl+Alt+Shift+M" {
		t.Fatalf("conflict changed persisted setting: %+v, %v", persisted, err)
	}
	afterConflict := require(t, a.NotesSettings(ref))
	if !afterConflict.Hotkey.Registered || afterConflict.Hotkey.Configured != "Ctrl+Alt+Shift+M" || afterConflict.Hotkey.Problem != nil {
		t.Fatalf("status after conflict: %+v", afterConflict)
	}

	// A settings write failure rolls back the freshly registered combination.
	originalWrite := a.writeNotesSettings
	a.writeNotesSettings = func(string, vault.NotesSettings) error { return errors.New("disk full") }
	rolledBack := a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+Alt+Shift+R",
	})
	a.writeNotesSettings = originalWrite
	if rolledBack.OK || rolledBack.Error == nil {
		t.Fatalf("settings write failure accepted: %+v", rolledBack)
	}
	if current, _ := first.state(); current != "Ctrl+Alt+Shift+M" {
		t.Fatalf("write failure did not roll back: %q", current)
	}
	persisted, err = vault.ReadNotesSettings(a.current.vault.DataDir)
	if err != nil || persisted.Hotkey != "Ctrl+Alt+Shift+M" {
		t.Fatalf("write failure changed persisted setting: %+v, %v", persisted, err)
	}
	afterRollback := require(t, a.NotesSettings(ref))
	if !afterRollback.Hotkey.Registered || afterRollback.Hotkey.Configured != "Ctrl+Alt+Shift+M" || afterRollback.Hotkey.Problem != nil {
		t.Fatalf("status after rollback: %+v", afterRollback)
	}

	// Disabling releases the registration.
	disabled := require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
	}))
	if disabled.Hotkey.Registered || disabled.Hotkey.Configured != "" || disabled.Settings.Hotkey != "" {
		t.Fatalf("disabled hotkey view: %+v", disabled)
	}
	if current, _ := first.state(); current != "" {
		t.Fatalf("disable left registration: %q", current)
	}

	// Rollback from an empty previous setting disables the candidate again.
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
	}))
	a.writeNotesSettings = func(string, vault.NotesSettings) error { return errors.New("disk full") }
	failedFromEmpty := a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+Alt+Shift+R",
	})
	a.writeNotesSettings = originalWrite
	if failedFromEmpty.OK {
		t.Fatal("write failure from empty setting accepted")
	}
	if current, _ := first.state(); current != "" {
		t.Fatalf("rollback from empty left registration: %q", current)
	}

	// Switching profiles closes the old handler and releases its callback.
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+Alt+Shift+Q",
	}))
	dialogs := &testDialogs{directory: root}
	a.dialogs = dialogs
	second := require(t, a.ChooseVault(ChooseRequest{})).Session
	secondRef := SessionRef{second.SessionID}
	if _, closed := first.state(); !closed {
		t.Fatal("old hotkey handler was not closed on profile switch")
	}
	eventsBefore := len(events)
	first.press()
	if len(events) != eventsBefore {
		t.Fatal("closed session hotkey callback published an event")
	}
	expectCode(t, a.NotesSettings(ref), "SESSION_CLOSED")
	secondHandler := pool.item(1)
	if secondHandler == nil {
		t.Fatal("second session has no hotkey handler")
	}
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: secondRef, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+Alt+Shift+Q",
	}))
	if current, _ := secondHandler.state(); current != "Ctrl+Alt+Shift+Q" {
		t.Fatalf("second session registration: %q", current)
	}
	require(t, a.CloseVault(secondRef))
	if _, closed := secondHandler.state(); !closed {
		t.Fatal("hotkey handler not closed with vault")
	}
}

func TestHotkeyActivationConflictKeepsSessionAndShowsStatus(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	writeNotesFile(t, filepath.Join(root, "base.md"), "base\n")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	firstPool := &fakeHotkeyPool{}
	firstPool.install(a)
	t.Cleanup(func() { Shutdown(a) })
	first := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{first.SessionID}
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+Alt+Q",
	}))
	require(t, a.CloseVault(ref))

	conflictPool := &fakeHotkeyPool{fail: map[string]error{"Ctrl+Alt+Q": platform.ErrHotkeyConflict}}
	conflictPool.install(a)
	reopened := require(t, a.OpenRecent(RecentRequest{VaultID: first.VaultID})).Session
	newRef := SessionRef{reopened.SessionID}
	view := require(t, a.NotesSettings(newRef))
	if view.Settings.Hotkey != "Ctrl+Alt+Q" || view.Hotkey.Registered || view.Hotkey.Configured != "Ctrl+Alt+Q" ||
		view.Hotkey.Problem == nil || view.Hotkey.Problem.Code != "HOTKEY_CONFLICT" {
		t.Fatalf("activation conflict status: %+v", view)
	}
	// The base remains usable and another combination can be assigned.
	fixed := require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: newRef, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+Alt+W",
	}))
	if !fixed.Hotkey.Registered || fixed.Hotkey.Configured != "Ctrl+Alt+W" || fixed.Hotkey.Problem != nil {
		t.Fatalf("recovered hotkey status: %+v", fixed)
	}
}

func TestHotkeyCallbacksPendingSnapshotAndAcknowledge(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	writeNotesFile(t, filepath.Join(root, "base.md"), "base\n")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	pool := &fakeHotkeyPool{}
	pool.install(a)
	events := []CaptureHotkeyEvent{}
	SetHotkeyPublisher(a, func(event CaptureHotkeyEvent) { events = append(events, event) })
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	handler := pool.item(0)
	foreign := SessionRef{"other-session"}

	if call := require(t, a.CaptureCall(ref)); call.Pending || call.SessionID != "" || call.Seq != 0 {
		t.Fatalf("initial pending call: %+v", call)
	}
	handler.press()
	if len(events) != 1 || events[0] != (CaptureHotkeyEvent{SessionID: opened.SessionID, Seq: 1}) {
		t.Fatalf("first hotkey event: %+v", events)
	}
	call := require(t, a.CaptureCall(ref))
	if !call.Pending || call.SessionID != opened.SessionID || call.Seq != 1 {
		t.Fatalf("pending call snapshot: %+v", call)
	}
	handler.press()
	if len(events) != 2 || events[1].Seq != 2 {
		t.Fatalf("second hotkey event: %+v", events)
	}
	if latest := require(t, a.CaptureCall(ref)); !latest.Pending || latest.Seq != 2 {
		t.Fatalf("latest pending call: %+v", latest)
	}
	// Acknowledging an older call does not drop a newer pending one.
	require(t, a.AcknowledgeCapture(AcknowledgeCaptureRequest{SessionRef: ref, Seq: 1}))
	if latest := require(t, a.CaptureCall(ref)); !latest.Pending || latest.Seq != 2 {
		t.Fatalf("older acknowledge cleared newer call: %+v", latest)
	}
	require(t, a.AcknowledgeCapture(AcknowledgeCaptureRequest{SessionRef: ref, Seq: 2}))
	if cleared := require(t, a.CaptureCall(ref)); cleared.Pending {
		t.Fatalf("acknowledged call stayed pending: %+v", cleared)
	}
	expectCode(t, a.CaptureCall(foreign), "SESSION_CLOSED")
	expectCode(t, a.AcknowledgeCapture(AcknowledgeCaptureRequest{SessionRef: foreign, Seq: 1}), "SESSION_CLOSED")

	// Late callbacks and snapshots from a closed session are ignored.
	oldSession := ref
	require(t, a.CloseVault(ref))
	eventsBefore := len(events)
	handler.press()
	if len(events) != eventsBefore {
		t.Fatal("late hotkey event published for closed session")
	}
	expectCode(t, a.CaptureCall(oldSession), "SESSION_CLOSED")
	require(t, a.OpenRecent(RecentRequest{VaultID: opened.VaultID}))
	nextHandler := pool.item(1)
	nextHandler.press()
	if len(events) != eventsBefore+1 || events[len(events)-1].SessionID == opened.SessionID || events[len(events)-1].Seq != 1 {
		t.Fatalf("new session hotkey event: %+v", events)
	}
}
