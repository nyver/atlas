package document

import (
	"strings"
	"testing"
)

func TestBuildSafeDocumentHidesYAMLCommentsAndKeepsStructure(t *testing.T) {
	source := `---
title: Контрольный документ
owner: YAML-secret-value
---
# Заголовок

Абзац с **жирным**, *курсивом*, ~~зачёркнутым~~, ` + "`кодом`" + ` и [[Цель|Подпись]].

## Раздел

- пункт один
  - вложенный
- пункт два

> цитата

| A | B |
|---|:--:|
| 1 | 2 |

` + "```go\nfmt.Println(\"<b>\")\n```" + `

<script>alert('xss')</script>
<!-- скрытый комментарий -->

![План](plan.png)<!--atlas-image {"width":320,"caption":"Подпись плана"}-->

![[pic.jpg|200]]

## Раздел

Повтор заголовка.
`
	model := BuildSafeDocument("Doc.md", []byte(source))
	if model.Title != "Контрольный документ" {
		t.Fatalf("title: %q", model.Title)
	}
	if len(model.Headings) != 3 || model.Headings[0].Anchor != "заголовок" || model.Headings[1].Anchor != "раздел" ||
		model.Headings[2].ID != "раздел-2" {
		t.Fatalf("headings/anchors: %+v", model.Headings)
	}
	// YAML and HTML comments never appear as blocks or visible text.
	plain := model.PlainText()
	for _, forbidden := range []string{"YAML-secret-value", "скрытый комментарий", "atlas-image"} {
		if strings.Contains(plain, forbidden) {
			t.Fatalf("hidden text leaked: %q", forbidden)
		}
	}
	kinds := map[string]int{}
	for _, block := range model.Blocks {
		kinds[block.Kind]++
	}
	for _, kind := range []string{"heading", "paragraph", "list", "blockquote", "table", "code", "html"} {
		if kinds[kind] == 0 {
			t.Fatalf("block kind %s missing: %+v", kind, kinds)
		}
	}
	if model.Blocks[kinds["heading"]].Kind == "" {
		t.Fatal("invalid model")
	}
	// Raw HTML is preserved only as literal text, never as markup blocks.
	for _, block := range model.Blocks {
		if block.Kind == "html" && !strings.Contains(block.Text, "<script>") {
			t.Fatalf("literal HTML block missing source text: %+v", block)
		}
	}
	var links []SafeInline
	var walk func([]SafeInline)
	walk = func(inlines []SafeInline) {
		for _, inline := range inlines {
			if inline.Kind == "link" || inline.Kind == "wiki" || inline.Kind == "image" {
				links = append(links, inline)
			}
			walk(inline.Children)
		}
	}
	for _, block := range model.Blocks {
		walk(block.Inlines)
		for _, cell := range block.Header {
			walk(cell)
		}
		for _, row := range block.Rows {
			for _, cell := range row {
				walk(cell)
			}
		}
		for _, item := range block.Items {
			for _, child := range item.Blocks {
				walk(child.Inlines)
			}
		}
	}
	foundWiki, foundImage, foundWikiImage := false, false, false
	for _, inline := range links {
		switch {
		case inline.Kind == "wiki" && !inline.Embed && inline.Dest == "Цель" && inline.Text == "Подпись":
			foundWiki = true
		case inline.Kind == "image" && inline.Dest == "plan.png" && inline.Width == 320 && inline.Caption == "Подпись плана":
			foundImage = true
		case inline.Kind == "wiki" && inline.Embed && inline.Dest == "pic.jpg" && inline.Width == 200:
			foundWikiImage = true
		}
	}
	if !foundWiki || !foundImage || !foundWikiImage {
		t.Fatalf("inline parsing mismatch: wiki=%v image=%v wikiImage=%v links=%+v", foundWiki, foundImage, foundWikiImage, links)
	}
}
