package document

import "testing"

func TestSnapshotsExtractProseMentionsWithCoordinates(t *testing.T) {
	source := "---\ntitle: План работ\ntags: [План работ]\n---\n# Введение\n\nПервая строка без названия.\n\nОбычный **план** работ и ПЛАН РАБОТ. Планы работ и План работы не считаются.\n\n`План работ` и [План работ](other.md) и [[Other|План работ]] и ![План работ](image.png).\n\n```text\nПлан работ\n```\n\n<!-- План работ -->\n\nЕщё один план\nработ на переносе строки.\n"
	snapshot := Parse("Source.md", "md", []byte(source))
	mentions := snapshot.FindMentions(snapshot.Title)
	if len(mentions) != 3 {
		t.Fatalf("expected 3 prose mentions, got %+v", mentions)
	}
	if mentions[0].Line != 9 || mentions[1].Line != 9 || mentions[2].Line != 19 {
		t.Fatalf("unexpected mention lines: %+v", mentions)
	}
	if mentions[0].Snippet == "" {
		t.Fatal("empty mention snippet")
	}
	// Raw blocks contain only prose text, not YAML, code, comments, links or images.
	for _, block := range snapshot.Blocks {
		text := block.Text()
		if text == "План работ" || text == "`План работ`" {
			t.Fatalf("excluded text leaked into prose block: %q", text)
		}
	}
}

func TestUnicodeAndWordBoundariesInMentions(t *testing.T) {
	source := "# Заметка\n\nCafe\u0301, CAFÉ и café. Cafeи не подходит; Café2 тоже.\n"
	snapshot := Parse("Unicode.md", "md", []byte(source))
	mentions := snapshot.FindMentions("Café")
	if len(mentions) != 3 {
		t.Fatalf("unicode mentions: %+v", mentions)
	}
	for _, item := range mentions {
		if item.Line != 3 {
			t.Fatalf("line: %+v", item)
		}
	}
	if got := snapshot.FindMentions("   "); len(got) != 0 {
		t.Fatalf("empty title matched: %+v", got)
	}
}
