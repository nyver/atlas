package app

import (
	"context"
	"os"
	"path"

	"atlas/internal/editorwindow"
	"github.com/google/uuid"
)

// editorWindowProcess is the narrow transport contract of a child editor
// window; tests substitute a fake implementation.
type editorWindowProcess interface {
	Send(context.Context, editorwindow.Message) error
	Receive(context.Context) (editorwindow.Message, error)
	Stop()
}

type editorWindowEntry struct {
	process editorWindowProcess
	hello   editorwindow.Hello
}

type OpenEditorWindowRequest struct {
	Dirty bool `json:"dirty"`
	SessionRef
	FileID    string `json:"fileId"`
	Revision  string `json:"revision"`
	Text      string `json:"text"`
	EditSeq   uint64 `json:"editSeq"`
	X         int    `json:"x,omitempty"`
	Y         int    `json:"y,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Maximized bool   `json:"maximized,omitempty"`
}

type EditorWindowInfo struct {
	WindowID   string `json:"windowId"`
	SessionID  string `json:"sessionId"`
	DocumentID string `json:"documentId"`
	FileID     string `json:"fileId"`
	Path       string `json:"path"`
	Title      string `json:"title"`
	Revision   string `json:"revision"`
	EditSeq    uint64 `json:"editSeq"`
	ReadOnly   bool   `json:"readOnly"`
}

type EditorWindowEvent struct {
	Topic           string                        `json:"topic"`
	SessionID       string                        `json:"sessionId"`
	WindowID        string                        `json:"windowId"`
	DocumentID      string                        `json:"documentId"`
	FileID          string                        `json:"fileId,omitempty"`
	Path            string                        `json:"path,omitempty"`
	ActionID        string                        `json:"actionId,omitempty"`
	Direction       string                        `json:"direction,omitempty"`
	Change          *editorwindow.ChangeBatch     `json:"change,omitempty"`
	SnapshotRequest *editorwindow.SnapshotRequest `json:"snapshotRequest,omitempty"`
	History         *editorwindow.HistoryRequest  `json:"history,omitempty"`
	SaveRequest     *editorwindow.SaveRequest     `json:"saveRequest,omitempty"`
	InputRequest    *editorwindow.InputRequest    `json:"inputRequest,omitempty"`
	InputState      *editorwindow.InputState      `json:"inputState,omitempty"`
	Geometry        *editorwindow.Geometry        `json:"geometry,omitempty"`
	Error           string                        `json:"error,omitempty"`
}

type EditorWindowInputRequest struct {
	SessionRef
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId"`
	Reason     string `json:"reason,omitempty"`
}

type EditorWindowRequest struct {
	SessionRef
	WindowID string `json:"windowId"`
}

type EditorWindowReply struct {
	SessionRef
	WindowID   string                   `json:"windowId"`
	DocumentID string                   `json:"documentId"`
	ActionID   string                   `json:"actionId"`
	Ack        *editorwindow.Ack        `json:"ack,omitempty"`
	Snapshot   *editorwindow.Snapshot   `json:"snapshot,omitempty"`
	SaveResult *editorwindow.SaveResult `json:"saveResult,omitempty"`
}

type EditorWindowPush struct {
	SessionRef
	WindowID   string                `json:"windowId"`
	DocumentID string                `json:"documentId"`
	Snapshot   editorwindow.Snapshot `json:"snapshot"`
}

func editorWindowTitle(relative string) string {
	name := path.Base(relative)
	if name == "." || name == "/" || name == "" {
		return "Заметка"
	}
	return name
}

