package document

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type Properties struct {
	Title    string   `json:"title"`
	Aliases  []string `json:"aliases"`
	Tags     []string `json:"tags"`
	Kind     string   `json:"kind"`
	Status   string   `json:"status"`
	Owner    string   `json:"owner"`
	Systems  []string `json:"systems"`
	ReviewOn string   `json:"reviewOn"`
	Invalid  bool     `json:"invalid"`
}

type Heading struct {
	Title string `json:"title"`
	Level int    `json:"level"`
	Line  int    `json:"line"`
}

type Link struct {
	Raw, Label, Relation string
	Wiki                 bool
	Line                 int
}

type Chunk struct {
	Heading, Body, Hash string
	First, Last         int
	Offset              int
}

type Snapshot struct {
	Path, Revision, Kind, Title string
	Bytes, Modified             int64
	Meta                        Properties
	Headings                    []Heading
	Links                       []Link
	Chunks                      []Chunk
	Blocks                      []TextBlock
	Text                        string
	Command                     *Command
}

func Key(value string) string {
	return norm.NFC.String(cases.Fold().String(strings.TrimSpace(value)))
}

func Anchor(value string) string {
	var out strings.Builder
	pendingSpace := false
	for _, letter := range Key(value) {
		switch {
		case unicode.IsSpace(letter):
			if !pendingSpace {
				out.WriteByte('-')
				pendingSpace = true
			}
		case unicode.IsLetter(letter) || unicode.IsNumber(letter) || letter == '_' || letter == '-':
			out.WriteRune(letter)
			pendingSpace = false
		}
	}
	return out.String()
}

func Kind(filename string) string {
	switch strings.ToLower(path.Ext(filename)) {
	case ".md", ".markdown":
		return "md"
	case ".mermaid", ".mmd":
		return "mermaid"
	case ".plantuml", ".puml":
		return "plantuml"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return "image"
	case ".base":
		return "base"
	default:
		return ""
	}
}

func Parse(filename, kind string, raw []byte) Snapshot {
	out := Snapshot{Path: filename, Kind: kind, Title: strings.TrimSuffix(path.Base(filename), path.Ext(filename))}
	if kind == "base" || kind == "image" {
		out.Chunks = []Chunk{{First: 1, Last: 1, Hash: hash("")}}
		return out
	}
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	raw = bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
	out.Text = string(raw)
	if kind != "md" {
		out.Chunks = sections(out.Text, nil, 1, 0)
		return out
	}
	body, first, yamlText, invalid := frontMatter(raw)
	out.Meta, out.Links = readProperties(yamlText, invalid)
	out.Command = parseCommand(yamlText, invalid, string(body))
	lines := lineOffsets(body)
	md := goldmark.New(goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(wikiParser{}, 150))))
	root := md.Parser().Parse(text.NewReader(body))
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.Heading:
			if n.Lines().Len() != 0 {
				title := strings.TrimSpace(string(n.Text(body)))
				out.Headings = append(out.Headings, Heading{title, n.Level, first + lineFor(lines, n.Lines().At(0).Start)})
			}
		case *wikiNode:
			out.Links = append(out.Links, Link{n.target, n.label, n.relation, true, first + lineFor(lines, n.offset)})
		case *ast.Link:
			out.Links = append(out.Links, Link{string(n.Destination), string(n.Text(body)), "markdown", false, first + lineFor(lines, inlineOffset(n))})
		case *ast.Image:
			out.Links = append(out.Links, Link{string(n.Destination), string(n.Text(body)), "embed", false, first + lineFor(lines, inlineOffset(n))})
		}
		return ast.WalkContinue, nil
	})
	if out.Meta.Title != "" {
		out.Title = out.Meta.Title
	} else if i := slices.IndexFunc(out.Headings, func(h Heading) bool { return h.Level == 1 && h.Title != "" }); i >= 0 {
		out.Title = out.Headings[i].Title
	}
	offset := len(raw) - len(body)
	out.Blocks = extractBlocks(root, body, lines, first)
	out.Chunks = sections(out.Text[offset:], out.Headings, first, offset)
	return out
}

func lineOffsets(body []byte) []int {
	offsets := []int{0}
	for i, char := range body {
		if char == '\n' {
			offsets = append(offsets, i+1)
		}
	}
	return offsets
}

func lineFor(offsets []int, position int) int {
	return max(0, sort.Search(len(offsets), func(i int) bool { return offsets[i] > position })-1)
}

