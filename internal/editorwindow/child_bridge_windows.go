//go:build windows

package editorwindow

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Done is the empty acknowledgement result of fire-and-forget child calls.
type Done struct{}

// Result and Failure mirror the narrow bridge envelope used by the main
// application so the child window reuses the same frontend error handling.
type Failure struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type Result[T any] struct {
	OK    bool     `json:"ok"`
	Value *T       `json:"value,omitempty"`
	Error *Failure `json:"error,omitempty"`
}

func okResult[T any](value T) Result[T] {
	return Result[T]{OK: true, Value: &value}
}

func failResult[T any](code, message string, retryable bool) Result[T] {
	return Result[T]{Error: &Failure{Code: code, Message: message, Retryable: retryable}}
}

func failureForRequest(err error) Result[struct{}] {
	switch {
	case errors.Is(err, ErrForeignID):
		return failResult[struct{}]("FOREIGN_WINDOW", "Сообщение относится к другому окну редактора.", false)
	case errors.Is(err, ErrBadProtocol):
		return failResult[struct{}]("INVALID_EDITOR_REQUEST", "Недопустимый запрос окна редактора.", false)
	case errors.Is(err, context.DeadlineExceeded):
		return failResult[struct{}]("EDITOR_WINDOW_TIMEOUT", "Основное окно не ответило вовремя. Повторите действие.", true)
	case errors.Is(err, context.Canceled), errors.Is(err, ErrClosed), errors.Is(err, ErrNoParent):
		return failResult[struct{}]("EDITOR_WINDOW_DISCONNECTED", "Связь с основным окном потеряна. Текст остаётся в редакторе для копирования.", true)
	case errors.Is(err, ErrLimit):
		return failResult[struct{}]("LIMIT", "Превышен допустимый размер сообщения редактора.", false)
	default:
		return failResult[struct{}]("EDITOR_WINDOW_UNAVAILABLE", "Окно редактора недоступно.", true)
	}
}