// OpenEditorWindow starts the child editor window process for one saved or
// dirty document of the active session. Paths, text and capabilities are sent
// over the inherited channel, never in process arguments.
func (a *App) OpenEditorWindow(req OpenEditorWindowRequest) Result[EditorWindowInfo] {
	return within(a, req.SessionRef, func(s *active) (EditorWindowInfo, error) {
		if s.ctx.Err() != nil {
			return EditorWindowInfo{}, errClosed
		}
		doc, err := s.vault.Read(req.FileID)
		if err != nil {
			return EditorWindowInfo{}, err
		}
		if req.Revision != doc.Revision {
			return EditorWindowInfo{}, errChanged
		}
		exe, err := os.Executable()
		if err != nil {
			return EditorWindowInfo{}, err
		}
		token := uuid.NewString() + uuid.NewString()
		windowID := uuid.NewString()
		documentID := uuid.NewString()
		width, height := req.Width, req.Height
		if width < 200 || width > 16384 {
			width = 960
		}
		if height < 120 || height > 16384 {
			height = 760
		}
		x, y := req.X, req.Y
		if x < -32768 || x > 32768 {
			x = 0
		}
		if y < -32768 || y > 32768 {
			y = 0
		}
		hello := editorwindow.Hello{
			Token: token, WindowID: windowID, SessionID: s.id, DocumentID: documentID,
			FileID: doc.FileID, Path: doc.Path, Title: editorWindowTitle(doc.Path),
			Revision: req.Revision, ReadOnly: doc.ReadOnly, Text: req.Text, EditSeq: req.EditSeq, Dirty: req.Dirty || req.Text != doc.Text,
			X: x, Y: y, Width: width, Height: height, Maximized: req.Maximized,
		}
		start := a.startEditorWindow
		if start == nil {
			start = func(ctx context.Context, file string, h editorwindow.Hello) (editorWindowProcess, error) {
				return editorwindow.Start(ctx, file, h)
			}
		}
		process, err := start(s.ctx, exe, hello)
		if err != nil {
			return EditorWindowInfo{}, err
		}
		entry := &editorWindowEntry{process: process, hello: hello}
		s.editorMu.Lock()
		if s.editorWindows == nil {
			s.editorWindows = make(map[string]*editorWindowEntry)
		}
		s.editorWindows[windowID] = entry
		s.editorMu.Unlock()
		go a.receiveEditorWindow(s, entry)
		return EditorWindowInfo{WindowID: windowID, SessionID: s.id, DocumentID: documentID,
			FileID: doc.FileID, Path: doc.Path, Title: hello.Title, Revision: hello.Revision,
			EditSeq: req.EditSeq, ReadOnly: doc.ReadOnly}, nil
	})
}

