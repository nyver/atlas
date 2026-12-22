package app

import (
	"context"
	"sync"
	"testing"
	"time"

	"atlas/internal/editorwindow"
	"atlas/internal/testutil"
)

type fakeEditorWindowProcess struct {
	sent     chan editorwindow.Message
	incoming chan editorwindow.Message
	stopped  chan struct{}
	stopOnce sync.Once
}

func newFakeEditorWindowProcess() *fakeEditorWindowProcess {
	return &fakeEditorWindowProcess{sent: make(chan editorwindow.Message, 8),
		incoming: make(chan editorwindow.Message, 8), stopped: make(chan struct{})}
}

func (f *fakeEditorWindowProcess) Send(ctx context.Context, message editorwindow.Message) error {
	select {
	case <-f.stopped:
		return editorwindow.ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	case f.sent <- message:
		return nil
	}
}

func (f *fakeEditorWindowProcess) Receive(ctx context.Context) (editorwindow.Message, error) {
	select {
	case <-f.stopped:
		return editorwindow.Message{}, editorwindow.ErrClosed
	case <-ctx.Done():
		return editorwindow.Message{}, ctx.Err()
	case message := <-f.incoming:
		return message, nil
	}
}

func (f *fakeEditorWindowProcess) Stop() {
	f.stopOnce.Do(func() { close(f.stopped) })
}

func (f *fakeEditorWindowProcess) isStopped() bool {
	select {
	case <-f.stopped:
		return true
	default:
		return false
	}
}

