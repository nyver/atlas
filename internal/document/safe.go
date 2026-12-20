package document

import (
	"bytes"
	stdhtml "html"
	"path"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	htmlrenderer "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// SafeDocument is a renderer-independent view of a Markdown note prepared for
// export. It contains no YAML front matter, raw HTML or executable markup:
// raw HTML is kept only as literal text, and comments are omitted.
type SafeDocument struct {
	Title    string
	Blocks   []SafeBlock
	Headings []SafeHeading
	Text     string
}

type SafeHeading struct {
	ID     string
	Anchor string
	Title  string
	Level  int
	Line   int
}

type SafeBlock struct {
	Kind     string // heading, paragraph, list, blockquote, code, table, thematic, diagram, html
	Line     int
	Level    int
	ID       string
	Anchor   string
	Text     string
	Inlines  []SafeInline
	Ordered  bool
	Start    int
	Items    []SafeListItem
	Children []SafeBlock
	Language string
	Align    []string
	Header   [][]SafeInline
	Rows     [][][]SafeInline
	Engine   string
	Source   string
}

type SafeListItem struct {
	Task    string
	Blocks  []SafeBlock
	Checked bool
}

// SafeInline describes inline content. Text is always unescaped plain text;
// destinations are raw link destinations and must be resolved by the caller
// before appearing in output.
type SafeInline struct {
	Kind      string // text, softbreak, hardbreak, code, emphasis, strong, delete, link, image, wiki
	Text      string
	Title     string
	Dest      string
	Wiki      bool
	Embed     bool
	AutoLabel bool
	Children  []SafeInline
	Line      int
	Width     int
	Caption   string
}

type htmlBuffer struct{ bytes.Buffer }

func (b *htmlBuffer) Available() int                { return 0 }
func (b *htmlBuffer) Buffered() int                 { return b.Len() }
func (b *htmlBuffer) Flush() error                  { return nil }
func (b *htmlBuffer) WriteByte(c byte) error        { return b.Buffer.WriteByte(c) }
func (b *htmlBuffer) WriteRune(r rune) (int, error) { return b.Buffer.WriteRune(r) }

func decodeMarkdownText(value []byte, raw bool) string {
	if raw {
		return string(value)
	}
	var buffer htmlBuffer
	htmlrenderer.DefaultWriter.Write(&buffer, value)
	return stdhtml.UnescapeString(buffer.String())
}

type safeBuilder struct {
	body      []byte
	offsets   []int
	firstLine int
	safe      SafeDocument
	anchors   map[string]int
	ids       map[string]int
}

func uniqueHeadingID(base string, used map[string]int) string {
	if base == "" {
		base = "section"
	}
	used[base]++
	if used[base] == 1 {
		return base
	}
	for n := used[base]; ; n++ {
		candidate := base + "-" + strconv.Itoa(n)
		if _, exists := used[candidate]; !exists {
			used[base] = n
			used[candidate] = 1
			return candidate
		}
	}
}

// BuildSafeDocument parses raw Markdown with the same Goldmark extensions and
// wiki-link syntax as internal/document parsing, then converts the AST into a
// bounded model. Image markers adjacent to image/wiki-image nodes set width
// and caption; all HTML comments and YAML are omitted.
func BuildSafeDocument(filename string, raw []byte) SafeDocument {
	normalized := bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	normalized = bytes.ReplaceAll(bytes.ReplaceAll(normalized, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
	body, first, yamlText, invalid := frontMatter(normalized)
	props, _ := readProperties(yamlText, invalid)
	builder := &safeBuilder{body: body, offsets: lineOffsets(body), firstLine: first,
		safe:    SafeDocument{Title: props.Title, Blocks: []SafeBlock{}, Headings: []SafeHeading{}},
		anchors: make(map[string]int), ids: make(map[string]int)}
	md := goldmark.New(goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(wikiParser{}, 150))))
	root := md.Parser().Parse(text.NewReader(body))
	builder.blocks(root, &builder.safe.Blocks)
	if builder.safe.Title == "" {
		for _, heading := range builder.safe.Headings {
			if heading.Level == 1 && heading.Title != "" {
				builder.safe.Title = heading.Title
				break
			}
		}
	}
	if builder.safe.Title == "" {
		builder.safe.Title = strings.TrimSuffix(path.Base(filename), path.Ext(filename))
	}
	return builder.safe
}

func (b *safeBuilder) lineAt(offset int) int {
	if offset < 0 {
		return b.firstLine
	}
	return b.firstLine + lineFor(b.offsets, offset)
}

func nodeLine(body []byte, n ast.Node) int {
	if n.Type() == ast.TypeBlock && n.Lines().Len() > 0 {
		return n.Lines().At(0).Start
	}
	return inlineOffset(n)
}

func markerFromNode(body []byte, n ast.Node) (width int, caption string, ok bool) {
	if n == nil || n.Kind() != ast.KindRawHTML {
		return 0, "", false
	}
	raw, has := n.(*ast.RawHTML)
	if !has || raw.Segments == nil || raw.Segments.Len() == 0 {
		return 0, "", false
	}
	start, stop := raw.Segments.At(0).Start, raw.Segments.At(raw.Segments.Len()-1).Stop
	if start < 0 || stop > len(body) || start > stop {
		return 0, "", false
	}
	source := string(body[start:stop])
	markerWidth, markerCaption, end, parsed := ParseImageMarker(source, 0)
	if !parsed || end != len(source) {
		return 0, "", false
	}
	return markerWidth, markerCaption, true
}

func rawHTMLSource(body []byte, n ast.Node) []byte {
	raw, ok := n.(*ast.RawHTML)
	if !ok || raw.Segments == nil || raw.Segments.Len() == 0 {
		return nil
	}
	start, stop := raw.Segments.At(0).Start, raw.Segments.At(raw.Segments.Len()-1).Stop
	if start < 0 || stop > len(body) || start > stop {
		return nil
	}
	return body[start:stop]
}

type childCursor struct {
	nodes []ast.Node
	index int
}

func childNodes(parent ast.Node) []ast.Node {
	var result []ast.Node
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		result = append(result, child)
	}
	return result
}

