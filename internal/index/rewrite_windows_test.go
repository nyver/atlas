package index

import (
	"fmt"
	"slices"
	"testing"

	"atlas/internal/vault"
)

func TestIncomingForRewrite(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "Цель.md", "# Цель\n## Раздел\n")
	writeNote(t, w, "Источник.md", "[[Цель]]\n")
	writeNote(t, w, "Якорь.md", "[[Цель#Нет]]\n")
	writeNote(t, w, "Ссылка.md", "[x](Цель.md)\n")
	service := Start(t.Context(), "rewrite", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	items, err := service.IncomingForRewrite(t.Context(), "Цель.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("incoming links: %+v", items)
	}
	bySource := map[string]vault.IncomingLink{}
	for _, item := range items {
		bySource[item.SourcePath] = item
	}
	for _, source := range []string{"Источник.md", "Якорь.md", "Ссылка.md"} {
		item, ok := bySource[source]
		if !ok {
			t.Fatalf("missing source %s in %+v", source, items)
		}
		info, err := service.Info(t.Context(), source)
		if err != nil || item.Revision != info.Revision {
			t.Fatalf("source revision mismatch for %s: %q vs %q (%v)", source, item.Revision, info.Revision, err)
		}
	}
	if bySource["Источник.md"].Raw != "Цель" || !bySource["Источник.md"].Wiki {
		t.Fatalf("wiki link: %+v", bySource["Источник.md"])
	}
	if bySource["Ссылка.md"].Wiki || bySource["Ссылка.md"].Relation != "markdown" {
		t.Fatalf("markdown link: %+v", bySource["Ссылка.md"])
	}
	empty, err := service.IncomingForRewrite(t.Context(), "Нет.md")
	if err != nil || len(empty) != 0 {
		t.Fatalf("unknown target: %+v, %v", empty, err)
	}
}

func TestIncomingForRewriteMarksAmbiguous(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "А/Цель.md", "# Цель\n")
	writeNote(t, w, "Б/Цель.md", "# Дубль\n")
	writeNote(t, w, "Под/Источник.md", "[[Цель]]\n")
	service := Start(t.Context(), "ambiguous", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	items, err := service.IncomingForRewrite(t.Context(), "А/Цель.md")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.SourcePath == "Под/Источник.md" {
			found = true
			if !item.Ambiguous {
				t.Fatalf("ambiguous link was not marked: %+v", item)
			}
		}
	}
	if !found {
		t.Fatalf("ambiguous link missing: %+v", items)
	}
}

func TestIncomingForRewriteAllSources(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "Цель.md", "# Цель\n")
	for i := 0; i < 201; i++ {
		writeNote(t, w, fmt.Sprintf("s%03d.md", i), "[x](Цель.md)\n")
	}
	service := Start(t.Context(), "limit", home, w.IndexSource(), nil)
	t.Cleanup(service.Close)
	ready(t, service)

	items, err := service.IncomingForRewrite(t.Context(), "Цель.md")
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]struct{}{}
	for _, item := range items {
		sources[item.SourcePath] = struct{}{}
	}
	if len(sources) != 201 {
		t.Fatalf("distinct sources: %d, want 201", len(sources))
	}
	if slices.ContainsFunc(items, func(item vault.IncomingLink) bool { return item.Ambiguous }) {
		t.Fatalf("unexpected ambiguous links: %+v", items)
	}
}
