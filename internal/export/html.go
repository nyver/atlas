package exporter

import (
	"encoding/base64"
	"html"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

const exportCSS = `
:root { color-scheme: light; }
* { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
body { margin: 0; color: #1f2430; background: #fff; font-family: "Segoe UI", "Noto Sans", Arial, sans-serif; font-size: 15px; line-height: 1.55; }
a { color: #2d4f9e; text-decoration: underline; text-underline-offset: 2px; }
.document { max-width: 860px; margin: 0 auto; padding: 28px 32px 48px; }
h1, h2, h3, h4, h5, h6 { line-height: 1.25; margin: 1.2em 0 0.55em; break-after: avoid; page-break-after: avoid; }
h1 { font-size: 1.8em; } h2 { font-size: 1.45em; } h3 { font-size: 1.22em; } h4 { font-size: 1.08em; } h5, h6 { font-size: 1em; }
p { margin: 0.7em 0; }
ul, ol { margin: 0.6em 0; padding-left: 1.6em; }
li > p { margin: 0.2em 0; }
blockquote { margin: 0.9em 0; padding: 0.3em 1em; border-left: 3px solid #b8c2dc; color: #3a4358; background: #f7f8fc; }
hr { border: 0; border-top: 1px solid #d8dce8; margin: 1.4em 0; }
code { font-family: "Cascadia Mono", Consolas, "Liberation Mono", monospace; font-size: 0.93em; background: #f1f3f8; padding: 0.08em 0.3em; border-radius: 3px; }
pre { margin: 0.9em 0; padding: 12px 14px; background: #f5f6fa; border: 1px solid #e0e4ee; border-radius: 6px; overflow: hidden; white-space: pre-wrap; word-break: break-word; overflow-wrap: anywhere; }
pre code { background: transparent; padding: 0; font-size: 0.9em; }
.code-block { margin: 0.9em 0; }
.code-language { font-size: 0.78em; color: #5b6478; margin-bottom: 4px; text-transform: lowercase; }
.table-wrap { margin: 1em 0; overflow-x: auto; max-width: 100%; }
table { border-collapse: collapse; width: 100%; max-width: 100%; table-layout: auto; font-size: 0.94em; }
th, td { border: 1px solid #cfd5e4; padding: 7px 9px; vertical-align: top; text-align: left; overflow-wrap: anywhere; word-break: break-word; white-space: normal; }
th { background: #f3f5fa; font-weight: 600; }
.literal-html { white-space: pre-wrap; overflow-wrap: anywhere; background: #f7f8fa; border: 1px dashed #d4d8e3; padding: 10px 12px; border-radius: 5px; font-family: "Cascadia Mono", Consolas, monospace; font-size: 0.88em; }
.figure { display: inline-block; max-width: 100%; vertical-align: top; margin: 0.5em 0; }
figure { margin: 1em 0; max-width: 100%; break-inside: avoid; page-break-inside: avoid; }
img { display: block; max-width: 100%; height: auto; }
.figure img, figure img { margin: 0 auto; }
.caption, figcaption { display: block; margin-top: 5px; color: #4e586d; font-size: 0.88em; text-align: center; overflow-wrap: anywhere; }
.asset-missing { display: inline-block; padding: 6px 10px; border: 1px dashed #b9c0d1; border-radius: 4px; color: #5a6377; background: #fafbfe; font-style: italic; }
.placeholder { margin: 0.5em 0; }
.plain-link { color: inherit; }
.task-box { font-family: Consolas, monospace; margin-right: 0.3em; }
.page-nav { max-width: 860px; margin: 0 auto; padding: 16px 32px 0; display: flex; flex-wrap: wrap; align-items: center; gap: 12px; justify-content: space-between; font-size: 0.92em; }
.page-path { color: #5c6579; overflow-wrap: anywhere; }
.site-index { max-width: 900px; margin: 0 auto; padding: 28px 32px 48px; }
.site-index h1 { margin-top: 0; }
.search-box { display: flex; flex-wrap: wrap; gap: 8px; margin: 1em 0 0.5em; }
.search-box input { flex: 1 1 240px; min-width: 0; padding: 8px 10px; border: 1px solid #b9c1d3; border-radius: 4px; font: inherit; }
.search-results { list-style: none; padding: 0; margin: 0.5em 0 1.4em; }
.search-results li { padding: 8px 0; border-bottom: 1px solid #e4e8f1; }
.search-results .search-snippet { display: block; color: #4c566b; font-size: 0.9em; overflow-wrap: anywhere; }
.search-status { min-height: 1.3em; color: #4c566b; font-size: 0.9em; }
.toc ul { list-style: none; padding-left: 1.15em; }
.toc > ul { padding-left: 0; }
.toc li { margin: 0.3em 0; }
.toc .folder { font-weight: 600; color: #2d3445; }
.toc .page-link { display: inline-block; }
@page { size: A4; margin: 14mm; }
@media print {
  html, body { background: #fff; }
  body { font-size: 11pt; }
  .document { max-width: none; padding: 0; margin: 0; }
  .page-nav, .search-box, .search-results, .no-print { display: none !important; }
  .table-wrap { overflow: visible; }
  thead { display: table-header-group; }
  tr, img, figure, pre, blockquote { break-inside: avoid; page-break-inside: avoid; }
  h1, h2, h3, h4, h5, h6 { break-after: avoid; page-break-after: avoid; }
  a { color: inherit; text-decoration: none; }
}
`

type renderEnv struct {
	assets   map[string]*builtAsset
	assetURL func(*builtAsset) string
	linkURL  func(renderInline) (string, bool)
}

func escapeHTML(value string) string { return html.EscapeString(value) }

func escapeFragment(value string) string {
	return strings.ReplaceAll(url.PathEscape(value), "+", "%20")
}

func dataURI(asset *builtAsset) string {
	return "data:" + asset.MIME + ";base64," + base64.StdEncoding.EncodeToString(asset.Data)
}

func renderInlines(w *strings.Builder, env *renderEnv, inlines []renderInline) {
	for _, inline := range inlines {
		renderInlineHTML(w, env, inline)
	}
}

func renderInlineHTML(w *strings.Builder, env *renderEnv, inline renderInline) {
	switch inline.Kind {
	case "text":
		w.WriteString(escapeHTML(inline.Text))
	case "softbreak":
		w.WriteString("\n")
	case "hardbreak":
		w.WriteString("<br>\n")
	case "code":
		w.WriteString("<code>")
		w.WriteString(escapeHTML(inline.Text))
		w.WriteString("</code>")
	case "emphasis", "strong", "delete":
		tag := "em"
		if inline.Kind == "strong" {
			tag = "strong"
		} else if inline.Kind == "delete" {
			tag = "del"
		}
		w.WriteString("<" + tag + ">")
		renderInlines(w, env, inline.Children)
		w.WriteString("</" + tag + ">")
	case "link":
		if inline.Active && env.linkURL != nil {
			if href, ok := env.linkURL(inline); ok && href != "" {
				w.WriteString(`<a href="`)
				w.WriteString(escapeHTML(href))
				w.WriteString(`">`)
				w.WriteString(escapeHTML(inline.Text))
				w.WriteString(`</a>`)
				return
			}
		}
		w.WriteString(`<span class="plain-link">`)
		w.WriteString(escapeHTML(inline.Text))
		w.WriteString(`</span>`)
	case "image":
		asset := env.assets[inline.AssetKey]
		if asset == nil || len(asset.Data) == 0 || env.assetURL == nil {
			renderPlaceholderSpan(w, inline.Hint, inline.Caption)
			return
		}
		src := env.assetURL(asset)
		w.WriteString(`<span class="figure"><img src="`)
		w.WriteString(escapeHTML(src))
		w.WriteString(`" alt="`)
		w.WriteString(escapeHTML(inline.Alt))
		w.WriteString(`"`)
		if inline.Width > 0 && inline.Width <= 1200 {
			w.WriteString(` width="` + strconv.Itoa(inline.Width) + `" style="width:` + strconv.Itoa(inline.Width) + `px;max-width:100%;height:auto"`)
		}
		w.WriteString(`>`)
		if inline.Caption != "" {
			w.WriteString(`<span class="caption">`)
			w.WriteString(escapeHTML(inline.Caption))
			w.WriteString(`</span>`)
		}
		w.WriteString(`</span>`)
	case "placeholder":
		renderPlaceholderSpan(w, inline.Hint, inline.Caption)
	default:
		if inline.Text != "" {
			w.WriteString(escapeHTML(inline.Text))
		}
		renderInlines(w, env, inline.Children)
	}
}

func renderPlaceholderSpan(w *strings.Builder, hint, caption string) {
	if hint == "" {
		hint = "Изображение недоступно"
	}
	w.WriteString(`<span class="figure placeholder"><span class="asset-missing" role="img">`)
	w.WriteString(escapeHTML(hint))
	w.WriteString(`</span>`)
	if caption != "" {
		w.WriteString(`<span class="caption">`)
		w.WriteString(escapeHTML(caption))
		w.WriteString(`</span>`)
	}
	w.WriteString(`</span>`)
}

func renderStats(w *strings.Builder, env *renderEnv, blocks []renderBlock) {
	for _, block := range blocks {
		renderBlockHTML(w, env, block)
	}
}

func renderBlockHTML(w *strings.Builder, env *renderEnv, block renderBlock) {
	switch block.Kind {
	case "heading":
		level := block.Level
		if level < 1 || level > 6 {
			level = 1
		}
		tag := "h" + strconv.Itoa(level)
		w.WriteString("<" + tag + ` id="` + escapeHTML(block.ID) + `">`)
		renderInlines(w, env, block.Inlines)
		w.WriteString("</" + tag + ">\n")
	case "paragraph":
		w.WriteString("<p>")
		renderInlines(w, env, block.Inlines)
		w.WriteString("</p>\n")
	case "list":
		tag := "ul"
		attributes := ""
		if block.Ordered {
			tag = "ol"
			if block.Start > 1 {
				attributes = ` start="` + strconv.Itoa(block.Start) + `"`
			}
		}
		w.WriteString("<" + tag + attributes + ">\n")
		for _, item := range block.Items {
			w.WriteString("<li>")
			if item.Task == "checked" {
				w.WriteString(`<span class="task-box" aria-hidden="true">[x]</span> `)
			} else if item.Task == "unchecked" {
				w.WriteString(`<span class="task-box" aria-hidden="true">[ ]</span> `)
			}
			if len(item.Blocks) == 1 && item.Blocks[0].Kind == "paragraph" {
				renderInlines(w, env, item.Blocks[0].Inlines)
			} else {
				w.WriteString("\n")
				renderStats(w, env, item.Blocks)
			}
			w.WriteString("</li>\n")
		}
		w.WriteString("</" + tag + ">\n")
	case "blockquote":
		w.WriteString("<blockquote>\n")
		renderStats(w, env, block.Children)
		w.WriteString("</blockquote>\n")
	case "code":
		w.WriteString(`<div class="code-block">`)
		if block.Language != "" {
			w.WriteString(`<div class="code-language">`)
			w.WriteString(escapeHTML(block.Language))
			w.WriteString(`</div>`)
		}
		w.WriteString("<pre><code")
		if block.Language != "" {
			w.WriteString(` class="language-` + escapeHTML(block.Language) + `"`)
		}
		w.WriteString(">")
		w.WriteString(escapeHTML(block.Text))
		w.WriteString("</code></pre></div>\n")
	case "table":
		w.WriteString(`<div class="table-wrap"><table>`)
		if len(block.Header) > 0 {
			w.WriteString("<thead><tr>")
			for index, cell := range block.Header {
				w.WriteString("<th")
				if index < len(block.Align) && block.Align[index] != "" {
					w.WriteString(` style="text-align:` + block.Align[index] + `"`)
				}
				w.WriteString(">")
				renderInlines(w, env, cell)
				w.WriteString("</th>")
			}
			w.WriteString("</tr></thead>")
		}
		if len(block.Rows) > 0 {
			w.WriteString("<tbody>")
			for _, row := range block.Rows {
				w.WriteString("<tr>")
				for index, cell := range row {
					w.WriteString("<td")
					if index < len(block.Align) && block.Align[index] != "" {
						w.WriteString(` style="text-align:` + block.Align[index] + `"`)
					}
					w.WriteString(">")
					renderInlines(w, env, cell)
					w.WriteString("</td>")
				}
				w.WriteString("</tr>")
			}
			w.WriteString("</tbody>")
		}
		w.WriteString("</table></div>\n")
	case "thematic":
		w.WriteString("<hr>\n")
	case "html":
		w.WriteString(`<p class="literal-html">`)
		w.WriteString(escapeHTML(block.Text))
		w.WriteString("</p>\n")
	case "figure":
		asset := env.assets[block.AssetKey]
		if asset == nil || len(asset.Data) == 0 || env.assetURL == nil {
			renderPlaceholderFigure(w, block.Hint, block.Caption)
			return
		}
		w.WriteString(`<figure><img src="`)
		w.WriteString(escapeHTML(env.assetURL(asset)))
		w.WriteString(`" alt="`)
		w.WriteString(escapeHTML(block.Alt))
		w.WriteString(`">`)
		if block.Caption != "" {
			w.WriteString(`<figcaption>`)
			w.WriteString(escapeHTML(block.Caption))
			w.WriteString(`</figcaption>`)
		}
		w.WriteString("</figure>\n")
	}
}

func renderPlaceholderFigure(w *strings.Builder, hint, caption string) {
	if hint == "" {
		hint = "Иллюстрация недоступна"
	}
	w.WriteString(`<figure class="placeholder"><span class="asset-missing" role="img">`)
	w.WriteString(escapeHTML(hint))
	w.WriteString(`</span>`)
	if caption != "" {
		w.WriteString(`<figcaption>`)
		w.WriteString(escapeHTML(caption))
		w.WriteString(`</figcaption>`)
	}
	w.WriteString("</figure>\n")
}

func renderDocumentHTML(doc *builtDocument, assets map[string]*builtAsset, env *renderEnv) string {
	var body strings.Builder
	body.WriteString(`<article class="document">` + "\n")
	renderStats(&body, env, doc.Blocks)
	body.WriteString("</article>\n")
	return body.String()
}

func standaloneHTML(title string, doc *builtDocument, assets map[string]*builtAsset) []byte {
	env := &renderEnv{assets: assets, assetURL: dataURI}
	env.linkURL = func(inline renderInline) (string, bool) {
		if !inline.Active {
			return "", false
		}
		if inline.TargetKind == "local" || (inline.TargetPath == doc.File.Path && inline.AnchorID != "") {
			if inline.AnchorID == "" {
				return "", false
			}
			return "#" + escapeFragment(inline.AnchorID), true
		}
		return "", false
	}
	body := renderDocumentHTML(doc, assets, env)
	var out strings.Builder
	out.WriteString("<!doctype html>\n<html lang=\"ru\">\n<head>\n<meta charset=\"utf-8\">\n")
	out.WriteString(`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src 'none'; script-src 'none'; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-src 'none'; object-src 'none'">` + "\n")
	out.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">` + "\n")
	out.WriteString("<title>" + escapeHTML(title) + "</title>\n<style>")
	out.WriteString(exportCSS)
	out.WriteString("</style>\n</head>\n<body>\n")
	out.WriteString(body)
	out.WriteString("</body>\n</html>\n")
	return []byte(out.String())
}

func siteRelativeURL(fromFile, toFile string) string {
	fromDir := path.Dir(fromFile)
	if fromDir == "." {
		fromDir = ""
	}
	relative, err := filepath.Rel(filepath.FromSlash(fromDir), filepath.FromSlash(toFile))
	if err != nil {
		return toFile
	}
	return filepath.ToSlash(relative)
}
