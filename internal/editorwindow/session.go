package editorwindow

import (
	"errors"
	"sync"
	"unicode/utf16"
)

const (
	// MaxActionResults bounds the idempotency cache of accepted action IDs.
	MaxActionResults = 256
	// MaxHeldBatches bounds local input held while one packet is in flight.
	MaxHeldBatches = 64
)

var ErrConflict = errors.New("editor window buffer conflicts with the confirmed version")

// Owner is the canonical document state of one bound editor window. It applies
// narrow change batches strictly by editSeq and remembers action IDs so a
// repeated request returns the original result without touching the text.
type Owner struct {
	mu         sync.Mutex
	windowID   string
	documentID string
	revision   string
	text       string
	readOnly   bool
	dirty      bool
	editSeq    uint64
	results    map[string]Ack
	order      []string
}

func NewOwner(hello Hello) *Owner {
	return &Owner{windowID: hello.WindowID, documentID: hello.DocumentID, revision: hello.Revision,
		text: hello.Text, editSeq: hello.EditSeq, dirty: hello.Dirty, readOnly: hello.ReadOnly, results: make(map[string]Ack)}
}

func (o *Owner) Apply(change ChangeBatch) Ack {
	o.mu.Lock()
	defer o.mu.Unlock()
	if change.WindowID != o.windowID || change.DocumentID != o.documentID {
		return Ack{WindowID: change.WindowID, DocumentID: change.DocumentID, ActionID: change.ActionID,
			EditSeq: o.editSeq, Accepted: false, Reason: "foreign"}
	}
	if previous, ok := o.results[change.ActionID]; ok {
		return previous
	}
	base := Ack{WindowID: o.windowID, DocumentID: o.documentID, ActionID: change.ActionID, EditSeq: o.editSeq}
	if o.readOnly {
		base.Reason = "readonly"
		base.Text = o.text
		return base
	}
	if change.EditSeq != o.editSeq {
		base.Reason = "snapshot"
		base.Text = o.text
		return base
	}
	updated, err := ApplySpans(o.text, change.Changes)
	if err != nil {
		base.Reason = "range"
		base.Text = o.text
		return base
	}
	o.text = updated
	o.dirty = true
	o.editSeq++
	accepted := Ack{WindowID: o.windowID, DocumentID: o.documentID, ActionID: change.ActionID,
		EditSeq: o.editSeq, Accepted: true}
	o.results[change.ActionID] = accepted
	o.order = append(o.order, change.ActionID)
	if len(o.order) > MaxActionResults {
		delete(o.results, o.order[0])
		o.order = o.order[1:]
	}
	return accepted
}

func (o *Owner) Snapshot(request SnapshotRequest) Snapshot {
	o.mu.Lock()
	defer o.mu.Unlock()
	if request.WindowID != o.windowID || request.DocumentID != o.documentID {
		return Snapshot{WindowID: request.WindowID, DocumentID: request.DocumentID, Error: "foreign"}
	}
	return Snapshot{WindowID: o.windowID, DocumentID: o.documentID, Revision: o.revision,
		EditSeq: o.editSeq, Dirty: o.dirty, Text: o.text}
}

func (o *Owner) Current() Snapshot {
	o.mu.Lock()
	defer o.mu.Unlock()
	return Snapshot{WindowID: o.windowID, DocumentID: o.documentID, Revision: o.revision,
		EditSeq: o.editSeq, Dirty: o.dirty, Text: o.text}
}

// ChildEditor is the protocol state of one editor window representation. It
// allows one change packet in flight, holds later local input until the
// confirmation arrives, requests a snapshot after a rejected editSeq and keeps
// unconfirmed text available for comparison or copying when the channel drops.
type ChildEditor struct {
	mu             sync.Mutex
	hello          Hello
	baseSeq        uint64
	confirmedText  string
	localText      string
	pending        *ChangeBatch
	held           []ChangeBatch
	disconnected   bool
	needsCompare   bool
	serverText     string
	saveBlocked    bool
	rejectedAction string
}

func NewChildEditor(hello Hello) *ChildEditor {
	return &ChildEditor{hello: hello, baseSeq: hello.EditSeq, confirmedText: hello.Text, localText: hello.Text}
}

// Submit applies local input and either sends the first packet or holds it
// while another packet is awaiting confirmation.
func (c *ChildEditor) Submit(actionID string, changes []EditSpan) (Message, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.disconnected {
		return Message{}, false, ErrClosed
	}
	if c.needsCompare || c.saveBlocked {
		return Message{}, false, ErrConflict
	}
	if actionID == "" {
		return Message{}, false, ErrBadProtocol
	}
	updated, err := ApplySpans(c.localText, changes)
	if err != nil {
		return Message{}, false, err
	}
	if c.pending != nil || len(c.held) > 0 {
		if len(c.held) >= MaxHeldBatches {
			return Message{}, false, ErrLimit
		}
		batch := ChangeBatch{WindowID: c.hello.WindowID, DocumentID: c.hello.DocumentID,
			ActionID: actionID, Changes: changes}
		c.held = append(c.held, batch)
		c.localText = updated
		return Message{}, false, nil
	}
	batch := ChangeBatch{WindowID: c.hello.WindowID, DocumentID: c.hello.DocumentID,
		ActionID: actionID, EditSeq: c.baseSeq, Changes: changes}
	c.pending = &batch
	c.localText = updated
	return Message{Type: "change", WindowID: c.hello.WindowID, Change: &batch}, true, nil
}

