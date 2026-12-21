package editorwindow

import (
	"errors"
	"testing"
)

func sessionHello() Hello {
	return Hello{Token: "0123456789abcdef-token", WindowID: "win-1", SessionID: "session-1",
		DocumentID: "doc-1", FileID: "file-1", Path: "Заметка.md", Revision: "rev-1",
		Text: "Привет, мир! 😀"}
}

func TestOwnerRepeatActionReturnsPreviousResult(t *testing.T) {
	owner := NewOwner(sessionHello())
	change := ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a1", EditSeq: 0,
		Changes: []EditSpan{{From: 0, To: 6, Text: "Пока"}}}
	first := owner.Apply(change)
	if !first.Accepted || first.EditSeq != 1 || owner.Current().Text != "Пока, мир! 😀" {
		t.Fatalf("unexpected first result: %+v text=%q", first, owner.Current().Text)
	}
	repeat := owner.Apply(change)
	if repeat != first {
		t.Fatalf("repeat returned different result: %+v != %+v", repeat, first)
	}
	if current := owner.Current(); current.EditSeq != 1 || current.Text != "Пока, мир! 😀" {
		t.Fatalf("repeat mutated state: %+v", current)
	}
}

func TestOwnerSkipRequestsSnapshotAndConcurrentInputConflicts(t *testing.T) {
	owner := NewOwner(sessionHello())
	skipped := owner.Apply(ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a2", EditSeq: 5,
		Changes: []EditSpan{{From: 0, To: 0, Text: "x"}}})
	if skipped.Accepted || skipped.Reason != "snapshot" || skipped.EditSeq != 0 {
		t.Fatalf("expected snapshot request, got %+v", skipped)
	}
	if owner.Current().Text != "Привет, мир! 😀" {
		t.Fatal("skipped batch changed text")
	}
	first := ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a1", EditSeq: 0,
		Changes: []EditSpan{{From: 0, To: 0, Text: "1:"}}}
	second := ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a2", EditSeq: 0,
		Changes: []EditSpan{{From: 0, To: 0, Text: "2:"}}}
	if ack := owner.Apply(first); !ack.Accepted {
		t.Fatalf("first concurrent input rejected: %+v", ack)
	}
	conflict := owner.Apply(second)
	if conflict.Accepted || conflict.Reason != "snapshot" || conflict.EditSeq != 1 {
		t.Fatalf("second concurrent input was not rejected: %+v", conflict)
	}
	if text := owner.Current().Text; text != "1:Привет, мир! 😀" {
		t.Fatalf("concurrent input overwrote accepted text: %q", text)
	}
}

func TestChildHoldsOnePacketUntilConfirmation(t *testing.T) {
	child := NewChildEditor(sessionHello())
	owner := NewOwner(sessionHello())
	msg, send, err := child.Submit("a1", []EditSpan{{From: 0, To: 6, Text: "Пока"}})
	if err != nil || !send || msg.Change.EditSeq != 0 || child.PendingAction() != "a1" {
		t.Fatalf("first submit failed: msg=%+v send=%v err=%v", msg, send, err)
	}
	held, send, err := child.Submit("a2", []EditSpan{{From: 0, To: 4, Text: "Ну"}})
	if err != nil || send || child.HeldCount() != 1 || child.PendingAction() != "a1" {
		t.Fatalf("second submit was not held: msg=%+v send=%v err=%v", held, send, err)
	}
	if child.LocalText() != "Ну, мир! 😀" {
		t.Fatalf("local text lost held input: %q", child.LocalText())
	}
	ack := owner.Apply(*msg.Change)
	next, matched, err := child.HandleAck(ack)
	if err != nil || !matched || next.Type != "change" || next.Change.ActionID != "a2" || next.Change.EditSeq != 1 {
		t.Fatalf("held packet was not released: next=%+v matched=%v err=%v", next, matched, err)
	}
	if child.BaseSeq() != 1 || child.ConfirmedText() != "Пока, мир! 😀" {
		t.Fatalf("confirmation state incorrect: seq=%d confirmed=%q", child.BaseSeq(), child.ConfirmedText())
	}
	ack2 := owner.Apply(*next.Change)
	if _, matched, err := child.HandleAck(ack2); err != nil || !matched {
		t.Fatalf("second ack failed: matched=%v err=%v", matched, err)
	}
	if owner.Current().Text != child.ConfirmedText() || !child.CanSave() {
		t.Fatalf("states diverged: owner=%q child=%q", owner.Current().Text, child.ConfirmedText())
	}
}