func TestEditorWindowBridgeRelayValidationAndClose(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	events := make(chan EditorWindowEvent, 16)
	SetEditorWindowPublisher(a, func(event EditorWindowEvent) { events <- event })
	process := newFakeEditorWindowProcess()
	var hello editorwindow.Hello
	a.startEditorWindow = func(_ context.Context, exe string, h editorwindow.Hello) (editorWindowProcess, error) {
		if exe == "" {
			t.Fatal("executable path is empty")
		}
		hello = h
		return process, nil
	}
	first := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{first.SessionID}
	doc := require(t, a.ReadFile(FileRequest{ref, first.InitialFileID}))

	if res := a.OpenEditorWindow(OpenEditorWindowRequest{SessionRef: ref, FileID: doc.FileID,
		Revision: "sha256:wrong", Text: doc.Text}); res.OK || res.Error == nil || res.Error.Code != "SOURCE_CHANGED" {
		t.Fatalf("stale revision was not rejected: %+v", res)
	}
	info := require(t, a.OpenEditorWindow(OpenEditorWindowRequest{SessionRef: ref, FileID: doc.FileID,
		Revision: doc.Revision, Text: "изменённый буфер", EditSeq: 7}))
	if info.WindowID == "" || info.DocumentID == "" || info.SessionID != first.SessionID ||
		info.Path != doc.Path || info.FileID != doc.FileID || info.Revision != doc.Revision {
		t.Fatalf("unexpected window info: %+v", info)
	}
	if hello.EditSeq != 7 || !hello.Dirty || hello.Token == "" || hello.WindowID != info.WindowID || hello.DocumentID != info.DocumentID ||
		hello.SessionID != first.SessionID || hello.Text != "изменённый буфер" || hello.Path != doc.Path {
		t.Fatalf("unexpected hello binding: %+v", hello)
	}

	change := &editorwindow.ChangeBatch{WindowID: info.WindowID, DocumentID: info.DocumentID,
		ActionID: "a1", EditSeq: 0, Changes: []editorwindow.EditSpan{{From: 0, To: 0, Text: "x"}}}
	process.incoming <- editorwindow.Message{Type: "change", WindowID: info.WindowID, Change: change}
	event := waitEditorEvent(t, events)
	if event.Topic != "editorwindow.change" || event.WindowID != info.WindowID ||
		event.DocumentID != info.DocumentID || event.ActionID != "a1" || event.Change == nil ||
		len(event.Change.Changes) != 1 {
		t.Fatalf("unexpected change event: %+v", event)
	}

	// A reply bound to another window or document is rejected.
	foreign := a.ReplyEditorWindow(EditorWindowReply{SessionRef: ref, WindowID: "other", DocumentID: info.DocumentID,
		ActionID: "a1", Ack: &editorwindow.Ack{ActionID: "a1", Accepted: true}})
	if foreign.OK || foreign.Error == nil || foreign.Error.Code != "EDITOR_WINDOW_INVALID" {
		t.Fatalf("foreign window reply was accepted: %+v", foreign)
	}
	wrongDoc := a.ReplyEditorWindow(EditorWindowReply{SessionRef: ref, WindowID: info.WindowID, DocumentID: "other",
		ActionID: "a1", Ack: &editorwindow.Ack{ActionID: "a1", Accepted: true}})
	if wrongDoc.OK || wrongDoc.Error == nil || wrongDoc.Error.Code != "EDITOR_WINDOW_INVALID" {
		t.Fatalf("foreign document reply was accepted: %+v", wrongDoc)
	}
	wrongAction := a.ReplyEditorWindow(EditorWindowReply{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: info.DocumentID, ActionID: "a2",
		Ack: &editorwindow.Ack{WindowID: info.WindowID, DocumentID: info.DocumentID, ActionID: "a1", Accepted: true}})
	if wrongAction.OK {
		t.Fatal("mismatched action reply was accepted")
	}

	ack := editorwindow.Ack{WindowID: info.WindowID, DocumentID: info.DocumentID, ActionID: "a1", EditSeq: 1, Accepted: true}
	require(t, a.ReplyEditorWindow(EditorWindowReply{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: info.DocumentID, ActionID: "a1", Ack: &ack}))
	sent := waitSent(t, process)
	if sent.Type != "ack" || sent.Ack == nil || sent.Ack.ActionID != "a1" || !sent.Ack.Accepted {
		t.Fatalf("unexpected ack frame: %+v", sent)
	}

	process.incoming <- editorwindow.Message{Type: "snapshot", WindowID: info.WindowID,
		Snapshot: &editorwindow.SnapshotRequest{WindowID: info.WindowID, DocumentID: info.DocumentID,
			ActionID: "s1", AfterSeq: 0}}
	event = waitEditorEvent(t, events)
	if event.Topic != "editorwindow.snapshot" || event.SnapshotRequest == nil || event.ActionID != "s1" {
		t.Fatalf("unexpected snapshot event: %+v", event)
	}
	snapshot := editorwindow.Snapshot{WindowID: info.WindowID, DocumentID: info.DocumentID, ActionID: "s1",
		Revision: doc.Revision, EditSeq: 0, Text: doc.Text}
	require(t, a.ReplyEditorWindow(EditorWindowReply{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: info.DocumentID, ActionID: "s1", Snapshot: &snapshot}))
	sent = waitSent(t, process)
	if sent.Type != "state" || sent.State == nil || sent.State.ActionID != "s1" || sent.State.Text != doc.Text {
		t.Fatalf("unexpected state frame: %+v", sent)
	}

	process.incoming <- editorwindow.Message{Type: "history", WindowID: info.WindowID,
		History: &editorwindow.HistoryRequest{WindowID: info.WindowID, DocumentID: info.DocumentID,
			ActionID: "h1", Direction: "undo"}}
	event = waitEditorEvent(t, events)
	if event.Topic != "editorwindow.history" || event.Direction != "undo" || event.ActionID != "h1" {
		t.Fatalf("unexpected history event: %+v", event)
	}
	process.incoming <- editorwindow.Message{Type: "save", WindowID: info.WindowID,
		Save: &editorwindow.SaveRequest{WindowID: info.WindowID, DocumentID: info.DocumentID, ActionID: "save1"}}
	event = waitEditorEvent(t, events)
	if event.Topic != "editorwindow.save" || event.SaveRequest == nil || event.ActionID != "save1" {
		t.Fatalf("unexpected save event: %+v", event)
	}
	saveReply := editorwindow.SaveResult{WindowID: info.WindowID, DocumentID: info.DocumentID,
		ActionID: "save1", Revision: doc.Revision, EditSeq: 1, Saved: true}
	require(t, a.ReplyEditorWindow(EditorWindowReply{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: info.DocumentID, ActionID: "save1", SaveResult: &saveReply}))
	sent = waitSent(t, process)
	if sent.Type != "saveResult" || sent.SaveResult == nil || !sent.SaveResult.Saved {
		t.Fatalf("unexpected save result frame: %+v", sent)
	}

	require(t, a.PushEditorWindowState(EditorWindowPush{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: info.DocumentID, Snapshot: editorwindow.Snapshot{Revision: doc.Revision, Text: "новый"}}))
	sent = waitSent(t, process)
	if sent.Type != "state" || sent.State == nil || sent.State.Text != "новый" || sent.State.ActionID != "" {
		t.Fatalf("unexpected pushed state: %+v", sent)
	}
	badPush := a.PushEditorWindowState(EditorWindowPush{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: "other", Snapshot: editorwindow.Snapshot{Text: "x"}})
	if badPush.OK || badPush.Error == nil || badPush.Error.Code != "EDITOR_WINDOW_INVALID" {
		t.Fatalf("foreign push was accepted: %+v", badPush)
	}

	if res := a.RequestEditorWindowInput(EditorWindowInputRequest{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: info.DocumentID, ActionID: "", Reason: "save"}); res.OK {
		t.Fatal("empty input action was accepted")
	}
	if res := a.RequestEditorWindowInput(EditorWindowInputRequest{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: "other", ActionID: "settle1", Reason: "save"}); res.OK || res.Error == nil ||
		res.Error.Code != "EDITOR_WINDOW_INVALID" {
		t.Fatalf("foreign input request was accepted: %+v", res)
	}
	require(t, a.RequestEditorWindowInput(EditorWindowInputRequest{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: info.DocumentID, ActionID: "settle1", Reason: "save"}))
	sent = waitSent(t, process)
	if sent.Type != "inputRequest" || sent.InputRequest == nil || sent.InputRequest.ActionID != "settle1" ||
		sent.InputRequest.WindowID != info.WindowID || sent.InputRequest.DocumentID != info.DocumentID {
		t.Fatalf("unexpected input request frame: %+v", sent)
	}
	process.incoming <- editorwindow.Message{Type: "inputState", WindowID: info.WindowID,
		InputState: &editorwindow.InputState{WindowID: info.WindowID, DocumentID: info.DocumentID,
			ActionID: "settle1", Revision: doc.Revision, EditSeq: 1, Dirty: false}}
	event = waitEditorEvent(t, events)
	if event.Topic != "editorwindow.inputstate" || event.ActionID != "settle1" ||
		event.InputState == nil || event.InputState.Conflict || event.InputState.Error != "" {
		t.Fatalf("unexpected input state event: %+v", event)
	}
	process.incoming <- editorwindow.Message{Type: "inputState", WindowID: info.WindowID,
		InputState: &editorwindow.InputState{WindowID: info.WindowID, DocumentID: info.DocumentID,
			ActionID: "settle2", Conflict: true}}
	event = waitEditorEvent(t, events)
	if event.Topic != "editorwindow.inputstate" || event.InputState == nil || !event.InputState.Conflict {
		t.Fatalf("conflict input state was not published: %+v", event)
	}
	process.incoming <- editorwindow.Message{Type: "geometry", WindowID: info.WindowID,
		Geometry: &editorwindow.Geometry{WindowID: info.WindowID, DocumentID: info.DocumentID,
			X: 120, Y: 80, Width: 1000, Height: 720, Maximized: true}}
	event = waitEditorEvent(t, events)
	if event.Topic != "editorwindow.geometry" || event.Geometry == nil || event.Geometry.X != 120 ||
		event.Geometry.Width != 1000 || !event.Geometry.Maximized {
		t.Fatalf("geometry event was not published: %+v", event)
	}

	require(t, a.CloseEditorWindow(EditorWindowRequest{SessionRef: ref, WindowID: info.WindowID}))
	if !process.isStopped() {
		t.Fatal("child process was not stopped on close")
	}
	closed := waitEditorEvent(t, events)
	if closed.Topic != "editorwindow.closed" || closed.WindowID != info.WindowID {
		t.Fatalf("unexpected closed event: %+v", closed)
	}
	if res := a.PushEditorWindowState(EditorWindowPush{SessionRef: ref, WindowID: info.WindowID,
		DocumentID: info.DocumentID, Snapshot: editorwindow.Snapshot{}}); res.OK {
		t.Fatal("closed window still accepted pushes")
	}

	// Opening and closing the vault stops any remaining child window.
	second := newFakeEditorWindowProcess()
	a.startEditorWindow = func(context.Context, string, editorwindow.Hello) (editorWindowProcess, error) {
		return second, nil
	}
	info2 := require(t, a.OpenEditorWindow(OpenEditorWindowRequest{SessionRef: ref, FileID: doc.FileID,
		Revision: doc.Revision, Text: doc.Text}))
	require(t, a.CloseVault(ref))
	if !second.isStopped() {
		t.Fatal("session shutdown did not stop the child window")
	}
	_ = info2
}