func (a *App) receiveEditorWindow(s *active, entry *editorWindowEntry) {
	remove := func() {
		s.editorMu.Lock()
		if s.editorWindows[entry.hello.WindowID] == entry {
			delete(s.editorWindows, entry.hello.WindowID)
		}
		s.editorMu.Unlock()
	}
	for {
		message, err := entry.process.Receive(s.ctx)
		if err != nil {
			remove()
			if s.ctx.Err() == nil {
				s.publishEditorWindow(EditorWindowEvent{Topic: "editorwindow.closed", SessionID: s.id,
					WindowID: entry.hello.WindowID, DocumentID: entry.hello.DocumentID,
					FileID: entry.hello.FileID, Path: entry.hello.Path, Error: err.Error()})
			}
			return
		}
		if message.WindowID != "" && message.WindowID != entry.hello.WindowID {
			remove()
			entry.process.Stop()
			return
		}
		event := EditorWindowEvent{SessionID: s.id, WindowID: entry.hello.WindowID,
			DocumentID: entry.hello.DocumentID, FileID: entry.hello.FileID, Path: entry.hello.Path}
		switch message.Type {
		case "change":
			if message.Change == nil || message.Change.WindowID != entry.hello.WindowID ||
				message.Change.DocumentID != entry.hello.DocumentID {
				remove()
				entry.process.Stop()
				return
			}
			copied := *message.Change
			copied.Changes = append([]editorwindow.EditSpan(nil), message.Change.Changes...)
			event.Topic = "editorwindow.change"
			event.ActionID = copied.ActionID
			event.Change = &copied
			s.publishEditorWindow(event)
		case "snapshot":
			if message.Snapshot == nil || message.Snapshot.WindowID != entry.hello.WindowID ||
				message.Snapshot.DocumentID != entry.hello.DocumentID {
				remove()
				entry.process.Stop()
				return
			}
			copied := *message.Snapshot
			event.Topic = "editorwindow.snapshot"
			event.ActionID = copied.ActionID
			event.SnapshotRequest = &copied
			s.publishEditorWindow(event)
		case "history":
			if message.History == nil || message.History.WindowID != entry.hello.WindowID ||
				message.History.DocumentID != entry.hello.DocumentID {
				remove()
				entry.process.Stop()
				return
			}
			copied := *message.History
			event.Topic = "editorwindow.history"
			event.ActionID = copied.ActionID
			event.Direction = copied.Direction
			event.History = &copied
			s.publishEditorWindow(event)
		case "save":
			if message.Save == nil || message.Save.WindowID != entry.hello.WindowID ||
				message.Save.DocumentID != entry.hello.DocumentID {
				remove()
				entry.process.Stop()
				return
			}
			copied := *message.Save
			event.Topic = "editorwindow.save"
			event.ActionID = copied.ActionID
			event.SaveRequest = &copied
			s.publishEditorWindow(event)
		case "inputState":
			if message.InputState == nil || message.InputState.WindowID != entry.hello.WindowID ||
				message.InputState.DocumentID != entry.hello.DocumentID || message.InputState.ActionID == "" {
				remove()
				entry.process.Stop()
				return
			}
			copied := *message.InputState
			event.Topic = "editorwindow.inputstate"
			event.ActionID = copied.ActionID
			event.InputState = &copied
			s.publishEditorWindow(event)
		case "geometry":
			geometry := message.Geometry
			if geometry == nil || geometry.WindowID != entry.hello.WindowID ||
				geometry.DocumentID != entry.hello.DocumentID || geometry.Width < 200 || geometry.Width > 16384 ||
				geometry.Height < 120 || geometry.Height > 16384 || geometry.X < -32768 || geometry.X > 32768 ||
				geometry.Y < -32768 || geometry.Y > 32768 {
				remove()
				entry.process.Stop()
				return
			}
			copied := *geometry
			event.Topic = "editorwindow.geometry"
			event.Geometry = &copied
			s.publishEditorWindow(event)
		case "close":
			remove()
			entry.process.Stop()
			s.publishEditorWindow(EditorWindowEvent{Topic: "editorwindow.closed", SessionID: s.id,
				WindowID: entry.hello.WindowID, DocumentID: entry.hello.DocumentID,
				FileID: entry.hello.FileID, Path: entry.hello.Path})
			return
		default:
			remove()
			entry.process.Stop()
			return
		}
	}
}

func editorEntry(s *active, windowID string) (*editorWindowEntry, error) {
	s.editorMu.Lock()
	defer s.editorMu.Unlock()
	entry := s.editorWindows[windowID]
	if entry == nil {
		return nil, editorwindow.ErrForeignID
	}
	return entry, nil
}