// HandleAck processes one acknowledgement. It returns the next packet to send
// when held input can now leave the queue and whether the acknowledgement
// matched the packet in flight. Late or foreign acknowledgements are ignored.
func (c *ChildEditor) HandleAck(ack Ack) (Message, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.disconnected {
		return Message{}, false, nil
	}
	if ack.WindowID != c.hello.WindowID || ack.DocumentID != c.hello.DocumentID {
		return Message{}, false, nil
	}
	if c.pending == nil || ack.ActionID != c.pending.ActionID {
		return Message{}, false, nil
	}
	if !ack.Accepted {
		c.rejectedAction = ack.ActionID
		c.pending = nil
		c.needsCompare = true
		c.saveBlocked = true
		return Message{Type: "snapshot", WindowID: c.hello.WindowID,
			Snapshot: &SnapshotRequest{WindowID: c.hello.WindowID, DocumentID: c.hello.DocumentID,
				AfterSeq: c.baseSeq}}, true, nil
	}
	if ack.EditSeq != c.baseSeq+1 {
		c.pending = nil
		c.needsCompare = true
		c.saveBlocked = true
		return Message{Type: "snapshot", WindowID: c.hello.WindowID,
			Snapshot: &SnapshotRequest{WindowID: c.hello.WindowID, DocumentID: c.hello.DocumentID,
				AfterSeq: c.baseSeq}}, true, nil
	}
	confirmed, err := ApplySpans(c.confirmedText, c.pending.Changes)
	if err != nil {
		c.pending = nil
		c.needsCompare = true
		c.saveBlocked = true
		return Message{}, true, err
	}
	c.confirmedText = confirmed
	c.baseSeq = ack.EditSeq
	c.pending = nil
	c.needsCompare = false
	c.saveBlocked = c.disconnected
	if len(c.held) == 0 {
		return Message{}, true, nil
	}
	next := c.held[0]
	c.held = c.held[1:]
	next.EditSeq = c.baseSeq
	c.pending = &next
	return Message{Type: "change", WindowID: c.hello.WindowID, Change: &next}, true, nil
}

// HandleSnapshot reconciles the child with the parent's verified state. Equal
// text releases the comparison block; differing text keeps both variants for
// the user to compare and blocks saving until explicitly resolved.
func (c *ChildEditor) HandleSnapshot(snapshot Snapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if snapshot.WindowID != c.hello.WindowID || snapshot.DocumentID != c.hello.DocumentID {
		return
	}
	if snapshot.Error != "" {
		c.serverText = snapshot.Text
		c.needsCompare = true
		c.saveBlocked = true
		return
	}
	c.baseSeq = snapshot.EditSeq
	c.confirmedText = snapshot.Text
	c.serverText = snapshot.Text
	if snapshot.Text == c.localText {
		c.needsCompare = false
		c.saveBlocked = c.disconnected
		c.pending = nil
		c.held = nil
		c.rejectedAction = ""
		return
	}
	c.needsCompare = true
	c.pending = nil
	c.saveBlocked = true
}

// ResolveAcceptServer discards local unconfirmed input in favour of the
// verified server state.
func (c *ChildEditor) ResolveAcceptServer() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.disconnected {
		return
	}
	c.localText = c.serverText
	c.confirmedText = c.serverText
	c.needsCompare = false
	c.saveBlocked = false
	c.pending = nil
	c.held = nil
	c.rejectedAction = ""
}

// ResolveKeepLocal sends the local unconfirmed text as a new explicit edit
// against the verified server revision.
func (c *ChildEditor) ResolveKeepLocal(actionID string) (Message, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.disconnected {
		return Message{}, false, ErrClosed
	}
	if !c.needsCompare || actionID == "" {
		return Message{}, false, ErrConflict
	}
	from := 0
	to := len(utf16.Encode([]rune(c.serverText)))
	changes := []EditSpan{{From: from, To: to, Text: c.localText}}
	batch := ChangeBatch{WindowID: c.hello.WindowID, DocumentID: c.hello.DocumentID,
		ActionID: actionID, EditSeq: c.baseSeq, Changes: changes}
	c.confirmedText = c.serverText
	c.pending = &batch
	c.held = nil
	c.needsCompare = false
	c.saveBlocked = false
	return Message{Type: "change", WindowID: c.hello.WindowID, Change: &batch}, true, nil
}

// Disconnect marks the parent channel as lost. The pending and held input stay
// in LocalText for comparison and copying, and saving is blocked.
func (c *ChildEditor) Disconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.disconnected = true
	c.saveBlocked = true
}

func (c *ChildEditor) Connected() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.disconnected
}

func (c *ChildEditor) CanSave() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.disconnected && !c.saveBlocked && !c.needsCompare
}

func (c *ChildEditor) LocalText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.localText
}

func (c *ChildEditor) ConfirmedText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.confirmedText
}

// Comparison returns the unconfirmed local text and the verified server text
// when a conflict needs an explicit decision.
func (c *ChildEditor) Comparison() (local, server string, needed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.localText, c.serverText, c.needsCompare
}

func (c *ChildEditor) BaseSeq() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.baseSeq
}

func (c *ChildEditor) PendingAction() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		return ""
	}
	return c.pending.ActionID
}

func (c *ChildEditor) HeldCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.held)
}