func (b *safeBuilder) blocks(parent ast.Node, output *[]SafeBlock) {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		b.block(child, output)
	}
}

func (b *safeBuilder) block(node ast.Node, output *[]SafeBlock) {
	line := b.lineAt(nodeLine(b.body, node))
	switch n := node.(type) {
	case *ast.Heading:
		inlines := b.inlines(childNodes(n), line)
		title := inlinePlainText(inlines)
		base := Anchor(title)
		b.anchors[base]++
		id := uniqueHeadingID(base, b.ids)
		b.safe.Headings = append(b.safe.Headings, SafeHeading{ID: id, Anchor: base, Title: title, Level: n.Level, Line: line})
		*output = append(*output, SafeBlock{Kind: "heading", Line: line, Level: n.Level, ID: id, Anchor: base, Inlines: inlines})
	case *ast.Paragraph:
		*output = append(*output, SafeBlock{Kind: "paragraph", Line: line, Inlines: b.inlines(childNodes(n), line)})
	case *ast.TextBlock:
		*output = append(*output, SafeBlock{Kind: "paragraph", Line: line, Inlines: b.inlines(childNodes(n), line)})
	case *ast.List:
		block := SafeBlock{Kind: "list", Line: line, Ordered: n.IsOrdered(), Start: n.Start}
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			listItem := SafeListItem{}
			if nodeItem, ok := item.(*ast.ListItem); ok && nodeItem.FirstChild() != nil {
				first := nodeItem.FirstChild()
				if check, ok := first.(*extast.TaskCheckBox); ok {
					listItem.Checked = check.IsChecked
					listItem.Task = "unchecked"
					if check.IsChecked {
						listItem.Task = "checked"
					}
				}
			}
			b.blocks(item, &listItem.Blocks)
			block.Items = append(block.Items, listItem)
		}
		*output = append(*output, block)
	case *ast.Blockquote:
		block := SafeBlock{Kind: "blockquote", Line: line}
		b.blocks(n, &block.Children)
		*output = append(*output, block)
	case *ast.FencedCodeBlock:
		language := ""
		rawInfo := string(n.Language(b.body))
		if fields := strings.Fields(rawInfo); len(fields) > 0 {
			language = strings.ToLower(fields[0])
		}
		var source strings.Builder
		for i := 0; i < n.Lines().Len(); i++ {
			segment := n.Lines().At(i)
			source.Write(segment.Value(b.body))
		}
		kind := "code"
		engine := ""
		if language == "mermaid" || language == "plantuml" || language == "puml" {
			kind, engine = "diagram", language
			if engine == "puml" {
				engine = "plantuml"
			}
		}
		*output = append(*output, SafeBlock{Kind: kind, Line: line, Engine: engine, Language: language, Source: source.String(), Text: source.String()})
	case *ast.CodeBlock:
		var source strings.Builder
		for i := 0; i < n.Lines().Len(); i++ {
			segment := n.Lines().At(i)
			source.Write(segment.Value(b.body))
		}
		*output = append(*output, SafeBlock{Kind: "code", Line: line, Text: source.String()})
	case *ast.ThematicBreak:
		*output = append(*output, SafeBlock{Kind: "thematic", Line: line})
	case *ast.HTMLBlock:
		var raw strings.Builder
		for i := 0; i < n.Lines().Len(); i++ {
			segment := n.Lines().At(i)
			raw.Write(segment.Value(b.body))
		}
		text := string(raw.String())
		trimmed := strings.TrimSpace(text)
		if strings.HasPrefix(trimmed, "<!--") {
			// HTML comments, including atlas markers not adjacent to an image,
			// never appear in export.
			return
		}
		*output = append(*output, SafeBlock{Kind: "html", Line: line, Text: text})
	case *extast.Table:
		block := SafeBlock{Kind: "table", Line: line}
		for _, alignment := range n.Alignments {
			switch alignment {
			case extast.AlignLeft:
				block.Align = append(block.Align, "left")
			case extast.AlignCenter:
				block.Align = append(block.Align, "center")
			case extast.AlignRight:
				block.Align = append(block.Align, "right")
			default:
				block.Align = append(block.Align, "")
			}
		}
		for section := n.FirstChild(); section != nil; section = section.NextSibling() {
			switch typed := section.(type) {
			case *extast.TableHeader:
				var cells [][]SafeInline
				for cell := typed.FirstChild(); cell != nil; cell = cell.NextSibling() {
					cells = append(cells, b.inlines(childNodes(cell), line))
				}
				block.Header = cells
			case *extast.TableRow:
				var cells [][]SafeInline
				for cell := typed.FirstChild(); cell != nil; cell = cell.NextSibling() {
					cells = append(cells, b.inlines(childNodes(cell), line))
				}
				block.Rows = append(block.Rows, cells)
			}
		}
		*output = append(*output, block)
	default:
		// Unknown block nodes are traversed for known children; no raw AST
		// renderer is ever used.
		if node.HasChildren() {
			if node.Kind() == ast.KindDocument || node.Kind() == ast.KindListItem {
				b.blocks(node, output)
			}
		}
	}
}