// ReplyEditorWindow routes a verification answer from the main window to the
// child window bound to the same session, window and document IDs.
func (a *App) ReplyEditorWindow(req EditorWindowReply) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		entry, err := editorEntry(s, req.WindowID)
		if err != nil {
			return Done{}, err
		}
		if req.DocumentID == "" || req.DocumentID != entry.hello.DocumentID {
			return Done{}, editorwindow.ErrForeignID
		}
		var message editorwindow.Message
		switch {
		case req.Ack != nil:
			ack := *req.Ack
			if ack.WindowID == "" {
				ack.WindowID = entry.hello.WindowID
			}
			if ack.DocumentID == "" {
				ack.DocumentID = entry.hello.DocumentID
			}
			if ack.WindowID != entry.hello.WindowID || ack.DocumentID != entry.hello.DocumentID ||
				ack.ActionID == "" || (req.ActionID != "" && req.ActionID != ack.ActionID) {
				return Done{}, editorwindow.ErrForeignID
			}
			message = editorwindow.Message{Type: "ack", WindowID: entry.hello.WindowID, Ack: &ack}
		case req.Snapshot != nil:
			snapshot := *req.Snapshot
			snapshot.WindowID = entry.hello.WindowID
			snapshot.DocumentID = entry.hello.DocumentID
			if snapshot.ActionID == "" {
				snapshot.ActionID = req.ActionID
			}
			if snapshot.ActionID == "" || (req.ActionID != "" && req.ActionID != snapshot.ActionID) {
				return Done{}, editorwindow.ErrBadProtocol
			}
			message = editorwindow.Message{Type: "state", WindowID: entry.hello.WindowID, State: &snapshot}
		case req.SaveResult != nil:
			result := *req.SaveResult
			result.WindowID = entry.hello.WindowID
			result.DocumentID = entry.hello.DocumentID
			if result.ActionID == "" {
				result.ActionID = req.ActionID
			}
			if result.ActionID == "" || (req.ActionID != "" && req.ActionID != result.ActionID) {
				return Done{}, editorwindow.ErrForeignID
			}
			message = editorwindow.Message{Type: "saveResult", WindowID: entry.hello.WindowID, SaveResult: &result}
		default:
			return Done{}, editorwindow.ErrBadProtocol
		}
		if err := entry.process.Send(s.ctx, message); err != nil {
			return Done{}, err
		}
		return Done{}, nil
	})
}

// RequestEditorWindowInput asks one bound child representation to drain its
// local input queue and report whether it still has unconfirmed text or a
// conflict. The answer arrives as an editorwindow.inputstate event.
func (a *App) RequestEditorWindowInput(req EditorWindowInputRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		entry, err := editorEntry(s, req.WindowID)
		if err != nil {
			return Done{}, err
		}
		if req.DocumentID != entry.hello.DocumentID || req.ActionID == "" {
			return Done{}, editorwindow.ErrForeignID
		}
		message := editorwindow.Message{Type: "inputRequest", WindowID: entry.hello.WindowID,
			InputRequest: &editorwindow.InputRequest{WindowID: entry.hello.WindowID,
				DocumentID: entry.hello.DocumentID, ActionID: req.ActionID, Reason: req.Reason}}
		if err := entry.process.Send(s.ctx, message); err != nil {
			return Done{}, err
		}
		return Done{}, nil
	})
}

// PushEditorWindowState sends an updated canonical snapshot to the child
// window, for example after an edit or undo in the main window.
func (a *App) PushEditorWindowState(req EditorWindowPush) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		entry, err := editorEntry(s, req.WindowID)
		if err != nil {
			return Done{}, err
		}
		if req.DocumentID != entry.hello.DocumentID {
			return Done{}, editorwindow.ErrForeignID
		}
		snapshot := req.Snapshot
		snapshot.WindowID = entry.hello.WindowID
		snapshot.DocumentID = entry.hello.DocumentID
		snapshot.ActionID = ""
		if err := entry.process.Send(s.ctx, editorwindow.Message{Type: "state", WindowID: entry.hello.WindowID, State: &snapshot}); err != nil {
			return Done{}, err
		}
		return Done{}, nil
	})
}

// CloseEditorWindow stops one child window bound to the active session.
func (a *App) CloseEditorWindow(req EditorWindowRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		entry, err := editorEntry(s, req.WindowID)
		if err != nil {
			return Done{}, err
		}
		s.editorMu.Lock()
		if s.editorWindows[req.WindowID] == entry {
			delete(s.editorWindows, req.WindowID)
		}
		s.editorMu.Unlock()
		_ = entry.process.Send(s.ctx, editorwindow.Message{Type: "close", WindowID: entry.hello.WindowID})
		entry.process.Stop()
		s.publishEditorWindow(EditorWindowEvent{Topic: "editorwindow.closed", SessionID: s.id,
			WindowID: entry.hello.WindowID, DocumentID: entry.hello.DocumentID,
			FileID: entry.hello.FileID, Path: entry.hello.Path})
		return Done{}, nil
	})
}
