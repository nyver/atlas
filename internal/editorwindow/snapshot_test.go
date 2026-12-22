package editorwindow

import (
	"encoding/json"
	"testing"
)

func TestSnapshotAlwaysIncludesDirty(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		raw, err := json.Marshal(Snapshot{Dirty: dirty})
		if err != nil {
			t.Fatal(err)
		}
		var decoded struct{ Dirty *bool }
		if err := json.Unmarshal(raw, &decoded); err != nil || decoded.Dirty == nil || *decoded.Dirty != dirty {
			t.Fatalf("snapshot: %s %v", raw, err)
		}
	}
}

func TestEditorStartsFromSharedVersion(t *testing.T) {
	hello := Hello{WindowID: "w", DocumentID: "d", Text: "a", EditSeq: 8, Dirty: true}
	owner, child := NewOwner(hello), NewChildEditor(hello)
	if got := owner.Current(); got.EditSeq != 8 || !got.Dirty {
		t.Fatalf("initial snapshot: %+v", got)
	}
	message, send, err := child.Submit("append", []EditSpan{{From: 1, To: 1, Text: "b"}})
	if err != nil || !send || message.Change.EditSeq != 8 {
		t.Fatalf("submit: %+v %v", message, err)
	}
	ack := owner.Apply(*message.Change)
	if _, matched, err := child.HandleAck(ack); err != nil || !matched || !ack.Accepted || child.BaseSeq() != 9 || child.ConfirmedText() != "ab" {
		t.Fatalf("ack: %+v %v", ack, err)
	}
}