// EditorInfo is the narrow session snapshot exposed to the child window.
type EditorInfo struct {
	Dirty      bool   `json:"dirty"`
	WindowID   string `json:"windowId"`
	SessionID  string `json:"sessionId"`
	DocumentID string `json:"documentId"`
	FileID     string `json:"fileId"`
	Path       string `json:"path"`
	Title      string `json:"title"`
	Revision   string `json:"revision"`
	EditSeq    uint64 `json:"editSeq"`
	ReadOnly   bool   `json:"readOnly"`
	Text       string `json:"text"`
	X          int    `json:"x,omitempty"`
	Y          int    `json:"y,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	Maximized  bool   `json:"maximized,omitempty"`
}

// ChildBridge is the bidirectional channel endpoint inside the child process.
type ChildBridge struct {
	hello   Hello
	reader  io.Reader
	writer  io.Writer
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[string]chan Message
	closed  bool
	err     error
	done    chan struct{}

	stateMu      sync.Mutex
	stateHandler func(Snapshot)
	inputHandler func(InputRequest)
	closeHandler func()
	queued       *Snapshot
	queuedInput  *InputRequest
}

func newChildBridge(hello Hello, reader io.Reader, writer io.Writer) *ChildBridge {
	bridge := &ChildBridge{hello: hello, reader: reader, writer: writer,
		pending: make(map[string]chan Message), done: make(chan struct{})}
	go bridge.readLoop()
	return bridge
}

// ConnectChild validates the inherited parent channel, performs the hello/ready
// handshake and starts the child side of the narrow protocol. Without a parent
// channel it fails before any window, profile or document is opened.
func ConnectChild() (*ChildBridge, error) {
	if !isPipe(os.Stdin) || !isPipe(os.Stdout) {
		return nil, ErrNoParent
	}
	helloMessage, err := ReadFrame(os.Stdin)
	if err != nil {
		return nil, err
	}
	if helloMessage.Type != "hello" || helloMessage.Hello == nil || !validHello(*helloMessage.Hello) {
		return nil, ErrBadProtocol
	}
	hello := *helloMessage.Hello
	if err := WriteFrame(os.Stdout, Message{Type: "ready", WindowID: hello.WindowID,
		Ready: &Ready{Token: hello.Token, WindowID: hello.WindowID}}); err != nil {
		return nil, err
	}
	return newChildBridge(hello, os.Stdin, os.Stdout), nil
}

func (b *ChildBridge) Info() EditorInfo {
	return EditorInfo{EditSeq: b.hello.EditSeq, Dirty: b.hello.Dirty, WindowID: b.hello.WindowID, SessionID: b.hello.SessionID, DocumentID: b.hello.DocumentID,
		FileID: b.hello.FileID, Path: b.hello.Path, Title: b.hello.Title, Revision: b.hello.Revision,
		ReadOnly: b.hello.ReadOnly, Text: b.hello.Text, X: b.hello.X, Y: b.hello.Y,
		Width: b.hello.Width, Height: b.hello.Height, Maximized: b.hello.Maximized}
}

func (b *ChildBridge) Closed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

func (b *ChildBridge) Err() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err
}

func (b *ChildBridge) readLoop() {
	for {
		message, err := ReadFrame(b.reader)
		if err != nil {
			b.shutdown(err)
			return
		}
		if message.WindowID != "" && message.WindowID != b.hello.WindowID {
			b.shutdown(ErrForeignID)
			return
		}
		switch message.Type {
		case "ack":
			if message.Ack == nil || message.Ack.WindowID != b.hello.WindowID || message.Ack.DocumentID != b.hello.DocumentID {
				b.shutdown(ErrForeignID)
				return
			}
			b.deliver(message.Ack.ActionID, message)
		case "state":
			if message.State == nil || message.State.WindowID != b.hello.WindowID || message.State.DocumentID != b.hello.DocumentID {
				b.shutdown(ErrForeignID)
				return
			}
			if message.State.ActionID != "" && b.deliver(message.State.ActionID, message) {
				continue
			}
			b.stateMu.Lock()
			handler := b.stateHandler
			if handler == nil {
				copied := *message.State
				b.queued = &copied
			}
			b.stateMu.Unlock()
			if handler != nil {
				handler(*message.State)
			}
		case "saveResult":
			if message.SaveResult == nil || message.SaveResult.WindowID != b.hello.WindowID || message.SaveResult.DocumentID != b.hello.DocumentID {
				b.shutdown(ErrForeignID)
				return
			}
			b.deliver(message.SaveResult.ActionID, message)
		case "inputRequest":
			request := message.InputRequest
			if request == nil || request.WindowID != b.hello.WindowID || request.DocumentID != b.hello.DocumentID ||
				strings.TrimSpace(request.ActionID) == "" {
				b.shutdown(ErrForeignID)
				return
			}
			b.stateMu.Lock()
			handler := b.inputHandler
			if handler == nil {
				copied := *request
				b.queuedInput = &copied
			}
			b.stateMu.Unlock()
			if handler != nil {
				handler(*request)
			}
		case "close":
			b.shutdown(ErrClosed)
			return
		default:
			b.shutdown(ErrBadProtocol)
			return
		}
	}
}

func (b *ChildBridge) deliver(actionID string, message Message) bool {
	b.mu.Lock()
	waiter, ok := b.pending[actionID]
	if ok {
		delete(b.pending, actionID)
	}
	b.mu.Unlock()
	if !ok {
		return false
	}
	waiter <- message
	return true
}

func (b *ChildBridge) shutdown(err error) {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.ErrClosedPipe) {
		err = ErrClosed
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	if b.err == nil {
		b.err = err
	}
	waiters := make([]chan Message, 0, len(b.pending))
	for id, waiter := range b.pending {
		waiters = append(waiters, waiter)
		delete(b.pending, id)
	}
	b.mu.Unlock()
	close(b.done)
	for _, waiter := range waiters {
		close(waiter)
	}
	b.stateMu.Lock()
	closeHandler := b.closeHandler
	b.stateMu.Unlock()
	if closeHandler != nil {
		closeHandler()
	}
}

func (b *ChildBridge) write(message Message) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if b.Closed() {
		return ErrClosed
	}
	return WriteFrame(b.writer, message)
}

func (b *ChildBridge) request(ctx context.Context, actionID string, message Message) (Message, error) {
	if strings.TrimSpace(actionID) == "" {
		return Message{}, ErrBadProtocol
	}
	waiter := make(chan Message, 1)
	b.mu.Lock()
	if b.closed {
		err := b.err
		b.mu.Unlock()
		if err == nil {
			err = ErrClosed
		}
		return Message{}, err
	}
	if _, exists := b.pending[actionID]; exists {
		b.mu.Unlock()
		return Message{}, ErrBadProtocol
	}
	b.pending[actionID] = waiter
	b.mu.Unlock()
	cleanup := func() {
		b.mu.Lock()
		if b.pending[actionID] == waiter {
			delete(b.pending, actionID)
		}
		b.mu.Unlock()
	}
	if err := b.write(message); err != nil {
		cleanup()
		return Message{}, err
	}
	select {
	case reply, ok := <-waiter:
		if !ok {
			err := b.Err()
			if err == nil {
				err = ErrClosed
			}
			return Message{}, err
		}
		return reply, nil
	case <-ctx.Done():
		cleanup()
		return Message{}, ctx.Err()
	case <-b.done:
		cleanup()
		err := b.Err()
		if err == nil {
			err = ErrClosed
		}
		return Message{}, err
	}
}

func (b *ChildBridge) onState(handler func(Snapshot)) {
	b.stateMu.Lock()
	b.stateHandler = handler
	queued := b.queued
	b.queued = nil
	b.stateMu.Unlock()
	if handler != nil && queued != nil {
		handler(*queued)
	}
}

func (b *ChildBridge) onInputRequest(handler func(InputRequest)) {
	b.stateMu.Lock()
	b.inputHandler = handler
	queued := b.queuedInput
	b.queuedInput = nil
	b.stateMu.Unlock()
	if handler != nil && queued != nil {
		handler(*queued)
	}
}

func (b *ChildBridge) onClose(handler func()) {
	b.stateMu.Lock()
	b.closeHandler = handler
	closed := b.Closed()
	b.stateMu.Unlock()
	if closed && handler != nil {
		handler()
	}
}

// Close notifies the parent that the child window is closing and detaches.
func (b *ChildBridge) Close() {
	_ = b.write(Message{Type: "close", WindowID: b.hello.WindowID})
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
}

// Facade is the only bridge bound in the child Wails window.
type Facade struct {
	bridge *ChildBridge
	mu     sync.Mutex
	emit   func(string, any)
}

func NewFacade(bridge *ChildBridge) *Facade {
	return &Facade{bridge: bridge}
}

func SetPublisher(f *Facade, publish func(string, any)) {
	f.mu.Lock()
	f.emit = publish
	f.mu.Unlock()
	f.bridge.onState(func(snapshot Snapshot) {
		f.publish("editorwindow.state", snapshot)
	})
	f.bridge.onInputRequest(func(request InputRequest) {
		f.publish("editorwindow.inputRequest", request)
	})
	f.bridge.onClose(func() {
		f.publish("editorwindow.closed", map[string]string{"windowId": f.bridge.hello.WindowID})
	})
}

func (f *Facade) publish(topic string, payload any) {
	f.mu.Lock()
	emit := f.emit
	f.mu.Unlock()
	if emit != nil {
		emit(topic, payload)
	}
}

func (f *Facade) GetInfo() Result[EditorInfo] {
	return okResult(f.bridge.Info())
}

func (f *Facade) ApplyChange(change ChangeBatch) Result[Ack] {
	if change.WindowID != f.bridge.hello.WindowID || change.DocumentID != f.bridge.hello.DocumentID ||
		strings.TrimSpace(change.ActionID) == "" {
		return failResult[Ack]("FOREIGN_WINDOW", "Изменение относится к другому документу или окну.", false)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	reply, err := f.bridge.request(ctx, change.ActionID, Message{Type: "change", WindowID: change.WindowID, Change: &change})
	if err != nil {
		failure := failureForRequest(err)
		return Result[Ack]{Error: failure.Error}
	}
	if reply.Type != "ack" || reply.Ack == nil {
		return failResult[Ack]("EDITOR_WINDOW_UNAVAILABLE", "Основное окно вернуло неожиданный ответ.", true)
	}
	return okResult(*reply.Ack)
}

func (f *Facade) RequestSnapshot(request SnapshotRequest) Result[Snapshot] {
	if request.WindowID != f.bridge.hello.WindowID || request.DocumentID != f.bridge.hello.DocumentID ||
		strings.TrimSpace(request.ActionID) == "" {
		return failResult[Snapshot]("FOREIGN_WINDOW", "Снимок относится к другому документу или окну.", false)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	reply, err := f.bridge.request(ctx, request.ActionID, Message{Type: "snapshot", WindowID: request.WindowID, Snapshot: &request})
	if err != nil {
		failure := failureForRequest(err)
		return Result[Snapshot]{Error: failure.Error}
	}
	if reply.Type != "state" || reply.State == nil {
		return failResult[Snapshot]("EDITOR_WINDOW_UNAVAILABLE", "Основное окно вернуло неожиданный снимок.", true)
	}
	return okResult(*reply.State)
}

func (f *Facade) History(request HistoryRequest) Result[Snapshot] {
	if request.WindowID != f.bridge.hello.WindowID || request.DocumentID != f.bridge.hello.DocumentID ||
		strings.TrimSpace(request.ActionID) == "" || (request.Direction != "undo" && request.Direction != "redo") {
		return failResult[Snapshot]("INVALID_EDITOR_REQUEST", "Недопустимая команда общей отмены.", false)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	reply, err := f.bridge.request(ctx, request.ActionID, Message{Type: "history", WindowID: request.WindowID, History: &request})
	if err != nil {
		failure := failureForRequest(err)
		return Result[Snapshot]{Error: failure.Error}
	}
	if reply.Type != "state" || reply.State == nil {
		return failResult[Snapshot]("EDITOR_WINDOW_UNAVAILABLE", "Основное окно не вернуло состояние после отмены.", true)
	}
	return okResult(*reply.State)
}

// ReportGeometry sends the child window bounds to the parent so restored
// layouts can place the window on an available monitor.
func (f *Facade) ReportGeometry(geometry Geometry) Result[Done] {
	if geometry.WindowID != f.bridge.hello.WindowID || geometry.DocumentID != f.bridge.hello.DocumentID {
		return failResult[Done]("FOREIGN_WINDOW", "Размеры относятся к другому документу или окну.", false)
	}
	if geometry.Width < 200 || geometry.Width > 16384 || geometry.Height < 120 || geometry.Height > 16384 ||
		geometry.X < -32768 || geometry.X > 32768 || geometry.Y < -32768 || geometry.Y > 32768 {
		return failResult[Done]("INVALID_EDITOR_REQUEST", "Недопустимые размеры окна редактора.", false)
	}
	if err := f.bridge.write(Message{Type: "geometry", WindowID: geometry.WindowID, Geometry: &geometry}); err != nil {
		failure := failureForRequest(err)
		return Result[Done]{Error: failure.Error}
	}
	return okResult(Done{})
}

// ReplyInputState sends the drained input state for a parent settle request.
// The request is fire-and-forget: the parent matches the reply by action ID.
func (f *Facade) ReplyInputState(state InputState) Result[Done] {
	if state.WindowID != f.bridge.hello.WindowID || state.DocumentID != f.bridge.hello.DocumentID ||
		strings.TrimSpace(state.ActionID) == "" {
		return failResult[Done]("FOREIGN_WINDOW", "Состояние относится к другому документу или окну.", false)
	}
	if err := f.bridge.write(Message{Type: "inputState", WindowID: state.WindowID, InputState: &state}); err != nil {
		failure := failureForRequest(err)
		return Result[Done]{Error: failure.Error}
	}
	return okResult(Done{})
}

func (f *Facade) Save(request SaveRequest) Result[SaveResult] {
	if request.WindowID != f.bridge.hello.WindowID || request.DocumentID != f.bridge.hello.DocumentID ||
		strings.TrimSpace(request.ActionID) == "" {
		return failResult[SaveResult]("FOREIGN_WINDOW", "Сохранение относится к другому документу или окну.", false)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	reply, err := f.bridge.request(ctx, request.ActionID, Message{Type: "save", WindowID: request.WindowID, Save: &request})
	if err != nil {
		failure := failureForRequest(err)
		return Result[SaveResult]{Error: failure.Error}
	}
	if reply.Type != "saveResult" || reply.SaveResult == nil {
		return failResult[SaveResult]("EDITOR_WINDOW_UNAVAILABLE", "Основное окно не подтвердило сохранение.", true)
	}
	return okResult(*reply.SaveResult)
}
