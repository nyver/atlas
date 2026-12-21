//go:build windows

package editorwindow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testHandler struct {
	mu     sync.Mutex
	hello  Hello
	calls  atomic.Int32
	change ChangeBatch
}

func (h *testHandler) Attach(hello Hello) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hello = hello
	return nil
}

func (h *testHandler) ApplyChange(change ChangeBatch) Ack {
	h.calls.Add(1)
	h.mu.Lock()
	h.change = change
	h.mu.Unlock()
	return Ack{WindowID: change.WindowID, DocumentID: change.DocumentID, ActionID: change.ActionID,
		EditSeq: change.EditSeq + 1, Accepted: true}
}

func (h *testHandler) Snapshot(request SnapshotRequest) Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return Snapshot{WindowID: h.hello.WindowID, DocumentID: h.hello.DocumentID, Revision: h.hello.Revision, Text: h.hello.Text}
}

func TestMain(m *testing.M) {
	for _, arg := range os.Args[1:] {
		if arg == Mode {
			ctx, cancel := context.WithCancel(context.Background())
			err := RunChildFromParent(ctx, &MemoryHandler{})
			cancel()
			if err != nil {
				fmt.Fprintln(os.Stderr, "child:", err)
				os.Exit(1)
			}
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

func testHello() Hello {
	return Hello{
		Token: "0123456789abcdef-token", WindowID: "win-1", SessionID: "session-1",
		DocumentID: "doc-1", FileID: "file-1", Path: "Заметки/Тест.md", Title: "Тест",
		Revision: "rev-1", Text: "Привет, мир",
	}
}

func TestChildRefusesWithoutParentChannel(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = null, null
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()
	if err := RunChildFromParent(context.Background(), &MemoryHandler{}); !errors.Is(err, ErrNoParent) {
		t.Fatalf("expected ErrNoParent, got %v", err)
	}
}

func TestChildRejectsForeignWindowID(t *testing.T) {
	childIn, parentIn, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	parentOut, childOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer parentIn.Close()
	defer parentOut.Close()
	handler := &testHandler{}
	done := make(chan error, 1)
	go func() {
		err := RunChild(context.Background(), childIn, childOut, handler)
		_ = childIn.Close()
		_ = childOut.Close()
		done <- err
	}()
	hello := testHello()
	if err := WriteFrame(parentIn, Message{Type: "hello", WindowID: hello.WindowID, Hello: &hello}); err != nil {
		t.Fatal(err)
	}
	ready, err := ReadFrame(parentOut)
	if err != nil || ready.Type != "ready" || ready.Ready == nil || ready.Ready.WindowID != hello.WindowID {
		t.Fatalf("unexpected ready: %+v err=%v", ready, err)
	}
	foreign := ChangeBatch{WindowID: "win-2", DocumentID: hello.DocumentID, ActionID: "a1", EditSeq: 0,
		Changes: []EditSpan{{From: 0, To: 0, Text: "x"}}}
	if err := WriteFrame(parentIn, Message{Type: "change", WindowID: foreign.WindowID, Change: &foreign}); err != nil {
		t.Fatal(err)
	}
	ack, err := ReadFrame(parentOut)
	if err != nil || ack.Type != "ack" || ack.Ack == nil || ack.Ack.Accepted || ack.Ack.Reason != "foreign" {
		t.Fatalf("expected rejected ack, got %+v err=%v", ack, err)
	}
	if err := <-done; !errors.Is(err, ErrForeignID) {
		t.Fatalf("expected ErrForeignID, got %v", err)
	}
	if handler.calls.Load() != 0 {
		t.Fatal("foreign message reached the handler")
	}
}

func TestChildRejectsForeignDocumentID(t *testing.T) {
	childIn, parentIn, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	parentOut, childOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer parentIn.Close()
	defer parentOut.Close()
	handler := &testHandler{}
	done := make(chan error, 1)
	go func() {
		err := RunChild(context.Background(), childIn, childOut, handler)
		_ = childIn.Close()
		_ = childOut.Close()
		done <- err
	}()
	hello := testHello()
	if err := WriteFrame(parentIn, Message{Type: "hello", WindowID: hello.WindowID, Hello: &hello}); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFrame(parentOut); err != nil {
		t.Fatal(err)
	}
	change := ChangeBatch{WindowID: hello.WindowID, DocumentID: "doc-other", ActionID: "a1", EditSeq: 0}
	if err := WriteFrame(parentIn, Message{Type: "change", WindowID: hello.WindowID, Change: &change}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrForeignID) {
		t.Fatalf("expected ErrForeignID, got %v", err)
	}
	if handler.calls.Load() != 0 {
		t.Fatal("foreign document message reached the handler")
	}
}

func TestChannelRejectsOversizedFrames(t *testing.T) {
	var header [4]byte
	header[0], header[1], header[2], header[3] = 0x01, 0x00, 0x00, 0x00 // MaxFrame + 1
	if _, err := ReadFrame(strings.NewReader(string(header[:]))); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected ErrLimit, got %v", err)
	}
	if err := WriteFrame(io.Discard, Message{Type: "state", WindowID: "w", State: &Snapshot{Text: strings.Repeat("x", MaxFrame)}}); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected ErrLimit writing oversized frame, got %v", err)
	}
}

func TestSendReportsFullBoundedQueue(t *testing.T) {
	p := &Process{
		windowID: "win-1",
		queue:    make(chan Message, 1),
		stopCh:   make(chan struct{}),
		done:     make(chan struct{}),
	}
	p.queue <- Message{Type: "ping", WindowID: "win-1"}
	if err := p.Send(context.Background(), Message{Type: "change", WindowID: "win-1",
		Change: &ChangeBatch{WindowID: "win-1"}}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}
	if err := p.Send(context.Background(), Message{Type: "change", WindowID: "win-2"}); !errors.Is(err, ErrForeignID) {
		t.Fatalf("expected ErrForeignID, got %v", err)
	}
}

func TestParentChildProtocolAndStopOnClose(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns a child process")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	hello := testHello()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	process, err := Start(ctx, exe, hello)
	if err != nil {
		t.Fatalf("start child: %v stderr=%s", err, processStderr(process))
	}
	change := ChangeBatch{WindowID: hello.WindowID, DocumentID: hello.DocumentID, ActionID: "a1",
		EditSeq: 0, Changes: []EditSpan{{From: 0, To: 6, Text: "Пока"}}}
	if err := process.Send(ctx, Message{Type: "change", Change: &change}); err != nil {
		t.Fatalf("send change: %v", err)
	}
	ack, err := process.Receive(ctx)
	if err != nil || ack.Type != "ack" || ack.Ack == nil || !ack.Ack.Accepted || ack.Ack.EditSeq != 1 {
		t.Fatalf("unexpected ack: %+v err=%v", ack, err)
	}
	request := SnapshotRequest{WindowID: hello.WindowID, DocumentID: hello.DocumentID}
	if err := process.Send(ctx, Message{Type: "snapshot", Snapshot: &request}); err != nil {
		t.Fatalf("send snapshot: %v", err)
	}
	state, err := process.Receive(ctx)
	if err != nil || state.Type != "state" || state.State == nil || state.State.Text != "Пока, мир" {
		text := "<nil>"
		if state.State != nil {
			text = state.State.Text
		}
		t.Fatalf("unexpected state: %q err=%v", text, err)
	}
	started := time.Now()
	process.Stop()
	if elapsed := time.Since(started); elapsed > stopGrace {
		t.Fatalf("child did not stop cooperatively, took %v", elapsed)
	}
	select {
	case <-process.Done():
	default:
		t.Fatal("child process is still running after Stop")
	}
	if _, err := process.Receive(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed after stop, got %v", err)
	}
}

func processStderr(p *Process) string {
	if p == nil {
		return ""
	}
	return p.Stderr()
}
