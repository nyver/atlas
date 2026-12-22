package editorwindow

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Opt-in smoke test for the packaged WebView2 bridge. The editor runs with
// a synthetic document and no vault access. Its first geometry report means
// Vue mounted, subscribed and read the initial state through GetInfo.
func TestDesktopEditorSnapshot(t *testing.T) {
	exe := os.Getenv("ATLAS_TEST_DESKTOP")
	if exe == "" {
		t.Skip("set ATLAS_TEST_DESKTOP to the built Atlas executable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	hello := Hello{Token: uuid.NewString(), WindowID: uuid.NewString(), SessionID: uuid.NewString(), DocumentID: uuid.NewString(),
		FileID: uuid.NewString(), Path: "Sample.md", Title: "Atlas test", Text: "before", Revision: "first", EditSeq: 7, Dirty: true}
	process, err := Start(ctx, exe, hello)
	if err != nil {
		t.Fatal(err)
	}
	defer process.Stop()
	send := func(msg Message) {
		t.Helper()
		msg.WindowID = hello.WindowID
		if err := process.Send(ctx, msg); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(kind string) Message {
		t.Helper()
		for {
			msg, err := process.Receive(ctx)
			if err != nil {
				t.Fatalf("waiting for %s: %v", kind, err)
			}
			if msg.Type == kind {
				return msg
			}
			if msg.Type != "geometry" {
				t.Fatalf("unexpected frame %q", msg.Type)
			}
		}
	}
	receive("geometry")
	check := func(seq uint64, revision string) {
		t.Helper()
		action := uuid.NewString()
		send(Message{Type: "inputRequest", InputRequest: &InputRequest{WindowID: hello.WindowID, DocumentID: hello.DocumentID, ActionID: action, Reason: "save"}})
		state := receive("inputState").InputState
		if state == nil || state.ActionID != action || state.EditSeq != seq || state.Revision != revision || state.Conflict || state.Dirty || state.Error != "" {
			t.Fatalf("unexpected input confirmation for version %d", seq)
		}
	}
	check(7, "first")
	send(Message{Type: "state", State: &Snapshot{WindowID: hello.WindowID, DocumentID: hello.DocumentID, EditSeq: 8, Revision: "second", Text: "after", Dirty: false}})
	check(8, "second")
	send(Message{Type: "close"})
}
