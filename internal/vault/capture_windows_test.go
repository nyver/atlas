package vault

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

func prepareCapture(t *testing.T, w *Workspace, operationID, destination string) CaptureTarget {
	t.Helper()
	target, err := w.PrepareCapture(t.Context(), CapturePrepareInput{OperationID: operationID, Destination: destination})
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func captureText(t *testing.T, w *Workspace, operationID, destination, text, normalize string, guard func() error) NoteResult {
	t.Helper()
	result, err := w.Capture(t.Context(), CaptureInput{
		OperationID: operationID, Destination: destination, Text: text, NormalizeEOL: normalize,
	}, guard)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestCaptureAppendAllowsFirstEditorDraft(t *testing.T) {
	w, _ := workspace(t, "base")
	create := uuid.NewString()
	prepareCapture(t, w, create, CaptureToday)
	captureText(t, w, create, CaptureToday, "first", "", nil)
	op := uuid.NewString()
	prepareCapture(t, w, op, CaptureToday)
	doc := captureText(t, w, op, CaptureToday, "second", "", nil)
	if doc.Created {
		t.Fatal("expected append")
	}
	if err := w.PutDraft(DraftInput{FileID: doc.Node.ID, BaseRevision: doc.Revision, Text: "first edit", EditSeq: 1}); err != nil {
		t.Fatal(err)
	}
	recovered, err := w.CollectRecovery()
	if err != nil || len(recovered.Drafts) != 1 || recovered.Drafts[0].Draft.Text != "first edit" {
		t.Fatalf("missing first edit: %+v, %v", recovered, err)
	}
}

func TestInboxCaptureDestinationsAndReplay(t *testing.T) {
	w, _ := workspace(t, "base")
	now := time.Date(2026, 12, 20, 14, 35, 9, 0, time.Local)
	w.clock = func() time.Time { return now }
	op1 := uuid.NewString()
	firstTarget := prepareCapture(t, w, op1, CaptureInbox)
	wantPath := "Inbox/2026-12-20_14-35-09-" + op1 + ".md"
	if firstTarget.Path != wantPath || firstTarget.Exists || firstTarget.Revision != "" {
		t.Fatalf("inbox target: %+v", firstTarget)
	}
	first := captureText(t, w, op1, CaptureInbox, "{{date}}", "", nil)
	if !first.Created || first.Node.Path != wantPath || readDisk(t, w, first.Node) != "{{date}}" {
		t.Fatalf("first inbox capture: %+v", first)
	}
	if first.Revision != revision([]byte("{{date}}")) {
		t.Fatalf("literal revision: %+v", first)
	}
	op2 := uuid.NewString()
	secondTarget := prepareCapture(t, w, op2, CaptureInbox)
	if secondTarget.Path == firstTarget.Path {
		t.Fatal("two sends in one second share an inbox path")
	}
	second := captureText(t, w, op2, CaptureInbox, "{{date}}", "", nil)
	if !second.Created || readDisk(t, w, second.Node) != "{{date}}" {
		t.Fatalf("second inbox capture: %+v", second)
	}
	if readDisk(t, w, first.Node) != "{{date}}" {
		t.Fatal("first inbox file changed")
	}
	replay := captureText(t, w, op1, CaptureInbox, "{{date}}", "", nil)
	if replay.Node.ID != first.Node.ID || replay.Revision != first.Revision || !replay.Created {
		t.Fatalf("replayed capture: %+v", replay)
	}
	entries, err := os.ReadDir(filepath.Join(w.RootPath, "Inbox"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("inbox entries = %v, %v", entries, err)
	}
	if _, err := w.Capture(t.Context(), CaptureInput{
		OperationID: op1, Destination: CaptureInbox, Text: "другой текст",
	}, nil); !errors.Is(err, ErrOperation) {
		t.Fatalf("changed replay accepted: %v", err)
	}
	status := w.Operation(op1)
	if status.Status != "saved" || status.Receipt == nil || status.Receipt.Path != wantPath ||
		!status.Receipt.Created || status.Receipt.Revision != first.Revision {
		t.Fatalf("inbox operation receipt: %+v", status)
	}
}

func TestInboxCaptureRefusesUnsafeDestination(t *testing.T) {
	w, _ := workspace(t, "base")
	putFile(t, filepath.Join(w.RootPath, "Inbox"), "занято файлом")
	if _, err := w.PrepareCapture(t.Context(), CapturePrepareInput{
		OperationID: uuid.NewString(), Destination: CaptureInbox,
	}); !errors.Is(err, ErrTarget) {
		t.Fatalf("inbox occupied by file accepted at prepare: %v", err)
	}

	// A target object appearing after prepare is never overwritten.
	w2, _ := workspace(t, "base")
	op := uuid.NewString()
	target := prepareCapture(t, w2, op, CaptureInbox)
	if err := os.MkdirAll(filepath.Join(w2.RootPath, "Inbox"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w2.RootPath, target.Path), "чужой")
	if _, err := w2.Capture(t.Context(), CaptureInput{
		OperationID: op, Destination: CaptureInbox, Text: "мой текст",
	}, nil); !errors.Is(err, ErrTarget) {
		t.Fatalf("occupied target accepted: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(w2.RootPath, target.Path)); err != nil || string(data) != "чужой" {
		t.Fatalf("occupied target overwritten: %q, %v", data, err)
	}

	w3, _ := workspace(t, "base")
	outside := t.TempDir()
	junction(t, filepath.Join(w3.RootPath, "Inbox"), outside)
	if _, err := w3.PrepareCapture(t.Context(), CapturePrepareInput{
		OperationID: uuid.NewString(), Destination: CaptureInbox,
	}); !errors.Is(err, platform.ErrBoundary) {
		t.Fatalf("junction inbox accepted: %v", err)
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("outside directory changed: %v, %v", entries, err)
	}
}

func TestCaptureDailyCreationBoundaryTemplateAndEncoding(t *testing.T) {
	w, _ := workspace(t, "base")
	if err := os.MkdirAll(filepath.Join(w.RootPath, "Templates"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w.RootPath, "Templates", "Day.md"), "# {{date}}\n\nШаблон\n")
	settings := DefaultNotesSettings()
	settings.DailyTemplate = "Day.md"
	if err := WriteNotesSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(w.RootPath, "Daily", "2028", "02"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w.RootPath, "Daily", "2028", "02", "2028-02-29.md"), "вчера")
	now := time.Date(2028, 3, 1, 0, 0, 5, 0, time.Local)
	w.clock = func() time.Time { return now }
	op1 := uuid.NewString()
	target := prepareCapture(t, w, op1, CaptureToday)
	if target.Path != "Daily/2028/03/2028-03-01.md" || target.Exists {
		t.Fatalf("first daily capture target: %+v", target)
	}
	first := captureText(t, w, op1, CaptureToday, "первый", "", nil)
	if !first.Created || first.Node.Path != target.Path {
		t.Fatalf("first daily capture: %+v", first)
	}
	want := "# 2028-03-01\n\nШаблон\n\nпервый"
	if got := readDisk(t, w, first.Node); got != want {
		t.Fatalf("first daily content = %q, want %q", got, want)
	}
	if got := readDisk(t, w, Node{Path: "Daily/2028/02/2028-02-29.md"}); got != "вчера" {
		t.Fatalf("yesterday changed: %q", got)
	}
	// The existing note is appended without reading the template again.
	if err := os.Remove(filepath.Join(w.RootPath, "Templates", "Day.md")); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2028, 3, 1, 0, 0, 6, 0, time.Local)
	op2 := uuid.NewString()
	existingTarget := prepareCapture(t, w, op2, CaptureToday)
	if !existingTarget.Exists || existingTarget.Path != target.Path || existingTarget.Revision != first.Revision {
		t.Fatalf("second daily capture target: %+v", existingTarget)
	}
	second := captureText(t, w, op2, CaptureToday, "второй", "", nil)
	if second.Created || second.Node.ID != first.Node.ID {
		t.Fatalf("second daily capture: %+v", second)
	}
	want += "\n\nвторой"
	if got := readDisk(t, w, first.Node); got != want {
		t.Fatalf("second daily content = %q, want %q", got, want)
	}

	// A new day without a template creates exactly the captured text.
	settings.DailyTemplate = ""
	if err := WriteNotesSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2028, 3, 2, 9, 15, 0, 0, time.Local)
	op3 := uuid.NewString()
	plainTarget := prepareCapture(t, w, op3, CaptureToday)
	if plainTarget.Exists || plainTarget.Path != "Daily/2028/03/2028-03-02.md" {
		t.Fatalf("plain daily target: %+v", plainTarget)
	}
	plain := captureText(t, w, op3, CaptureToday, "без шаблона", "", nil)
	if got := readDisk(t, w, plain.Node); got != "без шаблона" {
		t.Fatalf("plain daily content: %q", got)
	}

	// Existing BOM and CRLF are preserved when appending.
	w2, _ := workspace(t, "base")
	if err := os.MkdirAll(filepath.Join(w2.RootPath, "Daily", "2028", "03"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w2.RootPath, "Daily", "2028", "03", "2028-03-01.md"), "\ufeff# День\r\n\r\nтекст\r\n")
	w2.clock = func() time.Time { return time.Date(2028, 3, 1, 12, 0, 0, 0, time.Local) }
	op4 := uuid.NewString()
	existing := prepareCapture(t, w2, op4, CaptureToday)
	if !existing.Exists || existing.Revision != revision([]byte("\ufeff# День\r\n\r\nтекст\r\n")) {
		t.Fatalf("BOM/CRLF target: %+v", existing)
	}
	appended := captureText(t, w2, op4, CaptureToday, "добавка", "", nil)
	expectedRaw := "\ufeff# День\r\n\r\nтекст\r\n\r\nдобавка"
	if appended.Created {
		t.Fatalf("append reported creation: %+v", appended)
	}
	data, err := os.ReadFile(filepath.Join(w2.RootPath, "Daily", "2028", "03", "2028-03-01.md"))
	if err != nil || string(data) != expectedRaw {
		t.Fatalf("BOM/CRLF append bytes = %q, %v", data, err)
	}
	if appended.Revision != revision([]byte(expectedRaw)) {
		t.Fatalf("append revision: %+v", appended)
	}
}

func TestAppendCaptureBlockSeparators(t *testing.T) {
	for name, test := range map[string]struct{ previous, addition, want string }{
		"empty":    {"", "текст", "текст"},
		"plain":    {"base", "текст", "base\n\nтекст"},
		"one eol":  {"base\n", "текст", "base\n\nтекст"},
		"two eols": {"base\n\n", "текст", "base\n\nтекст"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := appendCaptureBlock(test.previous, test.addition); got != test.want {
				t.Fatalf("appendCaptureBlock(%q, %q) = %q, want %q", test.previous, test.addition, got, test.want)
			}
		})
	}
}

