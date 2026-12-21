//go:build windows

package editorwindow

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

var _ = errors.Is

func bridgeHello() Hello {
	return Hello{Token: "0123456789abcdef-token", WindowID: "win-1", SessionID: "session-1",
		DocumentID: "doc-1", FileID: "file-1", Path: "Заметки/Тест.md", Title: "Тест",
		Revision: "rev-1", Text: "Привет, мир! 😀"}
}

func TestChildBridgeRequestReplyAndForeignValidation(t *testing.T) {
	childReader, parentWriter := io.Pipe()
	parentReader, childWriter := io.Pipe()
	bridge := newChildBridge(bridgeHello(), childReader, childWriter)
	defer func() {
		_ = parentReader.Close()
		_ = parentWriter.Close()
		_ = childReader.Close()
		bridge.Close()
		_ = childWriter.Close()
	}()
	facade := NewFacade(bridge)
	if info := facade.GetInfo(); !info.OK || info.Value == nil || info.Value.WindowID != "win-1" ||
		info.Value.Text != "Привет, мир! 😀" {
		t.Fatalf("unexpected info: %+v", info)
	}
	foreign := facade.ApplyChange(ChangeBatch{WindowID: "win-2", DocumentID: "doc-1", ActionID: "a0", Changes: []EditSpan{{From: 0, To: 0, Text: "x"}}})
	if foreign.OK || foreign.Error == nil || foreign.Error.Code != "FOREIGN_WINDOW" {
		t.Fatalf("foreign window was not rejected: %+v", foreign)
	}
	result := make(chan Result[Ack], 1)
	go func() {
		result <- facade.ApplyChange(ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a1", EditSeq: 0,
			Changes: []EditSpan{{From: 0, To: 6, Text: "Пока"}}})
	}()
	request, err := ReadFrame(parentReader)
	if err != nil || request.Type != "change" || request.Change == nil || request.Change.ActionID != "a1" {
		t.Fatalf("unexpected child request: %+v err=%v", request, err)
	}
	ack := Ack{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a1", EditSeq: 1, Accepted: true}
	if err := WriteFrame(parentWriter, Message{Type: "ack", WindowID: "win-1", Ack: &ack}); err != nil {
		t.Fatal(err)
	}
	applied := <-result
	if !applied.OK || applied.Value == nil || !applied.Value.Accepted || applied.Value.EditSeq != 1 {
		t.Fatalf("unexpected ack result: %+v", applied)
	}
	// Snapshot request receives an unsolicited state response with matching action ID.
	snapshotResult := make(chan Result[Snapshot], 1)
	go func() {
		snapshotResult <- facade.RequestSnapshot(SnapshotRequest{WindowID: "win-1", DocumentID: "doc-1", ActionID: "s1"})
	}()
	snapshotRequest, err := ReadFrame(parentReader)
	if err != nil || snapshotRequest.Type != "snapshot" || snapshotRequest.Snapshot == nil || snapshotRequest.Snapshot.ActionID != "s1" {
		t.Fatalf("unexpected snapshot request: %+v err=%v", snapshotRequest, err)
	}
	state := Snapshot{WindowID: "win-1", DocumentID: "doc-1", ActionID: "s1", Revision: "rev-1", EditSeq: 1,
		Text: "Пока, мир! 😀"}
	if err := WriteFrame(parentWriter, Message{Type: "state", WindowID: "win-1", State: &state}); err != nil {
		t.Fatal(err)
	}
	snap := <-snapshotResult
	if !snap.OK || snap.Value == nil || snap.Value.Text != "Пока, мир! 😀" || snap.Value.ActionID != "s1" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
}