func (b *safeBuilder) inlines(nodes []ast.Node, line int) []SafeInline {
	result := make([]SafeInline, 0, len(nodes))
	for index := 0; index < len(nodes); index++ {
		node := nodes[index]
		var markerWidth int
		var markerCaption string
		next := index + 1
		consumesMarker := node.Kind() == ast.KindImage
		if wiki, ok := node.(*wikiNode); ok && wiki.relation == "embed" {
			consumesMarker = true
		}
		if consumesMarker && next < len(nodes) {
			if width, caption, ok := markerFromNode(b.body, nodes[next]); ok {
				markerWidth, markerCaption = width, caption
				index++
			}
		}
		switch n := node.(type) {
		case *ast.Text:
			value := decodeMarkdownText(n.Value(b.body), n.IsRaw())
			if value != "" {
				result = append(result, SafeInline{Kind: "text", Text: value, Line: line})
			}
			if n.HardLineBreak() {
				result = append(result, SafeInline{Kind: "hardbreak", Line: line})
			} else if n.SoftLineBreak() {
				result = append(result, SafeInline{Kind: "softbreak", Text: " ", Line: line})
			}
		case *ast.String:
			value := string(n.Value)
			if !n.IsRaw() && !n.IsCode() {
				value = decodeMarkdownText(n.Value, false)
			}
			if value != "" {
				result = append(result, SafeInline{Kind: "text", Text: value, Line: line})
			}
		case *ast.CodeSpan:
			text := ""
			for child := n.FirstChild(); child != nil; child = child.NextSibling() {
				switch typed := child.(type) {
				case *ast.Text:
					text += string(typed.Value(b.body))
				case *ast.String:
					text += string(typed.Value)
				}
			}
			result = append(result, SafeInline{Kind: "code", Text: text, Line: line})
		case *ast.Emphasis:
			kind := "emphasis"
			if n.Level >= 2 {
				kind = "strong"
			}
			result = append(result, SafeInline{Kind: kind, Children: b.inlines(childNodes(n), line), Line: line})
		case *extast.Strikethrough:
			result = append(result, SafeInline{Kind: "delete", Children: b.inlines(childNodes(n), line), Line: line})
		case *ast.Link:
			result = append(result, SafeInline{Kind: "link", Dest: string(n.Destination), Title: string(n.Title),
				Children: b.inlines(childNodes(n), line), Line: line})
		case *ast.AutoLink:
			label := string(n.Label(b.body))
			result = append(result, SafeInline{Kind: "link", Dest: string(n.URL(b.body)), Text: label, AutoLabel: true, Line: line})
		case *ast.Image:
			alt := inlinePlainText(b.inlines(childNodes(n), line))
			result = append(result, SafeInline{Kind: "image", Dest: string(n.Destination), Title: string(n.Title),
				Text: alt, AutoLabel: alt == "", Width: markerWidth, Caption: markerCaption, Line: line})
		case *ast.RawHTML:
			source := string(rawHTMLSource(b.body, n))
			trimmed := strings.TrimSpace(source)
			if strings.HasPrefix(trimmed, "<!--") && strings.HasSuffix(trimmed, "-->") {
				// Comments (including atlas-image markers) are never emitted.
				continue
			}
			if source != "" {
				result = append(result, SafeInline{Kind: "text", Text: source, Line: line})
			}
		case *wikiNode:
			inline := SafeInline{Kind: "wiki", Dest: n.target, Text: n.label, Wiki: true, Embed: n.relation == "embed", Line: line}
			if inline.Embed {
				inline.Width = markerWidth
				inline.Caption = markerCaption
				label := strings.TrimSpace(n.label)
				inline.AutoLabel = true
				if label != "" {
					if legacyWidthPattern.MatchString(label) {
						if parsed, err := strconv.Atoi(label); err == nil && parsed >= 1 && parsed <= MaxImageWidth {
							if inline.Width == 0 {
								inline.Width = parsed
							}
						} else {
							inline.Text, inline.AutoLabel = label, false
						}
					} else {
						inline.Text, inline.AutoLabel = label, false
					}
				}
			} else if strings.TrimSpace(n.label) == "" {
				inline.AutoLabel = true
			}
			result = append(result, inline)
		case *extast.TaskCheckBox:
			if n.IsChecked {
				result = append(result, SafeInline{Kind: "text", Text: "[x] ", Line: line})
			} else {
				result = append(result, SafeInline{Kind: "text", Text: "[ ] ", Line: line})
			}
		default:
			if node.HasChildren() {
				result = append(result, b.inlines(childNodes(node), line)...)
			}
		}
	}
	return result
}

