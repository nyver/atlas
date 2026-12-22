package editorwindow

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// Mode is the fixed argument of the child editor window process. No paths,
	// text, secrets or full facade capabilities are passed on the command line.
	Mode = "--atlas-editor-window"

	// MaxFrame bounds every protocol frame read from the inherited channel.
	MaxFrame = 8 << 20
	// MaxQueue bounds the number of frames waiting for the channel writer.
	MaxQueue = 16
	// MaxMessages bounds the number of messages processed per child session.
	MaxMessages = 10000
)

var (
	ErrNoParent    = errors.New("editor window has no parent channel")
	ErrForeignID   = errors.New("editor window message belongs to another window")
	ErrLimit       = errors.New("editor window channel limit exceeded")
	ErrQueueFull   = errors.New("editor window channel queue is full")
	ErrClosed      = errors.New("editor window channel closed")
	ErrBadProtocol = errors.New("editor window protocol message is invalid")
)

// Narrow DTOs exchanged by the child window bridge. They never carry session
// credentials, arbitrary paths for writes or full application capabilities.

type Hello struct {
	EditSeq    uint64 `json:"editSeq"`
	Dirty      bool   `json:"dirty"`
	Token      string `json:"token"`
	WindowID   string `json:"windowId"`
	SessionID  string `json:"sessionId"`
	DocumentID string `json:"documentId"`
	FileID     string `json:"fileId"`
	Path       string `json:"path"`
	Title      string `json:"title"`
	Revision   string `json:"revision"`
	ReadOnly   bool   `json:"readOnly"`
	Text       string `json:"text"`
	X          int    `json:"x,omitempty"`
	Y          int    `json:"y,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	Maximized  bool   `json:"maximized,omitempty"`
}

type Geometry struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	X          int    `json:"x"`
	Y          int    `json:"y"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Maximized  bool   `json:"maximized,omitempty"`
}

type Ready struct {
	Token    string `json:"token"`
	WindowID string `json:"windowId"`
}

type EditSpan struct {
	From int    `json:"from"`
	To   int    `json:"to"`
	Text string `json:"text"`
}

type ChangeBatch struct {
	WindowID   string     `json:"windowId"`
	DocumentID string     `json:"documentId"`
	ActionID   string     `json:"actionId"`
	EditSeq    uint64     `json:"editSeq"`
	Changes    []EditSpan `json:"changes"`
}

type SnapshotRequest struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId,omitempty"`
	AfterSeq   uint64 `json:"afterSeq"`
}

type Ack struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId"`
	EditSeq    uint64 `json:"editSeq"`
	Accepted   bool   `json:"accepted"`
	Reason     string `json:"reason,omitempty"`
	// Text is only present when the parent asks the child to compare an
	// unconfirmed local buffer after a rejected edit.
	Text string `json:"text,omitempty"`
}

type Snapshot struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId,omitempty"`
	Revision   string `json:"revision"`
	EditSeq    uint64 `json:"editSeq"`
	Dirty      bool   `json:"dirty"`
	Text       string `json:"text,omitempty"`
	Error      string `json:"error,omitempty"`
}

type HistoryRequest struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId"`
	Direction  string `json:"direction"` // undo or redo
}

type SaveRequest struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId"`
}

type SaveResult struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId"`
	Revision   string `json:"revision"`
	EditSeq    uint64 `json:"editSeq"`
	Saved      bool   `json:"saved"`
	Error      string `json:"error,omitempty"`
}

// InputRequest asks the child representation to drain its local input queue
// before a save, close, vault switch or refactoring and report the result.
type InputRequest struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId"`
	Reason     string `json:"reason,omitempty"`
}