func TestCaptureDailyConflictsNormalizationLimitsAndRecovery(t *testing.T) {
	w, _ := workspace(t, "base")
	settings := DefaultNotesSettings()
	settings.DailyMask = "Notes/YYYY-MM-DD.md"
	if err := WriteNotesSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 5, 6, 12, 0, 0, 0, time.Local)
	w.clock = func() time.Time { return now }
	if err := os.MkdirAll(filepath.Join(w.RootPath, "Notes"), 0700); err != nil {
		t.Fatal(err)
	}
	dailyPath := "Notes/2027-05-06.md"
	putFile(t, filepath.Join(w.RootPath, dailyPath), "исходный")

	// External revision change after prepare is rejected.
	op := uuid.NewString()
	prepareCapture(t, w, op, CaptureToday)
	putFile(t, filepath.Join(w.RootPath, dailyPath), "изменённый")
	if _, err := w.Capture(t.Context(), CaptureInput{
		OperationID: op, Destination: CaptureToday, Text: "добавить",
	}, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("external conflict accepted: %v", err)
	}
	if got := readDisk(t, w, Node{Path: dailyPath}); got != "изменённый" {
		t.Fatalf("conflicting file changed: %q", got)
	}
	op = uuid.NewString()
	prepareCapture(t, w, op, CaptureToday)
	captureText(t, w, op, CaptureToday, "после", "", nil)
	if got := readDisk(t, w, Node{Path: dailyPath}); got != "изменённый\n\nпосле" {
		t.Fatalf("capture after conflict: %q", got)
	}

	// A file appearing between absent prepare and publish is a conflict, not a merge.
	now = time.Date(2027, 5, 7, 12, 0, 0, 0, time.Local)
	raceOp := uuid.NewString()
	raceTarget := prepareCapture(t, w, raceOp, CaptureToday)
	putFile(t, filepath.Join(w.RootPath, raceTarget.Path), "внешний")
	if _, err := w.Capture(t.Context(), CaptureInput{
		OperationID: raceOp, Destination: CaptureToday, Text: "мой",
	}, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("creation race accepted: %v", err)
	}
	if got := readDisk(t, w, Node{Path: raceTarget.Path}); got != "внешний" {
		t.Fatalf("race overwritten: %q", got)
	}

	// Mixed line endings require explicit normalization; a known failure keeps the file intact.
	now = time.Date(2027, 5, 8, 12, 0, 0, 0, time.Local)
	mixedPath := "Notes/2027-05-08.md"
	putFile(t, filepath.Join(w.RootPath, mixedPath), "one\r\ntwo\nthree")
	mixedOp := uuid.NewString()
	prepareCapture(t, w, mixedOp, CaptureToday)
	if _, err := w.Capture(t.Context(), CaptureInput{
		OperationID: mixedOp, Destination: CaptureToday, Text: "четыре",
	}, nil); !errors.Is(err, ErrNormalize) {
		t.Fatalf("mixed endings accepted: %v", err)
	}
	if got := readDisk(t, w, Node{Path: mixedPath}); got != "one\r\ntwo\nthree" {
		t.Fatalf("mixed file changed after refusal: %q", got)
	}
	normalizedOp := uuid.NewString()
	prepareCapture(t, w, normalizedOp, CaptureToday)
	captureText(t, w, normalizedOp, CaptureToday, "четыре", "LF", nil)
	if got := readDisk(t, w, Node{Path: mixedPath}); got != "one\ntwo\nthree\n\nчетыре" {
		t.Fatalf("normalized capture: %q", got)
	}

	// Size limit leaves the original file untouched.
	now = time.Date(2027, 5, 9, 12, 0, 0, 0, time.Local)
	bigPath := "Notes/2027-05-09.md"
	big := strings.Repeat("a", MaxText-10)
	putFile(t, filepath.Join(w.RootPath, bigPath), big)
	bigOp := uuid.NewString()
	prepareCapture(t, w, bigOp, CaptureToday)
	if _, err := w.Capture(t.Context(), CaptureInput{
		OperationID: bigOp, Destination: CaptureToday, Text: "добавка",
	}, nil); !errors.Is(err, ErrExceeded) {
		t.Fatalf("oversized append accepted: %v", err)
	}
	if got := readDisk(t, w, Node{Path: bigPath}); got != big {
		t.Fatal("oversized append changed the original")
	}

	// A pending draft for the target blocks the append.
	now = time.Date(2027, 5, 10, 12, 0, 0, 0, time.Local)
	draftPath := "Notes/2027-05-10.md"
	putFile(t, filepath.Join(w.RootPath, draftPath), "основа")
	node, err := w.lookup(draftPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := readNote(t, w, node)
	if err := w.PutDraft(DraftInput{FileID: node.ID, BaseRevision: doc.Revision, Text: "черновик", EditSeq: 3}); err != nil {
		t.Fatal(err)
	}
	draftOp := uuid.NewString()
	prepareCapture(t, w, draftOp, CaptureToday)
	if _, err := w.Capture(t.Context(), CaptureInput{
		OperationID: draftOp, Destination: CaptureToday, Text: "захват",
	}, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("pending draft accepted: %v", err)
	}
	if got := readDisk(t, w, node); got != "основа" {
		t.Fatalf("draft target changed: %q", got)
	}

	// An unresolved recovery journal blocks the append without writing.
	now = time.Date(2027, 5, 11, 12, 0, 0, 0, time.Local)
	recoveryPath := "Notes/2027-05-11.md"
	putFile(t, filepath.Join(w.RootPath, recoveryPath), "основа")
	parentDir, err := w.directory("Notes")
	if err != nil {
		t.Fatal(err)
	}
	parentID := parentDir.Info.ID
	parentDir.Close()
	stem := tempPrefix + uuid.NewString()
	record := Recovery{
		ID: uuid.NewString(), Path: recoveryPath, ParentID: parentID,
		Before: revision([]byte("другое")), After: revision([]byte("цель")),
		Stage: stem + ".tmp", Backup: stem + ".bak", EditSeq: 1,
	}
	putFile(t, filepath.Join(w.RootPath, "Notes", record.Stage), "цель")
	if err := w.writeRecovery(record); err != nil {
		t.Fatal(err)
	}
	recoveryOp := uuid.NewString()
	prepareCapture(t, w, recoveryOp, CaptureToday)
	if _, err := w.Capture(t.Context(), CaptureInput{
		OperationID: recoveryOp, Destination: CaptureToday, Text: "захват",
	}, nil); !errors.Is(err, ErrUncertain) {
		t.Fatalf("unresolved recovery accepted: %v", err)
	}
	if got := readDisk(t, w, Node{Path: recoveryPath}); got != "основа" {
		t.Fatalf("recovery target changed: %q", got)
	}
}

var _ = fs.ErrNotExist
