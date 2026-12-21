package document

import (
	"strings"
	"testing"
)

func TestTableOfContentsGenerationAndParsing(t *testing.T) {
	text := "---\ntitle: Note\n# YAML heading ignored?\n---\n# Title\n\n## Second [part] \\ *x*\n\n```md\n# Code heading\n```\n\n### Third\n## Second [part] \\ *x*\n"
	result := UpdateTableOfContents(text)
	if result.State != "missing" || result.Count != 4 || result.Checksum == "" {
		t.Fatalf("generate toc: %+v", result)
	}
	if strings.Contains(result.Block, "YAML heading") || strings.Contains(result.Block, "Code heading") {
		t.Fatalf("toc included YAML or code heading: %s", result.Block)
	}
	for _, want := range []string{
		"<!-- atlas:toc:start checksum=sha256:", "<!-- atlas:toc:end -->",
		"- [Title](#title)",
		"  - [Second \\[part\\] \\\\ x](#second-part-x)",
		"    - [Third](#third)",
		"  - [Second \\[part\\] \\\\ x](#second-part-x)",
	} {
		if !strings.Contains(result.Block, want) {
			t.Fatalf("toc block missing %q:\n%s", want, result.Block)
		}
	}
	// Inserting the generated block makes the next update a valid replacement.
	withBlock := text + "\n" + result.Block + "\n"
	update := UpdateTableOfContents(withBlock)
	if update.State != "valid" || update.Count != 4 || update.Block != result.Block {
		t.Fatalf("valid update: %+v", update)
	}
	prefix := utf16Length(withBlock[:strings.Index(withBlock, "<!-- atlas:toc:start")])
	if update.Start != prefix {
		t.Fatalf("start offset: %d != %d", update.Start, prefix)
	}
	if withBlock[update.Start:update.End] != result.Block {
		t.Fatalf("range did not cover block: %q", withBlock[update.Start:update.End])
	}
	// Adding a heading updates only the marked block.
	changed := strings.Replace(withBlock, "# Title\n", "# Title\n\n## Added\n", 1)
	changedResult := UpdateTableOfContents(changed)
	if changedResult.State != "valid" || !strings.Contains(changedResult.Block, "Added") || changedResult.Count != 5 {
		t.Fatalf("updated block: %+v", changedResult)
	}
}

func TestTableOfContentsNoHeadingsAndBrokenBounds(t *testing.T) {
	if result := UpdateTableOfContents("Просто текст\n"); result.State != "no_headings" || result.Block != "" {
		t.Fatalf("no headings: %+v", result)
	}
	if result := UpdateTableOfContents("# Only code below\n\n```\nno\n```\n"); result.Count != 1 {
		t.Fatalf("code heading counted: %+v", result)
	}
	base := "# Title\n\n" + UpdateTableOfContents("# Title\n").Block + "\n"
	for name, text := range map[string]string{
		"missing end":      strings.Replace(base, tocEndMarker, "", 1),
		"missing start":    strings.Replace(base, "<!-- atlas:toc:start", "<!-- atlas:toc:broken", 1),
		"two starts":       base + "\n" + UpdateTableOfContents("# Title\n").Block,
		"end before start": "<!-- atlas:toc:end -->\n# Title\n" + "<!-- atlas:toc:start checksum=sha256:" + strings.Repeat("0", 64) + " -->\n",
	} {
		result := UpdateTableOfContents(text)
		if result.State != "damaged" || result.Block != "" {
			t.Fatalf("%s: expected damaged, got %+v", name, result)
		}
	}
	// Manual changes inside intact markers are reported without overwriting.
	manual := strings.Replace(base, "- [Title](#title)", "- [Ручная правка](#manual)", 1)
	result := UpdateTableOfContents(manual)
	if result.State != "manual" || result.Start == 0 || result.End == 0 || !strings.Contains(result.Block, "[Title]") {
		t.Fatalf("manual block: %+v", result)
	}
	if manual[result.Start:result.End] == result.Block {
		t.Fatal("manual block reported identical replacement")
	}
}
