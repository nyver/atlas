package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func jsonMarshal(value any) ([]byte, error) { return json.Marshal(value) }

func TestDiagnosticsExcludeNoteDictionaryAndHistoryContent(t *testing.T) {
	root := t.TempDir()
	home := testutil.TempProfile(t)
	secretNote := "СЕКРЕТНОЕ-СОДЕРЖИМОЕ-ЗАМЕТКИ-9271"
	secretWord := "секретныйтермин"
	writeAppFiles(t, root, map[string]string{"Note.md": secretNote + "\n"})
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 10}))
	var note vault.Node
	for _, item := range page.Items {
		if item.Path == "Note.md" {
			note = item
		}
	}
	doc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: note.ID}))
	receipt := require(t, a.SaveFile(SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: note.ID, ExpectedRevision: doc.Revision, Text: secretNote + "\nupdated\n",
		EditSeq: 1, OperationID: uuid.NewString(),
	}}))
	require(t, a.SaveFile(SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: note.ID, ExpectedRevision: receipt.Revision, Text: "second history state " + secretNote + "\n",
		EditSeq: 2, OperationID: uuid.NewString(),
	}}))
	catalog := require(t, a.Dictionary(ref))
	require(t, a.AddDictionaryWord(DictionaryWordRequest{SessionRef: ref, Word: secretWord, ExpectedRevision: catalog.Revision}))
	require(t, a.CheckSpelling(SpellCheckRequest{SessionRef: ref, Key: "tab", Version: 1,
		Text: secretNote + " " + secretWord}))

	snapshot := require(t, a.Diagnostics(ref))
	rawSnapshot := mustJSON(t, snapshot)
	for _, secret := range []string{secretNote, secretWord, "history", "dictionary"} {
		if strings.Contains(strings.ToLower(string(rawSnapshot)), strings.ToLower(secret)) {
			t.Fatalf("diagnostics snapshot leaked %q: %s", secret, rawSnapshot)
		}
	}
	for _, includePaths := range []bool{false, true} {
		report := require(t, a.PrepareDiagnosticReport(DiagnosticRequest{SessionRef: ref, IncludePaths: includePaths}))
		for _, secret := range []string{secretNote, secretWord, "updated", "second history state"} {
			if strings.Contains(report.Text, secret) {
				t.Fatalf("diagnostic report includePaths=%v leaked content %q", includePaths, secret)
			}
		}
	}
	// History files exist outside the vault; the profile stores them, but diagnostics do not expose them.
	historyDir := filepath.Join(home, "vaults", session.VaultID, "history")
	if _, err := os.Stat(filepath.Join(historyDir, "manifest.json")); err != nil {
		t.Fatalf("history was not stored: %v", err)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	// Use the production JSON encoder through the exported report path by
	// re-marshalling the same diagnostic snapshot type.
	data, err := jsonMarshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
