package document

import (
	"strings"
	"testing"
)

func TestMarkdownLintHeadingLevelsAndBlankLines(t *testing.T) {
	text := "# Title\n\n\n\nParagraph one\n\n\nParagraph two\n\n### Jump\n\nText\n"
	check := LintMarkdown(text)
	rules := map[string]int{}
	for _, finding := range check.Findings {
		rules[finding.Rule]++
	}
	if rules["heading-level"] != 1 || rules["blank-lines"] != 2 {
		t.Fatalf("finding rules: %+v", check.Findings)
	}
	for _, finding := range check.Findings {
		if finding.Line < 1 || finding.Message == "" {
			t.Fatalf("incomplete finding: %+v", finding)
		}
	}
	format := FormatMarkdown(text)
	if !format.Changed || !strings.Contains(format.Text, "# Title\n\nParagraph one\n\nParagraph two") {
		t.Fatalf("formatted text: %+v", format)
	}
	if !strings.Contains(format.Text, "### Jump") {
		t.Fatalf("heading level changed: %s", format.Text)
	}
	again := FormatMarkdown(format.Text)
	if again.Changed || again.Text != format.Text || len(again.Edits) != 0 {
		t.Fatalf("formatting is not idempotent: %+v", again)
	}
}

func TestMarkdownFormatterPreservesProtectedBlocksAndWhitespace(t *testing.T) {
	yaml := "---\ntitle: Note\n\nkind: test\n---\n"
	body := "# Title\n\n\n\n" +
		"First paragraph\n\n\nSecond paragraph\n\n" +
		"- item one\n\n\n  continuation\n\n" +
		"| A | B |\n\n\n| --- | --- |\n\n" +
		"```go\nline1\n\n\nline2\n```\n\n" +
		"```atlas-query\nselect: notes\n\n\nlimit: 5\n```\n\n" +
		"text with hard break  \n\n\nnext\n\n" +
		"> quote\n\n\n> second\n"
	text := yaml + body
	format := FormatMarkdown(text)
	if !format.Changed {
		t.Fatal("expected safe paragraph blank lines to be collapsed")
	}
	if !strings.HasPrefix(format.Text, yaml) {
		t.Fatalf("YAML changed:\n%s", format.Text)
	}
	if !strings.Contains(format.Text, "First paragraph\n\nSecond paragraph") {
		t.Fatalf("plain paragraphs were not formatted:\n%s", format.Text)
	}
	for _, preserved := range []string{
		"- item one\n\n\n  continuation",
		"| A | B |\n\n\n| --- | --- |",
		"```go\nline1\n\n\nline2\n```",
		"```atlas-query\nselect: notes\n\n\nlimit: 5\n```",
		"text with hard break  \n\n\nnext",
		"> quote\n\n\n> second",
	} {
		if !strings.Contains(format.Text, preserved) {
			t.Fatalf("protected block changed: %q\n%s", preserved, format.Text)
		}
	}
	if len(format.Edits) == 0 {
		t.Fatal("expected edits for preview")
	}
	// Applying the edits yields the formatted text.
	applied := text
	for index := len(format.Edits) - 1; index >= 0; index-- {
		edit := format.Edits[index]
		applied = applied[:edit.Start] + edit.NewText + applied[edit.End:]
	}
	if applied != format.Text {
		t.Fatalf("edits mismatch:\n%q\n%q", applied, format.Text)
	}
	if again := FormatMarkdown(format.Text); again.Changed {
		t.Fatalf("second format added a step: %+v", again)
	}
}