// Strikethrough nodes are produced by GFM as *ast.Emphasis-like custom kinds
// with Kind "Strikethrough". Their children are still traversed by the default
// branch above, which keeps the literal text safe.
var _ = util.Prioritized

func inlinePlainText(inlines []SafeInline) string {
	var out strings.Builder
	for _, inline := range inlines {
		switch inline.Kind {
		case "text", "code":
			out.WriteString(inline.Text)
		case "softbreak", "hardbreak":
			out.WriteByte(' ')
		case "image":
			out.WriteString(inline.Text)
		case "wiki":
			if inline.Text != "" {
				out.WriteString(inline.Text)
			}
		default:
			if inline.Text != "" {
				out.WriteString(inline.Text)
			}
			out.WriteString(inlinePlainText(inline.Children))
		}
	}
	return strings.TrimSpace(out.String())
}

// PlainText returns the visible prose in block order, excluding code and raw
// HTML. The exporter uses it for publication search data.
func (s SafeDocument) PlainText() string {
	var out strings.Builder
	writeBlocksText(&out, s.Blocks)
	return strings.TrimSpace(out.String())
}

func writeBlocksText(out *strings.Builder, blocks []SafeBlock) {
	for _, block := range blocks {
		switch block.Kind {
		case "heading", "paragraph":
			out.WriteString(inlinePlainText(block.Inlines))
			out.WriteByte('\n')
		case "list":
			for _, item := range block.Items {
				writeBlocksText(out, item.Blocks)
			}
		case "blockquote":
			writeBlocksText(out, block.Children)
		case "table":
			for _, cell := range block.Header {
				out.WriteString(inlinePlainText(cell))
				out.WriteByte(' ')
			}
			out.WriteByte('\n')
			for _, row := range block.Rows {
				for _, cell := range row {
					out.WriteString(inlinePlainText(cell))
					out.WriteByte(' ')
				}
				out.WriteByte('\n')
			}
		}
	}
}

// InlinePlainText exposes visible text of a cell or paragraph to exporters.
func InlinePlainText(inlines []SafeInline) string { return inlinePlainText(inlines) }