func TestEditorWindowRejectsForeignInputState(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	events := make(chan EditorWindowEvent, 8)
	SetEditorWindowPublisher(a, func(event EditorWindowEvent) { events <- event })
	process := newFakeEditorWindowProcess()
	a.startEditorWindow = func(context.Context, string, editorwindow.Hello) (editorWindowProcess, error) {
		return process, nil
	}
	first := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{first.SessionID}
	doc := require(t, a.ReadFile(FileRequest{ref, first.InitialFileID}))
	info := require(t, a.OpenEditorWindow(OpenEditorWindowRequest{SessionRef: ref, FileID: doc.FileID,
		Revision: doc.Revision, Text: doc.Text}))
	process.incoming <- editorwindow.Message{Type: "inputState", WindowID: info.WindowID,
		InputState: &editorwindow.InputState{WindowID: info.WindowID, DocumentID: "other", ActionID: "bad"}}
	select {
	case event := <-events:
		t.Fatalf("foreign input state was published: %+v", event)
	case <-time.After(200 * time.Millisecond):
	}
	select {
	case <-process.stopped:
	default:
		t.Fatal("foreign input state did not stop the child window")
	}
}

func waitEditorEvent(t *testing.T, events <-chan EditorWindowEvent) EditorWindowEvent {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for editor window event")
		return EditorWindowEvent{}
	}
}

func waitSent(t *testing.T, process *fakeEditorWindowProcess) editorwindow.Message {
	t.Helper()
	select {
	case message := <-process.sent:
		return message
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for frame sent to the child window")
		return editorwindow.Message{}
	}
}
