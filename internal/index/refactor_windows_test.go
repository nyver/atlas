package index

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestBrokenLinksSelection(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "Цель.md", "# Цель\n")
	writeNote(t, w, "Источник.md", "[x](Нет.md)\n[[Нет]]\n[[Цель#Нет]]\n[ok](Цель.md)\n")
	service := Start(t.Context(), "broken", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	items, err := service.BrokenLinks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("broken links: %+v", items)
	}
	for _, item := range items {
		if item.SourcePath != "Источник.md" || item.Revision == "" || item.Raw == "" {
			t.Fatalf("broken item fields: %+v", item)
		}
	}
	if items[0].Raw != "Нет.md" || items[0].Line != 1 || items[0].Wiki || items[0].Relation != "markdown" {
		t.Fatalf("markdown broken link: %+v", items[0])
	}
	if items[1].Raw != "Нет" || items[1].Line != 2 || !items[1].Wiki || items[1].Relation != "wiki" {
		t.Fatalf("wiki broken link: %+v", items[1])
	}
	if items[2].Raw != "Цель#Нет" || items[2].Anchor != "Нет" || items[2].State != "missing_anchor" {
		t.Fatalf("anchor broken link: %+v", items[2])
	}
}

func TestFilesWithTagNormalized(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "A.md", "---\ntags: [Kafka]\n---\n# A\n")
	writeNote(t, w, "B.md", "---\ntags: [other]\n---\n# B\n")
	service := Start(t.Context(), "tags", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	items, err := service.FilesWithTag(t.Context(), "#KAFKA")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Path != "A.md" || items[0].Revision == "" {
		t.Fatalf("tag file selection: %+v", items)
	}
}

func TestAnchorLinksSelection(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "Цель.md", "# Цель\n## Раздел\n")
	writeNote(t, w, "Источник.md", "[[Цель#Раздел]]\n[[Цель]]\n[[Цель#Другой]]\n[x](Цель.md#Раздел)\n")
	service := Start(t.Context(), "anchors", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	items, err := service.AnchorLinks(t.Context(), "Цель.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("anchor links: %+v", items)
	}
	raw := []string{}
	for _, item := range items {
		if item.SourcePath != "Источник.md" || item.Anchor == "" || item.Revision == "" {
			t.Fatalf("anchor link fields: %+v", item)
		}
		raw = append(raw, item.Raw)
	}
	for _, want := range []string{"Цель#Раздел", "Цель#Другой", "Цель.md#Раздел"} {
		if !slices.Contains(raw, want) {
			t.Fatalf("missing %q in %+v", want, raw)
		}
	}
}

func TestTextCandidatesLiteralsAndWalk(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "Literal.md", "основа особыйтермин конец\n")
	writeNote(t, w, "Digits.md", "код 12345 внутри\n")
	writeNote(t, w, "Plain.md", "просто текст\n")
	service := Start(t.Context(), "candidates", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	items, err := service.TextCandidates(t.Context(), "особыйтермин")
	if err != nil || !slices.Equal(items, []string{"Literal.md"}) {
		t.Fatalf("literal candidates: %+v, %v", items, err)
	}
	walked, err := service.TextCandidates(t.Context(), `\d{5}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"Literal.md", "Digits.md", "Plain.md"} {
		if !slices.Contains(walked, path) {
			t.Fatalf("walk missed %s: %+v", path, walked)
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := service.TextCandidates(cancelled, `\d{5}`); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled walk = %v", err)
	}
}

func TestRegexpCandidateTerms(t *testing.T) {
	if terms, ok := regexpCandidateTerms("foo(bar|baz)"); !ok || len(terms) == 0 {
		t.Fatalf("mandatory concat literals: %+v, %t", terms, ok)
	}
	if _, ok := regexpCandidateTerms(`foo|\d+`); ok {
		t.Fatal("alternation with digit branch must use full walk")
	}
	if _, ok := regexpCandidateTerms(`\d+`); ok {
		t.Fatal("digit pattern must use full walk")
	}
	if terms, ok := regexpCandidateTerms("foo|bar"); !ok || len(terms) != 2 {
		t.Fatalf("alternation literals: %+v, %t", terms, ok)
	}
}
