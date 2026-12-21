package app

import (
	"testing"

	"atlas/internal/testutil"
)

func TestSpellingBridgeDictionaryProfileAndFormat(t *testing.T) {
	root := t.TempDir()
	writeAppFiles(t, root, map[string]string{"Note.md": "# Note\n\nПривет превет и hello helo\n"})
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	catalog := require(t, a.Dictionary(ref))
	if len(catalog.Words) != 0 {
		t.Fatalf("initial dictionary: %+v", catalog)
	}
	checked := require(t, a.CheckSpelling(SpellCheckRequest{SessionRef: ref, Key: "tab", Version: 3,
		Text: "превет и helo"}))
	if checked.Version != 3 || len(checked.Findings) != 2 {
		t.Fatalf("spell findings: %+v", checked)
	}
	if checked.Findings[0].Word != "превет" || checked.Findings[0].Suggestions[0] != "привет" ||
		checked.Findings[1].Word != "helo" || checked.Findings[1].Suggestions[0] != "hello" {
		t.Fatalf("spell suggestions: %+v", checked.Findings)
	}
	catalog = require(t, a.AddDictionaryWord(DictionaryWordRequest{SessionRef: ref, Word: "Атласиум",
		ExpectedRevision: catalog.Revision}))
	if len(catalog.Words) != 1 || catalog.Words[0] != "атласиум" {
		t.Fatalf("dictionary add: %+v", catalog)
	}
	checked = require(t, a.CheckSpelling(SpellCheckRequest{SessionRef: ref, Key: "tab", Version: 4,
		Text: "Атласиум и превет"}))
	if len(checked.Findings) != 1 || checked.Findings[0].Word != "превет" {
		t.Fatalf("custom term check: %+v", checked)
	}
	if res := a.AddDictionaryWord(DictionaryWordRequest{SessionRef: ref, Word: "слово", ExpectedRevision: "stale"}); res.OK || res.Error == nil || res.Error.Code != "DICTIONARY_STALE" {
		t.Fatalf("stale dictionary revision: %+v", res)
	}
	if res := a.CheckSpelling(SpellCheckRequest{SessionRef: ref, Key: "tab", Text: "text", Language: "de"}); res.OK || res.Error == nil || res.Error.Code != "SPELL_LANGUAGE" {
		t.Fatalf("language error: %+v", res)
	}
	removed := require(t, a.RemoveDictionaryWord(DictionaryWordRequest{SessionRef: ref, Word: "атласиум",
		ExpectedRevision: catalog.Revision}))
	if len(removed.Words) != 0 {
		t.Fatalf("dictionary remove: %+v", removed)
	}
	checked = require(t, a.CheckSpelling(SpellCheckRequest{SessionRef: ref, Key: "tab", Version: 5,
		Text: "Атласиум"}))
	if len(checked.Findings) != 1 || checked.Findings[0].Word != "Атласиум" {
		t.Fatalf("removed term check: %+v", checked)
	}
	lint := require(t, a.LintMarkdown(MarkdownCheckRequest{SessionRef: ref, Text: "# A\n\n\n\nText\n\n### B\n"}))
	if len(lint.Findings) != 2 {
		t.Fatalf("markdown findings: %+v", lint)
	}
	format := require(t, a.FormatMarkdownView(MarkdownCheckRequest{SessionRef: ref, Text: "# A\n\n\n\nText\n\n### B\n"}))
	if !format.Changed || format.Text != "# A\n\nText\n\n### B\n" {
		t.Fatalf("format preview: %+v", format)
	}
	if res := a.CheckSpelling(SpellCheckRequest{SessionRef: SessionRef{"closed"}, Key: "tab", Text: "text"}); res.OK || res.Error == nil || res.Error.Code != "SESSION_CLOSED" {
		t.Fatalf("closed session spell: %+v", res)
	}
}