// InputState is the verified answer to an InputRequest. Dirty means the child
// still holds text that the parent has not confirmed; Conflict means the two
// variants differ and saving must stay blocked until the user reconciles them.
type InputState struct {
	WindowID   string `json:"windowId"`
	DocumentID string `json:"documentId"`
	ActionID   string `json:"actionId"`
	Revision   string `json:"revision,omitempty"`
	EditSeq    uint64 `json:"editSeq"`
	Dirty      bool   `json:"dirty,omitempty"`
	Conflict   bool   `json:"conflict,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Message is the single frame envelope. Type selects one of the narrow DTOs.
type Message struct {
	Type         string           `json:"type"`
	WindowID     string           `json:"windowId,omitempty"`
	Hello        *Hello           `json:"hello,omitempty"`
	Ready        *Ready           `json:"ready,omitempty"`
	Change       *ChangeBatch     `json:"change,omitempty"`
	Snapshot     *SnapshotRequest `json:"snapshot,omitempty"`
	Ack          *Ack             `json:"ack,omitempty"`
	State        *Snapshot        `json:"state,omitempty"`
	History      *HistoryRequest  `json:"history,omitempty"`
	Save         *SaveRequest     `json:"save,omitempty"`
	SaveResult   *SaveResult      `json:"saveResult,omitempty"`
	InputRequest *InputRequest    `json:"inputRequest,omitempty"`
	InputState   *InputState      `json:"inputState,omitempty"`
	Geometry     *Geometry        `json:"geometry,omitempty"`
}

// ApplySpans applies non-overlapping UTF-16 ranges (CodeMirror editor
// coordinates) to text and returns the resulting UTF-8 string. Invalid or
// overlapping ranges are rejected without partial changes.
func ApplySpans(text string, changes []EditSpan) (string, error) {
	if len(changes) == 0 {
		return text, nil
	}
	units := utf16.Encode([]rune(text))
	byteOffsets := make([]int, len(units)+1)
	for i := range byteOffsets {
		byteOffsets[i] = -1
	}
	unitIndex, byteIndex := 0, 0
	for _, r := range text {
		byteOffsets[unitIndex] = byteIndex
		unitIndex += utf16.RuneLen(r)
		byteIndex += utf8.RuneLen(r)
	}
	byteOffsets[len(units)] = len(text)
	type span struct {
		from, to int
		text     string
	}
	ordered := make([]span, 0, len(changes))
	for _, change := range changes {
		if change.From < 0 || change.To < change.From || change.To > len(units) {
			return text, ErrBadProtocol
		}
		from, to := byteOffsets[change.From], byteOffsets[change.To]
		if from < 0 || to < 0 || to < from || to > len(text) || !onRuneBoundary(text, from) || !onRuneBoundary(text, to) {
			return text, ErrBadProtocol
		}
		ordered = append(ordered, span{from: from, to: to, text: change.Text})
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].from < ordered[j].from })
	for i := 1; i < len(ordered); i++ {
		if ordered[i].from < ordered[i-1].to {
			return text, ErrBadProtocol
		}
	}
	var out []byte
	cursor := 0
	for _, span := range ordered {
		out = append(out, text[cursor:span.from]...)
		out = append(out, span.text...)
		cursor = span.to
	}
	out = append(out, text[cursor:]...)
	return string(out), nil
}

func onRuneBoundary(text string, offset int) bool {
	if offset < 0 || offset > len(text) {
		return false
	}
	if offset == 0 || offset == len(text) {
		return true
	}
	return text[offset]&0xC0 != 0x80
}

func WriteFrame(w io.Writer, message Message) error {
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if len(payload) == 0 || len(payload) > MaxFrame {
		return ErrLimit
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(payload)))
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	_, err = w.Write(payload)
	return err
}

func ReadFrame(r io.Reader) (Message, error) {
	var message Message
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return message, err
	}
	size := binary.BigEndian.Uint32(header[:])
	if size == 0 || int(size) > MaxFrame {
		return message, ErrLimit
	}
	payload := make([]byte, int(size))
	if _, err := io.ReadFull(r, payload); err != nil {
		return message, err
	}
	if err := json.Unmarshal(payload, &message); err != nil {
		return message, ErrBadProtocol
	}
	if message.Type == "" {
		return message, ErrBadProtocol
	}
	return message, nil
}
