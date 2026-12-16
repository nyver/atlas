package document

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

func DiagramFenceMatches(markdown, source, engine string, firstLine int) bool {
	body, first, _, _ := frontMatter([]byte(markdown))
	lines := lineOffsets(body)
	root := goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(body))
	matched := false
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		block, ok := node.(*ast.FencedCodeBlock)
		if !entering || !ok || block.Lines().Len() == 0 {
			return ast.WalkContinue, nil
		}
		kind := strings.ToLower(string(block.Language(body)))
		if kind == "puml" {
			kind = "plantuml"
		}
		if kind != engine || first+lineFor(lines, block.Lines().At(0).Start) != firstLine {
			return ast.WalkContinue, nil
		}
		var content strings.Builder
		for i := 0; i < block.Lines().Len(); i++ {
			line := block.Lines().At(i)
			content.Write(line.Value(body))
		}
		matched = strings.TrimSuffix(content.String(), "\n") == strings.TrimSuffix(source, "\n")
		return ast.WalkStop, nil
	})
	return matched
}