func TestChildBridgeHistorySaveAndUnsolicitedState(t *testing.T) {
	childReader, parentWriter := io.Pipe()
	parentReader, childWriter := io.Pipe()
	bridge := newChildBridge(bridgeHello(), childReader, childWriter)
	defer func() {
		_ = parentReader.Close()
		_ = parentWriter.Close()
		_ = childReader.Close()
		bridge.Close()
		_ = childWriter.Close()
	}()
	facade := NewFacade(bridge)
	var mu sync.Mutex
	var published []Snapshot
	facade.mu.Lock()
	facade.emit = func(topic string, payload any) {
		if topic == "editorwindow.state" {
			mu.Lock()
			if snapshot, ok := payload.(Snapshot); ok {
				published = append(published, snapshot)
			}
			mu.Unlock()
		}
	}
	facade.mu.Unlock()
	bridge.onState(func(snapshot Snapshot) {
		facade.publish("editorwindow.state", snapshot)
	})
	historyResult := make(chan Result[Snapshot], 1)
	go func() {
		historyResult <- facade.History(HistoryRequest{WindowID: "win-1", DocumentID: "doc-1", ActionID: "h1", Direction: "undo"})
	}()
	historyRequest, err := ReadFrame(parentReader)
	if err != nil || historyRequest.Type != "history" || historyRequest.History == nil || historyRequest.History.Direction != "undo" {
		t.Fatalf("unexpected history request: %+v err=%v", historyRequest, err)
	}
	state := Snapshot{WindowID: "win-1", DocumentID: "doc-1", ActionID: "h1", Revision: "rev-1", EditSeq: 0, Text: "Исходный"}
	if err := WriteFrame(parentWriter, Message{Type: "state", WindowID: "win-1", State: &state}); err != nil {
		t.Fatal(err)
	}
	history := <-historyResult
	if !history.OK || history.Value == nil || history.Value.Text != "Исходный" {
		t.Fatalf("unexpected history result: %+v", history)
	}
	// Unsolicited state without an action ID is published to the child UI.
	pushed := Snapshot{WindowID: "win-1", DocumentID: "doc-1", Revision: "rev-2", EditSeq: 4, Dirty: true, Text: "Новый"}
	if err := WriteFrame(parentWriter, Message{Type: "state", WindowID: "win-1", State: &pushed}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		count := len(published)
		mu.Unlock()
		if count == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("unsolicited state was not published")
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	if published[0].Text != "Новый" || !published[0].Dirty || published[0].EditSeq != 4 {
		t.Fatalf("unexpected published state: %+v", published[0])
	}
	mu.Unlock()
	saveResult := make(chan Result[SaveResult], 1)
	go func() {
		saveResult <- facade.Save(SaveRequest{WindowID: "win-1", DocumentID: "doc-1", ActionID: "save1"})
	}()
	saveRequest, err := ReadFrame(parentReader)
	if err != nil || saveRequest.Type != "save" || saveRequest.Save == nil || saveRequest.Save.ActionID != "save1" {
		t.Fatalf("unexpected save request: %+v err=%v", saveRequest, err)
	}
	reply := SaveResult{WindowID: "win-1", DocumentID: "doc-1", ActionID: "save1", Revision: "rev-3", EditSeq: 4, Saved: true}
	if err := WriteFrame(parentWriter, Message{Type: "saveResult", WindowID: "win-1", SaveResult: &reply}); err != nil {
		t.Fatal(err)
	}
	saved := <-saveResult
	if !saved.OK || saved.Value == nil || !saved.Value.Saved || saved.Value.Revision != "rev-3" {
		t.Fatalf("unexpected save result: %+v", saved)
	}
}

func TestChildBridgeInputRequestAndReply(t *testing.T) {
	childReader, parentWriter := io.Pipe()
	parentReader, childWriter := io.Pipe()
	bridge := newChildBridge(bridgeHello(), childReader, childWriter)
	defer func() {
		_ = parentReader.Close()
		_ = parentWriter.Close()
		_ = childReader.Close()
		bridge.Close()
		_ = childWriter.Close()
	}()
	facade := NewFacade(bridge)
	received := make(chan InputRequest, 1)
	bridge.onInputRequest(func(request InputRequest) { received <- request })
	request := InputRequest{WindowID: "win-1", DocumentID: "doc-1", ActionID: "settle1", Reason: "save"}
	if err := WriteFrame(parentWriter, Message{Type: "inputRequest", WindowID: "win-1", InputRequest: &request}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got.ActionID != "settle1" || got.DocumentID != "doc-1" || got.Reason != "save" {
			t.Fatalf("unexpected input request: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("input request was not delivered")
	}
	foreign := facade.ReplyInputState(InputState{WindowID: "win-2", DocumentID: "doc-1", ActionID: "settle1"})
	if foreign.OK || foreign.Error == nil || foreign.Error.Code != "FOREIGN_WINDOW" {
		t.Fatalf("foreign input state was accepted: %+v", foreign)
	}
	replyResult := make(chan Result[Done], 1)
	go func() {
		replyResult <- facade.ReplyInputState(InputState{WindowID: "win-1", DocumentID: "doc-1", ActionID: "settle1",
			Revision: "rev-1", EditSeq: 2, Dirty: true})
	}()
	frame, err := ReadFrame(parentReader)
	if err != nil || frame.Type != "inputState" || frame.InputState == nil ||
		frame.InputState.ActionID != "settle1" || !frame.InputState.Dirty || frame.InputState.EditSeq != 2 {
		t.Fatalf("unexpected child input state frame: %+v err=%v", frame, err)
	}
	if reply := <-replyResult; !reply.OK {
		t.Fatalf("input state reply failed: %+v", reply)
	}
	// A request bound to another document closes the child bridge.
	foreignRequest := InputRequest{WindowID: "win-1", DocumentID: "other", ActionID: "bad"}
	if err := WriteFrame(parentWriter, Message{Type: "inputRequest", WindowID: "win-1", InputRequest: &foreignRequest}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !bridge.Closed() {
		if time.Now().After(deadline) {
			t.Fatal("foreign input request did not close the bridge")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestChildBridgeReportsGeometry(t *testing.T) {
	childReader, parentWriter := io.Pipe()
	parentReader, childWriter := io.Pipe()
	bridge := newChildBridge(bridgeHello(), childReader, childWriter)
	defer func() {
		_ = parentReader.Close()
		_ = parentWriter.Close()
		_ = childReader.Close()
		bridge.Close()
		_ = childWriter.Close()
	}()
	facade := NewFacade(bridge)
	foreign := facade.ReportGeometry(Geometry{WindowID: "win-2", DocumentID: "doc-1", Width: 800, Height: 600})
	if foreign.OK || foreign.Error == nil || foreign.Error.Code != "FOREIGN_WINDOW" {
		t.Fatalf("foreign geometry was accepted: %+v", foreign)
	}
	invalid := facade.ReportGeometry(Geometry{WindowID: "win-1", DocumentID: "doc-1", Width: 10, Height: 10})
	if invalid.OK || invalid.Error == nil || invalid.Error.Code != "INVALID_EDITOR_REQUEST" {
		t.Fatalf("invalid geometry was accepted: %+v", invalid)
	}
	result := make(chan Result[Done], 1)
	go func() {
		result <- facade.ReportGeometry(Geometry{WindowID: "win-1", DocumentID: "doc-1",
			X: 40, Y: 50, Width: 900, Height: 700, Maximized: true})
	}()
	frame, err := ReadFrame(parentReader)
	if err != nil || frame.Type != "geometry" || frame.Geometry == nil || frame.Geometry.Width != 900 ||
		!frame.Geometry.Maximized || frame.Geometry.WindowID != "win-1" {
		t.Fatalf("unexpected geometry frame: %+v err=%v", frame, err)
	}
	if reply := <-result; !reply.OK {
		t.Fatalf("geometry report failed: %+v", reply)
	}
}

func TestChildBridgeDisconnectFailsPendingRequest(t *testing.T) {
	childReader, parentWriter := io.Pipe()
	parentReader, childWriter := io.Pipe()
	bridge := newChildBridge(bridgeHello(), childReader, childWriter)
	facade := NewFacade(bridge)
	result := make(chan Result[Ack], 1)
	go func() {
		result <- facade.ApplyChange(ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a1", EditSeq: 0,
			Changes: []EditSpan{{From: 0, To: 0, Text: "x"}}})
	}()
	if _, err := ReadFrame(parentReader); err != nil {
		t.Fatal(err)
	}
	_ = parentWriter.Close()
	got := <-result
	if got.OK || got.Error == nil || got.Error.Code != "EDITOR_WINDOW_DISCONNECTED" || !got.Error.Retryable {
		t.Fatalf("expected disconnect failure, got %+v", got)
	}
	if !bridge.Closed() {
		t.Fatal("bridge did not close after channel loss")
	}
	_ = childWriter.Close()
	_ = parentReader.Close()
}

func TestChildBridgeRejectsForeignResponse(t *testing.T) {
	childReader, parentWriter := io.Pipe()
	parentReader, childWriter := io.Pipe()
	bridge := newChildBridge(bridgeHello(), childReader, childWriter)
	facade := NewFacade(bridge)
	result := make(chan Result[Ack], 1)
	go func() {
		result <- facade.ApplyChange(ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a1", EditSeq: 0,
			Changes: []EditSpan{{From: 0, To: 0, Text: "x"}}})
	}()
	if _, err := ReadFrame(parentReader); err != nil {
		t.Fatal(err)
	}
	foreign := Ack{WindowID: "win-2", DocumentID: "doc-1", ActionID: "a1", EditSeq: 1, Accepted: true}
	if err := WriteFrame(parentWriter, Message{Type: "ack", WindowID: "win-2", Ack: &foreign}); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.OK || got.Error == nil {
		t.Fatalf("foreign ack was accepted: %+v", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := bridge.request(ctx, "probe", Message{Type: "ping", WindowID: "win-1"}); !errors.Is(err, ErrForeignID) && !errors.Is(err, ErrClosed) {
		t.Fatalf("expected closed bridge after foreign response, got %v", err)
	}
	_ = parentWriter.Close()
	_ = childWriter.Close()
}
