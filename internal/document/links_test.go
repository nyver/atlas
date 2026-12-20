package document

import "testing"

func TestLocalLinkRawExamples(t *testing.T) {
	source := "" +
		"[документ](Вложения/Отчёт%20%281%29%20%231.pdf)\n" +
		"![снимок](%D0%92%D0%BB%D0%BE%D0%B6%D0%B5%D0%BD%D0%B8%D1%8F/%D0%9F%D0%BB%D0%B0%D0%BD.png)\n" +
		"[[Вложения/README|Подпись]]\n" +
		"```\n[код](Вложения/код.pdf)\n```\n" +
		"<!-- [комментарий](Вложения/комментарий.pdf) -->\n" +
		"https://example.test/Вложения/внешний.pdf\n"
	snapshot := Parse("Заметки/Заметка.md", "md", []byte(source))
	type expectation struct {
		raw, label, relation string
		wiki                 bool
		line                 int
	}
	want := []expectation{
		{"Вложения/Отчёт%20%281%29%20%231.pdf", "документ", "markdown", false, 1},
		{"%D0%92%D0%BB%D0%BE%D0%B6%D0%B5%D0%BD%D0%B8%D1%8F/%D0%9F%D0%BB%D0%B0%D0%BD.png", "снимок", "embed", false, 2},
		{"Вложения/README", "Подпись", "wiki", true, 3},
	}
	if len(snapshot.Links) != len(want) {
		t.Fatalf("unexpected links: %+v", snapshot.Links)
	}
	for index, expected := range want {
		got := snapshot.Links[index]
		if got.Raw != expected.raw || got.Label != expected.label || got.Relation != expected.relation ||
			got.Wiki != expected.wiki || got.Line != expected.line {
			t.Fatalf("link %d: got %+v want %+v", index, got, expected)
		}
	}
}
