package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/platform"
	"atlas/internal/testutil"
	"github.com/google/uuid"
)

func propertyWorkspace(t *testing.T, name string, raw []byte) (*Workspace, Node) {
	t.Helper()
	root, home := t.TempDir(), testutil.TempProfile(t)
	filename := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, raw, 0600); err != nil {
		t.Fatal(err)
	}
	w, err := Open(root, "property-test", home)
	if err != nil {
		t.Fatal(err)
	}
	node, err := w.Lookup(name)
	if err != nil {
		t.Fatal(err)
	}
	return w, node
}

func propertyFile(t *testing.T, w *Workspace, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(w.RootPath, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSavePropertyPreservesBytesCommentsAndTypes(t *testing.T) {
	raw := []byte("\xef\xbb\xbf---\r\n# top comment\r\ntype: microservice # keep\r\nrps: 40000 # load\r\nowner: old-value\r\nquoted: \"a: b\"\r\nnullish: # only comment\r\n---\r\n# Body\r\n\r\nline with 40000 and owner: old-value\r\n")
	w, node := propertyWorkspace(t, "Systems/FCD/data-loader.md", raw)
	doc, err := w.Read(node.ID)
	if err != nil {
		t.Fatal(err)
	}
	revision := doc.Revision
	save := func(key, kind, value string) Receipt {
		t.Helper()
		receipt, err := w.SaveProperty(t.Context(), PropertySaveInput{
			FileID: node.ID, ExpectedRevision: revision, Key: key, Kind: kind, Value: value, OperationID: uuid.NewString(),
		})
		if err != nil {
			t.Fatalf("save %s=%s: %v", key, value, err)
		}
		revision = receipt.Revision
		return receipt
	}
	save("rps", "number", "42000")
	content := propertyFile(t, w, node.Path)
	want := strings.Replace(string(raw), "rps: 40000 # load", "rps: 42000 # load", 1)
	if string(content) != want {
		t.Fatalf("number edit changed unrelated bytes:\n%q\n%q", content, want)
	}
	save("owner", "string", `Команда: "А" #1`)
	content = propertyFile(t, w, node.Path)
	if !strings.HasPrefix(string(content), "\xef\xbb\xbf") || !strings.Contains(string(content), "rps: 42000 # load\r\n") ||
		!strings.Contains(string(content), "owner: \"Команда: \\\"А\\\" #1\"\r\nquoted: \"a: b\"\r\n") ||
		!strings.HasSuffix(string(content), "# Body\r\n\r\nline with 40000 and owner: old-value\r\n") {
		t.Fatalf("string edit broke preservation: %q", content)
	}
	save("enabled", "boolean", "TRUE")
	save("review_on", "date", "2028-02-29")
	save("nullish", "string", "filled")
	save("added", "number", "1.50")
	content = propertyFile(t, w, node.Path)
	for _, snippet := range []string{
		"# top comment\r\n", "type: microservice # keep\r\n", "enabled: true\r\n",
		"review_on: 2028-02-29\r\n", "nullish: filled # only comment\r\n", "added: 1.5\r\n---\r\n",
	} {
		if !strings.Contains(string(content), snippet) {
			t.Fatalf("missing %q in:\n%q", snippet, content)
		}
	}
	if count := strings.Count(string(content), "owner:"); count != 2 {
		t.Fatalf("body owner line was touched: %q", content)
	}
	if bytes.Contains(content, []byte("\n\n")) && bytes.Contains(content, []byte("\r\n\r\n")) == false && bytes.Contains(raw, []byte("\r\n\r\n")) {
		t.Fatalf("line endings normalized")
	}
	updated := doc
	updated.Revision = revision
	if _, err := w.Read(node.ID); err != nil {
		t.Fatal(err)
	}
	// Text outside header still parses with original body and links.
	doc = readNoteForProperty(t, w, node)
	if !strings.Contains(doc.Text, "line with 40000 and owner: old-value") {
		t.Fatal("body changed")
	}
}

func readNoteForProperty(t *testing.T, w *Workspace, node Node) Document {
	t.Helper()
	doc, err := w.Read(node.ID)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestSavePropertyCreatesHeaderAndRejectsInvalidEdits(t *testing.T) {
	w, node := propertyWorkspace(t, "Plain.md", []byte("# Just body\n\ntext\n"))
	doc, err := w.Read(node.ID)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := w.SaveProperty(t.Context(), PropertySaveInput{
		FileID: node.ID, ExpectedRevision: doc.Revision, Key: "owner", Kind: "string",
		Value: `Команда: "А" #1`, OperationID: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	content := propertyFile(t, w, node.Path)
	if string(content) != "---\nowner: \"Команда: \\\"А\\\" #1\"\n---\n# Just body\n\ntext\n" {
		t.Fatalf("created header: %q", content)
	}
	// A missing key is inserted before the closing delimiter, keeping order.
	receipt, err = w.SaveProperty(t.Context(), PropertySaveInput{
		FileID: node.ID, ExpectedRevision: receipt.Revision, Key: "rps", Kind: "number",
		Value: "15", OperationID: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	content = propertyFile(t, w, node.Path)
	if !strings.Contains(string(content), "owner: \"Команда: \\\"А\\\" #1\"\nrps: 15\n---\n") {
		t.Fatalf("inserted key: %q", content)
	}
	// Wrong revision is a conflict and changes nothing.
	before := propertyFile(t, w, node.Path)
	if _, err := w.SaveProperty(t.Context(), PropertySaveInput{
		FileID: node.ID, ExpectedRevision: doc.Revision, Key: "rps", Kind: "number",
		Value: "99", OperationID: uuid.NewString(),
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	if string(propertyFile(t, w, node.Path)) != string(before) {
		t.Fatal("conflict modified file")
	}
	// Invalid values/types and conflicting data.
	badInputs := []PropertySaveInput{
		{Key: "rps", Kind: "number", Value: "NaN"},
		{Key: "rps", Kind: "number", Value: "1e99999"},
		{Key: "flag", Kind: "boolean", Value: "maybe"},
		{Key: "day", Kind: "date", Value: "2027-02-29"},
		{Key: "list", Kind: "list", Value: "x"},
		{Key: "rps", Kind: "number", Value: "1\n---\nbad"},
		{Key: "", Kind: "string", Value: "x"},
	}
	for _, input := range badInputs {
		input.FileID, input.ExpectedRevision, input.OperationID = node.ID, receipt.Revision, uuid.NewString()
		if _, err := w.SaveProperty(t.Context(), input); err == nil {
			t.Fatalf("invalid save accepted: %+v", input)
		}
	}
	if string(propertyFile(t, w, node.Path)) != string(before) {
		t.Fatal("invalid save modified file")
	}
	// Mixed EOL is refused rather than normalized.
	mixedRaw := []byte("---\r\na: 1\n---\r\nbody\n")
	mw, mnode := propertyWorkspace(t, "Mixed.md", mixedRaw)
	mdoc, err := mw.Read(mnode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mw.SaveProperty(t.Context(), PropertySaveInput{
		FileID: mnode.ID, ExpectedRevision: mdoc.Revision, Key: "a", Kind: "number",
		Value: "2", OperationID: uuid.NewString(),
	}); !errors.Is(err, ErrNormalize) {
		t.Fatalf("mixed EOL: %v", err)
	}
	if string(propertyFile(t, mw, mnode.Path)) != string(mixedRaw) {
		t.Fatal("mixed EOL file changed")
	}
	// Malformed YAML, duplicate keys and non-scalar existing values refuse edits.
	for name, raw := range map[string]string{
		"Broken.md":    "---\na: [\n---\nbody",
		"Dup.md":       "---\na: 1\na: 2\n---\nbody",
		"ListValue.md": "---\ntags: [a, b]\n---\nbody",
		"Block.md":     "---\ntext: |\n  one\n  two\n---\nbody",
	} {
		bw, bnode := propertyWorkspace(t, name, []byte(raw))
		bDoc, err := bw.Read(bnode.ID)
		if err != nil {
			t.Fatal(err)
		}
		key := "a"
		if strings.HasPrefix(name, "List") {
			key = "tags"
		} else if strings.HasPrefix(name, "Block") {
			key = "text"
		}
		_, err = bw.SaveProperty(t.Context(), PropertySaveInput{
			FileID: bnode.ID, ExpectedRevision: bDoc.Revision, Key: key, Kind: "string",
			Value: "x", OperationID: uuid.NewString(),
		})
		if err == nil {
			t.Fatalf("%s: unsafe edit accepted", name)
		}
		if string(propertyFile(t, bw, bnode.Path)) != raw {
			t.Fatalf("%s: unsafe edit changed file", name)
		}
	}
}

func TestSavePropertyReplayAndLostResponseReconciliation(t *testing.T) {
	w, node := propertyWorkspace(t, "Replay.md", []byte("---\nrps: 1\n---\nbody\n"))
	doc, err := w.Read(node.ID)
	if err != nil {
		t.Fatal(err)
	}
	operationID := uuid.NewString()
	input := PropertySaveInput{FileID: node.ID, ExpectedRevision: doc.Revision, Key: "rps", Kind: "number",
		Value: "2", OperationID: operationID}
	receipt, err := w.SaveProperty(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	afterFirst := propertyFile(t, w, node.Path)
	// Repeating the same operation is idempotent even after the revision moved.
	if again, replay, err := w.ReplayProperty(input); !replay || err != nil || again.Revision != receipt.Revision {
		t.Fatalf("replay: %+v replay=%v err=%v", again, replay, err)
	}
	if again, err := w.SaveProperty(t.Context(), input); err != nil || again.Revision != receipt.Revision {
		t.Fatalf("repeated save: %+v err=%v", again, err)
	}
	if string(propertyFile(t, w, node.Path)) != string(afterFirst) {
		t.Fatal("replay wrote twice")
	}
	if status := w.Operation(operationID); status.Status != "saved" || status.Receipt == nil || status.Receipt.Revision != receipt.Revision {
		t.Fatalf("operation status: %+v", status)
	}
	// Different parameters under the same operation ID are refused.
	if _, err := w.SaveProperty(t.Context(), PropertySaveInput{FileID: node.ID, ExpectedRevision: doc.Revision,
		Key: "rps", Kind: "number", Value: "3", OperationID: operationID}); !errors.Is(err, ErrOperation) {
		t.Fatalf("operation ID reuse with different input: %v", err)
	}
	// Simulate a lost response after the replacement: the operation reports
	// uncertain first and reconciles to saved by checking the disk revision.
	secondID := uuid.NewString()
	nextRevision := receipt.Revision
	origReplace := w.replace
	lost := false
	w.replace = func(dir *platform.Directory, target, stage, backup string) error {
		if err := origReplace(dir, target, stage, backup); err != nil {
			return err
		}
		if !lost {
			lost = true
			_ = dir.Remove(backup)
		}
		return nil
	}
	secondInput := PropertySaveInput{FileID: node.ID, ExpectedRevision: nextRevision, Key: "rps", Kind: "number",
		Value: "5", OperationID: secondID}
	if _, err := w.SaveProperty(t.Context(), secondInput); !errors.Is(err, ErrUncertain) {
		t.Fatalf("expected uncertain save, got %v", err)
	}
	diskAfter := propertyFile(t, w, node.Path)
	if !strings.Contains(string(diskAfter), "rps: 5") {
		t.Fatalf("replacement did not happen: %q", diskAfter)
	}
	status := w.Operation(secondID)
	if status.Status != "saved" || status.Receipt == nil || status.Receipt.Revision == "" {
		t.Fatalf("uncertain operation did not reconcile: %+v", status)
	}
	// Replaying after reconciliation returns the same receipt without writing.
	if again, replay, err := w.ReplayProperty(secondInput); !replay || err != nil ||
		again.Revision != status.Receipt.Revision {
		t.Fatalf("reconciled replay: %+v replay=%v err=%v", again, replay, err)
	}
	if string(propertyFile(t, w, node.Path)) != string(diskAfter) {
		t.Fatal("reconciled replay wrote twice")
	}
	// A fresh operation with the stale pre-write revision now conflicts.
	freshNode, err := w.Lookup(node.Path)
	if err != nil {
		t.Fatal(err)
	}
	freshDoc, err := w.Read(freshNode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.SaveProperty(t.Context(), PropertySaveInput{FileID: freshNode.ID, ExpectedRevision: nextRevision,
		Key: "rps", Kind: "number", Value: "6", OperationID: uuid.NewString()}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision after reconciliation: %v", err)
	}
	// Unsaved draft or recovery edits block property writes.
	if err := w.PutDraft(DraftInput{FileID: freshNode.ID, BaseRevision: freshDoc.Revision, Text: "dirty", EditSeq: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.SaveProperty(t.Context(), PropertySaveInput{FileID: freshNode.ID, ExpectedRevision: freshDoc.Revision,
		Key: "rps", Kind: "number", Value: "7", OperationID: uuid.NewString()}); !errors.Is(err, ErrBusy) {
		t.Fatalf("draft did not block property save: %v", err)
	}
}