func TestChildRequestsSnapshotOnSkipAndIgnoresLateAck(t *testing.T) {
	child := NewChildEditor(sessionHello())
	owner := NewOwner(sessionHello())
	msg, _, err := child.Submit("a1", []EditSpan{{From: 0, To: 0, Text: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	// Another client advances the owner first: the same editSeq conflicts.
	other := ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "other", EditSeq: 0,
		Changes: []EditSpan{{From: 0, To: 0, Text: "y"}}}
	if ack := owner.Apply(other); !ack.Accepted {
		t.Fatal("other change rejected")
	}
	rejected := owner.Apply(*msg.Change)
	if rejected.Accepted || rejected.Reason != "snapshot" {
		t.Fatalf("expected rejection: %+v", rejected)
	}
	request, matched, err := child.HandleAck(rejected)
	if err != nil || !matched || request.Type != "snapshot" || request.Snapshot == nil || request.Snapshot.AfterSeq != 0 {
		t.Fatalf("expected snapshot request: %+v matched=%v err=%v", request, matched, err)
	}
	if child.CanSave() {
		t.Fatal("save must be blocked while unconfirmed input exists")
	}
	// A late ack for an unknown action must be ignored.
	late := Ack{WindowID: "win-1", DocumentID: "doc-1", ActionID: "unknown", EditSeq: 9, Accepted: true}
	if _, matched, err := child.HandleAck(late); err != nil || matched {
		t.Fatalf("late ack was accepted: matched=%v err=%v", matched, err)
	}
	snapshot := owner.Snapshot(SnapshotRequest{WindowID: "win-1", DocumentID: "doc-1"})
	if snapshot.Text != "yПривет, мир! 😀" || snapshot.EditSeq != 1 {
		t.Fatalf("unexpected owner snapshot: %+v", snapshot)
	}
}

func TestChildComparesUnconfirmedTextAndReconciles(t *testing.T) {
	child := NewChildEditor(sessionHello())
	owner := NewOwner(sessionHello())
	msg, _, err := child.Submit("a1", []EditSpan{{From: 0, To: 6, Text: "Пока"}})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a skipped event: owner has a different text with a newer seq.
	owner.Apply(ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "other", EditSeq: 0,
		Changes: []EditSpan{{From: 0, To: 6, Text: "Иное"}}})
	rejected := owner.Apply(*msg.Change)
	request, _, _ := child.HandleAck(rejected)
	if request.Type != "snapshot" {
		t.Fatal("expected snapshot request")
	}
	snapshot := owner.Snapshot(*request.Snapshot)
	child.HandleSnapshot(snapshot)
	local, server, needed := child.Comparison()
	if !needed || local != "Пока, мир! 😀" || server != "Иное, мир! 😀" {
		t.Fatalf("comparison lost a variant: local=%q server=%q needed=%v", local, server, needed)
	}
	if child.CanSave() {
		t.Fatal("save must stay blocked during comparison")
	}
	if _, _, err := child.Submit("a2", []EditSpan{{From: 0, To: 0, Text: "z"}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("input during comparison should be rejected, got %v", err)
	}
	resolve, send, err := child.ResolveKeepLocal("resolve-1")
	if err != nil || !send || resolve.Change.EditSeq != 1 || resolve.Change.Changes[0].Text != "Пока, мир! 😀" {
		t.Fatalf("keep-local did not produce verified change: %+v send=%v err=%v", resolve, send, err)
	}
	ack := owner.Apply(*resolve.Change)
	if !ack.Accepted {
		t.Fatalf("owner rejected resolution: %+v", ack)
	}
	if _, matched, err := child.HandleAck(ack); err != nil || !matched {
		t.Fatalf("resolution ack failed: %v", err)
	}
	if !child.CanSave() || child.LocalText() != owner.Current().Text {
		t.Fatalf("child not reconciled: canSave=%v local=%q owner=%q",
			child.CanSave(), child.LocalText(), owner.Current().Text)
	}
}

func TestChildEqualSnapshotReleasesConflict(t *testing.T) {
	child := NewChildEditor(sessionHello())
	owner := NewOwner(sessionHello())
	msg, _, _ := child.Submit("a1", []EditSpan{{From: 0, To: 0, Text: "x"}})
	owner.Apply(ChangeBatch{WindowID: "win-1", DocumentID: "doc-1", ActionID: "other", EditSeq: 0,
		Changes: []EditSpan{{From: 0, To: 0, Text: "x"}}})
	request, _, _ := child.HandleAck(owner.Apply(*msg.Change))
	child.HandleSnapshot(owner.Snapshot(*request.Snapshot))
	if _, _, needed := child.Comparison(); needed {
		t.Fatal("identical text still requires comparison")
	}
	if !child.CanSave() {
		t.Fatal("identical snapshot did not release save block")
	}
}

func TestChildDisconnectPreservesUnconfirmedText(t *testing.T) {
	child := NewChildEditor(sessionHello())
	msg, _, err := child.Submit("a1", []EditSpan{{From: 0, To: 6, Text: "Пока"}})
	if err != nil || msg.Change == nil {
		t.Fatal(err)
	}
	if _, _, err := child.Submit("a2", []EditSpan{{From: 0, To: 0, Text: "!"}}); err != nil {
		t.Fatal(err)
	}
	child.Disconnect()
	if child.Connected() || child.CanSave() {
		t.Fatal("disconnect did not block saving")
	}
	if child.LocalText() != "!Пока, мир! 😀" || child.PendingAction() != "a1" {
		t.Fatalf("unconfirmed input lost after disconnect: %q pending=%q", child.LocalText(), child.PendingAction())
	}
	if _, _, err := child.Submit("a3", []EditSpan{{From: 0, To: 0, Text: "?"}}); !errors.Is(err, ErrClosed) {
		t.Fatalf("submit after disconnect should fail with ErrClosed, got %v", err)
	}
	// Late ack after disconnect does not release the blocked state.
	if _, matched, err := child.HandleAck(Ack{WindowID: "win-1", DocumentID: "doc-1", ActionID: "a1", EditSeq: 1, Accepted: true}); matched || err != nil {
		t.Fatalf("late ack handled after disconnect: matched=%v err=%v", matched, err)
	}
	if child.CanSave() {
		t.Fatal("late ack unblocked saving after disconnect")
	}
}

func TestApplySpansUsesUTF16Offsets(t *testing.T) {
	text := "Привет 😀 мир"
	// "Привет " is 7 units; emoji is 2 units; after emoji offset is 9.
	updated, err := ApplySpans(text, []EditSpan{{From: 7, To: 9, Text: "🙂"}})
	if err != nil || updated != "Привет 🙂 мир" {
		t.Fatalf("UTF-16 emoji edit failed: %q err=%v", updated, err)
	}
	if _, err := ApplySpans(text, []EditSpan{{From: 8, To: 9, Text: "x"}}); err == nil {
		t.Fatal("split surrogate position was accepted")
	}
	overlap, err := ApplySpans("abcdef", []EditSpan{{From: 1, To: 4, Text: "x"}, {From: 2, To: 5, Text: "y"}})
	if err == nil || overlap != "abcdef" {
		t.Fatalf("overlapping spans were accepted or mutated text: %q err=%v", overlap, err)
	}
}