func inlineOffset(node ast.Node) int {
	var position = -1
	_ = ast.Walk(node, func(child ast.Node, entering bool) (ast.WalkStatus, error) {
		if segment, ok := child.(*ast.Text); entering && ok {
			position = segment.Segment.Start
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	if position >= 0 {
		return position
	}
	for parent := node.Parent(); parent != nil; parent = parent.Parent() {
		if parent.Type() == ast.TypeBlock && parent.Lines().Len() > 0 {
			return parent.Lines().At(0).Start
		}
	}
	return 0
}

type wikiNode struct {
	ast.BaseInline
	target, label, relation string
	offset                  int
}

var wikiKind = ast.NewNodeKind("AtlasWikiLink")

func (n *wikiNode) Kind() ast.NodeKind { return wikiKind }
func (n *wikiNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"Target": n.target}, nil)
}

type wikiParser struct{}

func (wikiParser) Trigger() []byte { return []byte{'[', '!'} }

func (wikiParser) Parse(_ ast.Node, reader text.Reader, _ parser.Context) ast.Node {
	line, segment := reader.PeekLine()
	start, relation := 2, "wiki"
	if bytes.HasPrefix(line, []byte("![[")) {
		start, relation = 3, "embed"
	} else if !bytes.HasPrefix(line, []byte("[[")) {
		return nil
	}
	end := bytes.Index(line[start:], []byte("]]"))
	if end < 1 || end > 2048 {
		return nil
	}
	raw := string(line[start : start+end])
	target, label, _ := strings.Cut(raw, "|")
	target, label = strings.TrimSpace(target), strings.TrimSpace(label)
	if target == "" || strings.ContainsAny(target, "[]") {
		return nil
	}
	reader.Advance(start + end + 2)
	return &wikiNode{target: target, label: label, relation: relation, offset: segment.Start}
}

func frontMatter(raw []byte) (body []byte, first int, yamlText []byte, invalid bool) {
	firstLine, _, found := bytes.Cut(raw, []byte{'\n'})
	if !found || !bytes.Equal(bytes.TrimRight(firstLine, " \t"), []byte("---")) {
		return raw, 1, nil, false
	}
	rest := raw[len(firstLine)+1:]
	remaining := rest
	for line := 2; len(remaining) > 0; line++ {
		current, next, _ := bytes.Cut(remaining, []byte{'\n'})
		if len(rest)-len(remaining) > 64*1024 {
			break
		}
		if bytes.Equal(bytes.TrimRight(current, " \t"), []byte("---")) {
			return next, line + 1, rest[:len(rest)-len(remaining)], false
		}
		remaining = next
	}
	return raw, 1, nil, true
}

func readProperties(source []byte, invalid bool) (Properties, []Link) {
	props := Properties{Invalid: invalid, Aliases: []string{}, Tags: []string{}, Systems: []string{}}
	if len(bytes.TrimSpace(source)) == 0 {
		return props, nil
	}
	var root, trailing yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	if err := decoder.Decode(&root); err != nil || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode ||
		decoder.Decode(&trailing) != io.EOF || !validYAML(&root, 0) {
		props.Invalid = true
		return props, nil
	}
	var links []Link
	entries := root.Content[0].Content
	for i := 0; i+1 < len(entries); i += 2 {
		key, value := entries[i].Value, entries[i+1]
		switch key {
		case "title":
			props.Title = scalar(value)
		case "kind":
			props.Kind = scalar(value)
		case "status":
			props.Status = scalar(value)
		case "owner":
			props.Owner = scalar(value)
		case "review_on":
			props.ReviewOn = scalar(value)
		case "aliases":
			props.Aliases = scalars(value)
		case "tags":
			props.Tags = scalars(value)
		case "systems":
			props.Systems = scalars(value)
		}
		if key != "owner" && key != "systems" {
			continue
		}
		nodes := []*yaml.Node{value}
		if value.Kind == yaml.SequenceNode {
			nodes = value.Content
		}
		for _, node := range nodes {
			raw := scalar(node)
			if strings.HasPrefix(raw, "[[") && strings.HasSuffix(raw, "]]") {
				target, label, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(raw, "[["), "]]"), "|")
				links = append(links, Link{strings.TrimSpace(target), label, "property", true, node.Line + 1})
			}
		}
	}
	return props, links
}

func validYAML(node *yaml.Node, depth int) bool {
	if depth > 16 || node.Kind == yaml.AliasNode || node.Tag == "!!merge" ||
		(node.Tag != "" && !strings.HasPrefix(node.Tag, "!!")) {
		return false
	}
	for _, child := range node.Content {
		if !validYAML(child, depth+1) {
			return false
		}
	}
	return true
}

func scalar(node *yaml.Node) string {
	if node.Kind != yaml.ScalarNode || node.Tag == "!!null" {
		return ""
	}
	return strings.TrimSpace(node.Value)
}

func scalars(node *yaml.Node) []string {
	values := []string{}
	nodes := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		nodes = node.Content
	}
	for _, child := range nodes {
		if value := scalar(child); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func sections(body string, headings []Heading, first, offset int) []Chunk {
	offsets := lineOffsets([]byte(body))
	chunks := []Chunk{}
	add := func(heading string, start, end int) {
		const budget = 8192
		for cursor := start; cursor < end; {
			next := min(end, cursor+budget)
			if next < end {
				if newline := strings.LastIndexByte(body[cursor:next], '\n'); newline >= 0 {
					next = cursor + newline + 1
				} else {
					for next > cursor && !utf8.RuneStart(body[next]) {
						next--
					}
				}
			}
			value := body[cursor:next]
			chunks = append(chunks, Chunk{heading, value, hash(value), first + lineFor(offsets, cursor), first + lineFor(offsets, next-1), offset + cursor})
			cursor = next
		}
	}
	start, heading := 0, ""
	for _, item := range headings {
		at := offsets[item.Line-first]
		add(heading, start, at)
		start, heading = at, item.Title
	}
	add(heading, start, len(body))
	if len(chunks) == 0 {
		chunks = append(chunks, Chunk{First: first, Last: first, Hash: hash("")})
	}
	return chunks
}

func hash(text string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
}
