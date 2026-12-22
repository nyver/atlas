//go:build windows

package editorwindow

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

// Handler receives narrow editor window operations after the parent handshake
// and binding validation.
type Handler interface {
	Attach(Hello) error
	ApplyChange(ChangeBatch) Ack
	Snapshot(SnapshotRequest) Snapshot
}

// MemoryHandler is the minimal local editor state used before the Wails bridge
// of the child window is connected. It only keeps the document bound by the
// parent hello.
type MemoryHandler struct {
	mu       sync.Mutex
	hello    Hello
	text     string
	editSeq  uint64
	revision string
}

func (h *MemoryHandler) Attach(hello Hello) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hello = hello
	h.text = hello.Text
	h.revision = hello.Revision
	h.editSeq = hello.EditSeq
	return nil
}

func (h *MemoryHandler) ApplyChange(change ChangeBatch) Ack {
	h.mu.Lock()
	defer h.mu.Unlock()
	if change.EditSeq != h.editSeq {
		return Ack{WindowID: change.WindowID, DocumentID: change.DocumentID, ActionID: change.ActionID,
			EditSeq: h.editSeq, Accepted: false, Reason: "stale", Text: h.text}
	}
	updated, err := ApplySpans(h.text, change.Changes)
	if err != nil {
		return Ack{WindowID: change.WindowID, DocumentID: change.DocumentID, ActionID: change.ActionID,
			EditSeq: h.editSeq, Accepted: false, Reason: "range", Text: h.text}
	}
	h.text = updated
	h.editSeq++
	return Ack{WindowID: change.WindowID, DocumentID: change.DocumentID, ActionID: change.ActionID,
		EditSeq: h.editSeq, Accepted: true}
}

func (h *MemoryHandler) Snapshot(request SnapshotRequest) Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return Snapshot{WindowID: h.hello.WindowID, DocumentID: h.hello.DocumentID, Revision: h.revision,
		EditSeq: h.editSeq, Dirty: h.hello.Dirty || h.editSeq != h.hello.EditSeq, Text: h.text}
}

func isPipe(file *os.File) bool {
	if file == nil {
		return false
	}
	kind, err := windows.GetFileType(windows.Handle(file.Fd()))
	return err == nil && kind == windows.FILE_TYPE_PIPE
}

// RunChildFromParent validates the inherited parent channel and serves the
// narrow editor window protocol. Without a parent channel it fails before
// reading any profile, vault or document data.
func RunChildFromParent(ctx context.Context, handler Handler) error {
	if !isPipe(os.Stdin) || !isPipe(os.Stdout) {
		return ErrNoParent
	}
	return RunChild(ctx, os.Stdin, os.Stdout, handler)
}

// RunChild performs the parent handshake and serves protocol frames until the
// parent closes the channel or the session is cancelled.
func RunChild(ctx context.Context, input io.Reader, output io.Writer, handler Handler) error {
	if handler == nil {
		return ErrNoParent
	}
	first, err := ReadFrame(input)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return ErrNoParent
		}
		return err
	}
	if first.Type != "hello" || first.Hello == nil || !validHello(*first.Hello) {
		return ErrBadProtocol
	}
	hello := *first.Hello
	if err := handler.Attach(hello); err != nil {
		return err
	}
	if err := WriteFrame(output, Message{Type: "ready", WindowID: hello.WindowID,
		Ready: &Ready{Token: hello.Token, WindowID: hello.WindowID}}); err != nil {
		return err
	}
	for count := 0; ; count++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if count >= MaxMessages {
			return ErrLimit
		}
		message, err := ReadFrame(input)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, os.ErrClosed) {
				return nil
			}
			if errors.Is(err, ErrLimit) || errors.Is(err, ErrBadProtocol) {
				return err
			}
			return err
		}
		if err := validateChildMessage(hello, message); err != nil {
			if message.Type == "change" && message.Change != nil {
				_ = WriteFrame(output, Message{Type: "ack", WindowID: hello.WindowID,
					Ack: &Ack{WindowID: message.Change.WindowID, DocumentID: message.Change.DocumentID,
						ActionID: message.Change.ActionID, Accepted: false, Reason: "foreign"}})
			}
			return err
		}
		switch message.Type {
		case "change":
			ack := handler.ApplyChange(*message.Change)
			if err := WriteFrame(output, Message{Type: "ack", WindowID: hello.WindowID, Ack: &ack}); err != nil {
				return err
			}
		case "snapshot":
			snapshot := handler.Snapshot(*message.Snapshot)
			if err := WriteFrame(output, Message{Type: "state", WindowID: hello.WindowID, State: &snapshot}); err != nil {
				return err
			}
		case "inputRequest":
			request := *message.InputRequest
			state := InputState{WindowID: hello.WindowID, DocumentID: hello.DocumentID,
				ActionID: request.ActionID, EditSeq: 0, Error: "unavailable"}
			if inputter, ok := handler.(interface{ Input(InputRequest) InputState }); ok {
				state = inputter.Input(request)
			}
			if err := WriteFrame(output, Message{Type: "inputState", WindowID: hello.WindowID, InputState: &state}); err != nil {
				return err
			}
		case "close":
			return nil
		default:
			return ErrBadProtocol
		}
	}
}

func validHello(hello Hello) bool {
	return len(hello.Token) >= 16 && strings.TrimSpace(hello.WindowID) != "" &&
		strings.TrimSpace(hello.SessionID) != "" && strings.TrimSpace(hello.DocumentID) != ""
}

func validateChildMessage(hello Hello, message Message) error {
	if message.WindowID != "" && message.WindowID != hello.WindowID {
		return ErrForeignID
	}
	switch message.Type {
	case "change":
		if message.Change == nil || message.Change.WindowID != hello.WindowID ||
			message.Change.DocumentID != hello.DocumentID || strings.TrimSpace(message.Change.ActionID) == "" {
			return ErrForeignID
		}
	case "snapshot":
		if message.Snapshot == nil || message.Snapshot.WindowID != hello.WindowID ||
			message.Snapshot.DocumentID != hello.DocumentID {
			return ErrForeignID
		}
	case "inputRequest":
		if message.InputRequest == nil || message.InputRequest.WindowID != hello.WindowID ||
			message.InputRequest.DocumentID != hello.DocumentID || strings.TrimSpace(message.InputRequest.ActionID) == "" {
			return ErrForeignID
		}
	case "close":
	default:
		return ErrBadProtocol
	}
	return nil
}
