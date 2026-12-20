package exporter

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	stdhtml "html"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

var (
	siteAttrPattern  = regexp.MustCompile(`(?i)\b(?:href|src)="([^"]*)"`)
	siteIDPattern    = regexp.MustCompile(`(?i)\bid="([^"]*)"`)
	siteStripPattern = regexp.MustCompile(`(?is)<(?:script|template)\b[^>]*>.*?</(?:script|template)>`)
)

// validateSiteAddresses checks every generated href/src in the site files:
// each relative path must exist inside the composition and each fragment must
// name an actual id in the target page. The generator never emits active
// external addresses, so any URL scheme other than a data image is a failure.
func validateSiteAddresses(files map[string][]byte) error {
	ids := make(map[string]map[string]bool)
	for name, data := range files {
		if !strings.HasSuffix(strings.ToLower(name), ".html") {
			continue
		}
		set := make(map[string]bool)
		for _, match := range siteIDPattern.FindAllStringSubmatch(string(data), -1) {
			set[stdhtml.UnescapeString(match[1])] = true
		}
		ids[name] = set
	}
	check := func(name, value string) error {
		if value == "" {
			return ErrSiteIntegrity
		}
		trimmed := strings.TrimSpace(value)
		if strings.HasPrefix(strings.ToLower(trimmed), "data:image/") {
			return nil
		}
		beforeFragment, fragment, hasFragment := strings.Cut(trimmed, "#")
		if strings.ContainsAny(beforeFragment, "?") || strings.HasPrefix(beforeFragment, "/") || strings.Contains(beforeFragment, `\`) {
			return ErrSiteIntegrity
		}
		if index := strings.IndexByte(beforeFragment, ':'); index >= 0 {
			return ErrSiteIntegrity
		}
		target := name
		if beforeFragment != "" {
			target = path.Clean(path.Join(path.Dir(name), beforeFragment))
			if target == ".." || strings.HasPrefix(target, "../") || (!strings.HasPrefix(target, "pages/") &&
				!strings.HasPrefix(target, "assets/") && target != "index.html") {
				return ErrSiteIntegrity
			}
		}
		if _, exists := files[target]; !exists {
			return ErrSiteIntegrity
		}
		if hasFragment && fragment != "" {
			decoded, err := url.PathUnescape(fragment)
			if err != nil || !ids[target][decoded] {
				return ErrSiteIntegrity
			}
		}
		return nil
	}
	for name, data := range files {
		if !strings.HasSuffix(strings.ToLower(name), ".html") {
			continue
		}
		cleaned := siteStripPattern.ReplaceAllString(string(data), "")
		for _, match := range siteAttrPattern.FindAllStringSubmatch(cleaned, -1) {
			if err := check(name, stdhtml.UnescapeString(match[1])); err != nil {
				return err
			}
		}
	}
	return nil
}

const searchScript = `(function () {
  "use strict";
  var dataNode = document.getElementById("atlas-search-data");
  var input = document.getElementById("site-search");
  var list = document.getElementById("site-search-results");
  var status = document.getElementById("site-search-status");
  var clearButton = document.getElementById("site-search-clear");
  if (!dataNode || !input || !list || !status) return;
  var pages = [];
  var rawData = dataNode.content && dataNode.content.textContent ? dataNode.content.textContent : (dataNode.textContent || "[]");
  try { pages = JSON.parse(rawData); } catch (error) { pages = []; }
  if (!Array.isArray(pages)) pages = [];
  var hrefPattern = /^pages\/p-\d+\.html(?:#[\p{L}\p{N}_-]+)?$/u;
  function norm(value) { return String(value || "").normalize("NFC").toLocaleLowerCase("ru"); }
  function render(query) {
    while (list.firstChild) list.removeChild(list.firstChild);
    var needle = norm(query).trim();
    if (!needle) { status.textContent = ""; return; }
    var found = 0;
    for (var p = 0; p < pages.length && found < 50; p++) {
      var page = pages[p];
      if (!page || typeof page.path !== "string" || typeof page.title !== "string" || !Array.isArray(page.sections)) continue;
      for (var s = 0; s < page.sections.length && found < 50; s++) {
        var section = page.sections[s];
        if (!section || typeof section.text !== "string") continue;
        var text = norm(section.text);
        var at = text.indexOf(needle);
        if (at < 0) continue;
        var href = page.path + (typeof section.anchor === "string" && section.anchor ? "#" + section.anchor : "");
        if (!hrefPattern.test(href)) continue;
        var item = document.createElement("li");
        var link = document.createElement("a");
        link.setAttribute("href", href);
        link.textContent = page.title;
        var snippet = document.createElement("span");
        snippet.className = "search-snippet";
        var start = Math.max(0, at - 40);
        var end = Math.min(section.text.length, at + needle.length + 80);
        snippet.textContent = (start > 0 ? "…" : "") + section.text.slice(start, end) + (end < section.text.length ? "…" : "");
        item.appendChild(link);
        item.appendChild(snippet);
        list.appendChild(item);
        found++;
      }
    }
    status.textContent = found === 0 ? "Ничего не найдено." : "Найдено совпадений: " + String(found);
  }
  input.addEventListener("input", function () { render(input.value); });
  if (clearButton) clearButton.addEventListener("click", function () { input.value = ""; render(""); input.focus(); });
  render(input.value);
})();`

var searchScriptHash = func() string {
	sum := sha256.Sum256([]byte(searchScript))
	return base64.StdEncoding.EncodeToString(sum[:])
}()

type searchSection struct {
	Anchor string `json:"anchor,omitempty"`
	Text   string `json:"text"`
}

type searchPage struct {
	Path     string          `json:"path"`
	Title    string          `json:"title"`
	Sections []searchSection `json:"sections"`
}

type sitePage struct {
	File     *vaultFile
	Doc      *builtDocument
	PageFile string // pages/p-N.html
	Path     string
	Title    string
}

type tocFolder struct {
	name    string
	folders map[string]*tocFolder
	pages   []tocPage
}

type tocPage struct {
	title    string
	href     string
	path     string
	filename string
}

func newTocFolder(name string) *tocFolder {
	return &tocFolder{name: name, folders: map[string]*tocFolder{}}
}

func (f *tocFolder) insert(relative, title, pageFile string) {
	segments := strings.Split(relative, "/")
	current := f
	for _, segment := range segments[:len(segments)-1] {
		key := strings.ToLower(segment)
		next := current.folders[key]
		if next == nil {
			next = newTocFolder(segment)
			current.folders[key] = next
		}
		current = next
	}
	current.pages = append(current.pages, tocPage{title: title, href: pageFile, path: relative, filename: path.Base(relative)})
}

func renderTOC(w *strings.Builder, folder *tocFolder) {
	folders := make([]*tocFolder, 0, len(folder.folders))
	for _, child := range folder.folders {
		folders = append(folders, child)
	}
	sort.Slice(folders, func(i, j int) bool {
		return strings.ToLower(folders[i].name) < strings.ToLower(folders[j].name)
	})
	sort.SliceStable(folder.pages, func(i, j int) bool {
		left, right := strings.ToLower(folder.pages[i].title), strings.ToLower(folder.pages[j].title)
		if left == right {
			return strings.ToLower(folder.pages[i].path) < strings.ToLower(folder.pages[j].path)
		}
		return left < right
	})
	w.WriteString("<ul>\n")
	for _, child := range folders {
		w.WriteString(`<li><span class="folder">`)
		w.WriteString(escapeHTML(child.name))
		w.WriteString("</span>\n")
		renderTOC(w, child)
		w.WriteString("</li>\n")
	}
	titleCounts := map[string]int{}
	for _, page := range folder.pages {
		titleCounts[strings.ToLower(page.title)]++
	}
	for _, page := range folder.pages {
		label := page.title
		if titleCounts[strings.ToLower(page.title)] > 1 {
			label = page.title + " — " + page.filename
		}
		w.WriteString(`<li><a class="page-link" href="`)
		w.WriteString(escapeHTML(page.href))
		w.WriteString(`">`)
		w.WriteString(escapeHTML(label))
		w.WriteString("</a></li>\n")
	}
	w.WriteString("</ul>\n")
}

func sanitizeSiteName(value string) string {
	var out strings.Builder
	for _, r := range value {
		switch {
		case r < 32:
		case strings.ContainsRune(`<>:"/\|?*`, r):
			out.WriteByte('-')
		default:
			out.WriteRune(r)
		}
	}
	cleaned := strings.TrimSpace(out.String())
	cleaned = strings.TrimRight(cleaned, ". ")
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".") {
		cleaned = "atlas-site"
	}
	if !validDestinationName(cleaned) {
		cleaned = "atlas-site"
	}
	return cleaned
}

func siteTargetName(snap *snapshot, selection SiteSelection) string {
	base := filepath.Base(snap.root)
	if !selection.Root && len(selection.IncludeDirs) == 1 && len(selection.IncludeNotes) == 0 {
		base = path.Base(selection.IncludeDirs[0])
	}
	return sanitizeSiteName(base)
}

func sortedExclusions(values []Exclusion) []Exclusion {
	result := append([]Exclusion(nil), values...)
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Path != result[j].Path {
			return result[i].Path < result[j].Path
		}
		if result[i].Line != result[j].Line {
			return result[i].Line < result[j].Line
		}
		if result[i].Code != result[j].Code {
			return result[i].Code < result[j].Code
		}
		return result[i].Target < result[j].Target
	})
	return result
}

func selectionPathsValid(selection SiteSelection) bool {
	check := func(paths []string) bool {
		for _, relative := range paths {
			if !vault.IndexPathAllowed(relative) {
				return false
			}
		}
		return true
	}
	return check(selection.IncludeDirs) && check(selection.ExcludeDirs) && check(selection.IncludeNotes) && check(selection.ExcludeNotes)
}

func underDir(relative, dir string) bool {
	return relative == dir || strings.HasPrefix(strings.ToLower(relative), strings.ToLower(dir)+"/")
}

func (s *Service) resolveSiteSelection(snap *snapshot, selection SiteSelection) ([]*vaultFile, []Exclusion, error) {
	if !selectionPathsValid(selection) {
		return nil, nil, vault.ErrOperation
	}
	includeDirs := make(map[string]bool, len(selection.IncludeDirs))
	for _, relative := range selection.IncludeDirs {
		if _, ok := snap.dirs[lowerPath(relative)]; !ok {
			return nil, nil, ErrPlanStale
		}
		includeDirs[lowerPath(relative)] = true
	}
	excludeDirs := make([]string, 0, len(selection.ExcludeDirs))
	for _, relative := range selection.ExcludeDirs {
		if _, ok := snap.dirs[lowerPath(relative)]; !ok {
			return nil, nil, ErrPlanStale
		}
		excludeDirs = append(excludeDirs, relative)
	}
	includeNotes := make(map[string]bool, len(selection.IncludeNotes))
	for _, relative := range selection.IncludeNotes {
		file := snap.files[lowerPath(relative)]
		if file == nil || file.Kind != "note" {
			return nil, nil, ErrPlanStale
		}
		includeNotes[lowerPath(relative)] = true
	}
	excludeNotes := make(map[string]bool, len(selection.ExcludeNotes))
	for _, relative := range selection.ExcludeNotes {
		file := snap.files[lowerPath(relative)]
		if file == nil || file.Kind != "note" {
			return nil, nil, ErrPlanStale
		}
		excludeNotes[lowerPath(relative)] = true
	}
	var selected []*vaultFile
	privateExclusions := []Exclusion{}
	for _, file := range snap.list {
		if file.Kind != "note" {
			continue
		}
		key := lowerPath(file.Path)
		inScope := selection.Root || includeNotes[key]
		if !inScope {
			for dir := range includeDirs {
				if underDir(key, dir) {
					inScope = true
					break
				}
			}
		}
		if !inScope {
			continue
		}
		excluded := excludeNotes[key]
		if !excluded {
			for _, dir := range excludeDirs {
				if underDir(file.Path, dir) {
					excluded = true
					break
				}
			}
		}
		if excluded {
			continue
		}
		if file.Private || snap.priv.Covers(file.Path) {
			privateExclusions = append(privateExclusions, Exclusion{Code: ExclusionPrivate,
				Message: "Папка исключена настройками приватности.", Path: file.Path, Target: file.Path})
			continue
		}
		if !file.Readable {
			return nil, nil, vault.ErrStaleNode
		}
		selected = append(selected, file)
	}
	if len(selected) == 0 {
		return nil, sortedExclusions(privateExclusions), ErrEmptySelection
	}
	if len(selected) > s.maxPages {
		return nil, nil, ErrLimit
	}
	return selected, sortedExclusions(privateExclusions), nil
}

type searchBuilder struct {
	sections []searchSection
	text     strings.Builder
}

func (b *searchBuilder) appendText(value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	if b.text.Len() > 0 {
		b.text.WriteString("\n")
	}
	b.text.WriteString(value)
}

func inlineText(inlines []renderInline) string {
	var out strings.Builder
	var walk func([]renderInline)
	walk = func(items []renderInline) {
		for _, inline := range items {
			switch inline.Kind {
			case "text", "code":
				out.WriteString(inline.Text)
			case "softbreak", "hardbreak":
				out.WriteByte(' ')
			case "link":
				out.WriteString(inline.Text)
			case "image", "placeholder":
				// Only the caption is visible text; alt text and placeholders
				// are not searchable published content.
				if inline.Caption != "" {
					out.WriteString(inline.Caption)
				}
			default:
				walk(inline.Children)
			}
		}
	}
	walk(inlines)
	return strings.TrimSpace(out.String())
}

func collectSearchSections(blocks []renderBlock, current *searchSection, sections *[]searchSection) {
	ensure := func() {
		if *current == (searchSection{}) {
			*current = searchSection{}
		}
	}
	_ = ensure
	appendTo := func(text string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		if current.Text != "" {
			current.Text += "\n"
		}
		current.Text += text
	}
	var walk func([]renderBlock)
	walk = func(items []renderBlock) {
		for _, block := range items {
			switch block.Kind {
			case "heading":
				if current.Text != "" || current.Anchor != "" {
					*sections = append(*sections, *current)
				}
				*current = searchSection{Anchor: block.ID}
				appendTo(inlineText(block.Inlines))
			case "paragraph":
				appendTo(inlineText(block.Inlines))
			case "list":
				for _, item := range block.Items {
					walk(item.Blocks)
				}
			case "blockquote":
				walk(block.Children)
			case "table":
				for _, cell := range block.Header {
					appendTo(inlineText(cell))
				}
				for _, row := range block.Rows {
					for _, cell := range row {
						appendTo(inlineText(cell))
					}
				}
			case "code":
				appendTo(block.Text)
			case "html":
				appendTo(block.Text)
			case "figure", "image":
				if block.Caption != "" {
					appendTo(block.Caption)
				}
			}
		}
	}
	walk(blocks)
	if current.Text != "" || current.Anchor != "" {
		*sections = append(*sections, *current)
	}
	*current = searchSection{}
}

func buildSearchPages(pages []sitePage, limit int) ([]searchPage, error) {
	result := make([]searchPage, 0, len(pages))
	total := 0
	for _, page := range pages {
		sections := []searchSection{}
		current := searchSection{}
		collectSearchSections(page.Doc.Blocks, &current, &sections)
		// Remove empty trailing sections; a page is still searchable by title.
		filtered := sections[:0]
		for _, section := range sections {
			if strings.TrimSpace(section.Text) == "" && section.Anchor == "" {
				continue
			}
			total += len(section.Text)
			if total > limit {
				return nil, ErrLimit
			}
			filtered = append(filtered, section)
		}
		if len(filtered) == 0 {
			filtered = append(filtered, searchSection{Text: page.Title})
		}
		result = append(result, searchPage{Path: page.PageFile, Title: page.Title, Sections: filtered})
	}
	return result, nil
}

func sitePageHTML(doc *builtDocument, body string, pageFile, indexHref string) []byte {
	title := doc.Title
	var out strings.Builder
	out.WriteString("<!doctype html>\n<html lang=\"ru\">\n<head>\n<meta charset=\"utf-8\">\n")
	out.WriteString(`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; font-src 'none'; script-src 'none'; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-src 'none'; object-src 'none'">` + "\n")
	out.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">` + "\n")
	out.WriteString("<title>" + escapeHTML(title) + "</title>\n<style>")
	out.WriteString(exportCSS)
	out.WriteString("</style>\n</head>\n<body>\n")
	out.WriteString(`<nav class="page-nav" aria-label="Навигация по сайту"><a href="`)
	out.WriteString(escapeHTML(indexHref))
	out.WriteString(`">← К оглавлению</a><span class="page-path">`)
	out.WriteString(escapeHTML(doc.File.Path))
	out.WriteString("</span></nav>\n")
	out.WriteString(body)
	out.WriteString("</body>\n</html>\n")
	return []byte(out.String())
}

func siteIndexHTML(siteTitle string, indexBody, pagesJSON string) []byte {
	var out strings.Builder
	out.WriteString("<!doctype html>\n<html lang=\"ru\">\n<head>\n<meta charset=\"utf-8\">\n")
	out.WriteString(`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; font-src 'none'; script-src 'sha256-` + searchScriptHash + `'; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-src 'none'; object-src 'none'">` + "\n")
	out.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">` + "\n")
	out.WriteString("<title>" + escapeHTML(siteTitle) + "</title>\n<style>")
	out.WriteString(exportCSS)
	out.WriteString("</style>\n</head>\n<body>\n")
	out.WriteString(`<main class="site-index">` + "\n")
	out.WriteString(indexBody)
	out.WriteString("\n</main>\n")
	out.WriteString(`<template id="atlas-search-data">`)
	out.WriteString(pagesJSON)
	out.WriteString("</template>\n<script>")
	out.WriteString(searchScript)
	out.WriteString("</script>\n</body>\n</html>\n")
	return []byte(out.String())
}

func renderSiteIndexBody(siteTitle string, folder *tocFolder, pageCount int) string {
	var body strings.Builder
	body.WriteString("<header><h1>")
	body.WriteString(escapeHTML(siteTitle))
	body.WriteString("</h1><p class=\"page-path\">Опубликованных страниц: ")
	body.WriteString(itoa(pageCount))
	body.WriteString("</p></header>\n")
	body.WriteString(`<section class="search" aria-label="Поиск по сайту">` + "\n")
	body.WriteString("<h2>Поиск</h2>\n")
	body.WriteString(`<div class="search-box"><label for="site-search">Слово или фраза</label><input id="site-search" type="search" autocomplete="off" placeholder="Введите запрос"><button id="site-search-clear" type="button">Очистить</button></div>` + "\n")
	body.WriteString(`<p id="site-search-status" class="search-status" role="status" aria-live="polite"></p>` + "\n")
	body.WriteString(`<ul id="site-search-results" class="search-results"></ul>` + "\n")
	body.WriteString("</section>\n")
	body.WriteString(`<nav class="toc" aria-label="Оглавление">` + "\n<h2>Оглавление</h2>\n")
	renderTOC(&body, folder)
	body.WriteString("</nav>\n")
	return body.String()
}

func (s *Service) prepareSiteRecord(ctx context.Context, taskID string, selection SiteSelection, destinationID string, dest destinationRecord, rendererIdentity string, snap *snapshot, reuse map[string]*builtAsset) (*planRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, cancellationSiteError(err)
	}
	selected, selectionExclusions, err := s.resolveSiteSelection(snap, selection)
	if err != nil {
		return nil, err
	}
	selectedSet := make(map[string]bool, len(selected))
	for _, file := range selected {
		selectedSet[lowerPath(file.Path)] = true
	}
	annotator := newAnnotator(ctx, snap, s.opts.Renderer, s.opts, "site", reuse)
	annotator.selected = selectedSet
	docs := make([]*builtDocument, 0, len(selected))
	for _, file := range selected {
		if err := ctx.Err(); err != nil {
			return nil, cancellationSiteError(err)
		}
		s.setProgress(taskID, "build", len(docs), len(selected), "Подготовка страниц сайта")
		raw, _, err := snap.readFile(ctx, file.Path, vault.MaxText)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, cancellationSiteError(err)
			}
			return nil, err
		}
		doc, err := annotator.annotateDocument(file, raw, false)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, cancellationSiteError(err)
			}
			return nil, err
		}
		docs = append(docs, doc)
	}
	if err := ctx.Err(); err != nil {
		return nil, cancellationSiteError(err)
	}
	if err := ctx.Err(); err != nil {
		return nil, cancellationSiteError(err)
	}
	assets := annotator.assets
	var assetBytes int64
	for _, asset := range assets {
		assetBytes += int64(len(asset.Data))
	}
	if assetBytes > s.maxAsset {
		return nil, ErrLimit
	}
	// Reserve deterministic short names for sorted pages and assets before any
	// links are generated.
	pages := make([]sitePage, 0, len(docs))
	pageFileByDoc := make(map[string]string, len(docs))
	for index, doc := range docs {
		pageFile := "pages/p-" + itoa(index+1) + ".html"
		pages = append(pages, sitePage{File: doc.File, Doc: doc, PageFile: pageFile, Path: doc.File.Path, Title: doc.Title})
		pageFileByDoc[lowerPath(doc.File.Path)] = pageFile
	}
	assetList := annotator.sortedAssets()
	assetFileByKey := make(map[string]string, len(assetList))
	for index, asset := range assetList {
		assetFileByKey[asset.Key] = "assets/a-" + itoa(index+1) + asset.extension()
	}
	files := make(map[string][]byte)
	var total int64
	addFile := func(name string, data []byte) error {
		total += int64(len(data))
		if total > s.maxOutput {
			return ErrLimit
		}
		files[name] = data
		return nil
	}
	for _, asset := range assetList {
		if err := addFile(assetFileByKey[asset.Key], asset.Data); err != nil {
			return nil, err
		}
	}
	for _, page := range pages {
		if err := ctx.Err(); err != nil {
			return nil, cancellationSiteError(err)
		}
		doc := page.Doc
		currentPage := page.PageFile
		env := &renderEnv{assets: assets}
		env.assetURL = func(asset *builtAsset) string {
			file, ok := assetFileByKey[asset.Key]
			if !ok {
				return ""
			}
			return siteRelativeURL(currentPage, file)
		}
		env.linkURL = func(inline renderInline) (string, bool) {
			if !inline.Active {
				return "", false
			}
			targetDoc := inline.TargetPath
			if lowerPath(targetDoc) == lowerPath(doc.File.Path) {
				if inline.AnchorID != "" {
					return "#" + escapeFragment(inline.AnchorID), true
				}
				return siteRelativeURL(currentPage, currentPage), true
			}
			targetFile, ok := pageFileByDoc[lowerPath(targetDoc)]
			if !ok {
				return "", false
			}
			href := siteRelativeURL(currentPage, targetFile)
			if inline.AnchorID != "" {
				href += "#" + escapeFragment(inline.AnchorID)
			}
			return href, true
		}
		body := renderDocumentHTML(doc, assets, env)
		pageHTML := sitePageHTML(doc, body, currentPage, "../index.html")
		if err := addFile(currentPage, pageHTML); err != nil {
			return nil, err
		}
	}
	searchPages, err := buildSearchPages(pages, s.maxSiteText)
	if err != nil {
		return nil, err
	}
	searchJSON, err := json.Marshal(searchPages)
	if err != nil {
		return nil, err
	}
	toc := newTocFolder("")
	for _, page := range pages {
		toc.insert(page.File.Path, page.Title, page.PageFile)
	}
	siteTitle := filepath.Base(snap.root)
	indexBody := renderSiteIndexBody(siteTitle, toc, len(pages))
	index := siteIndexHTML(siteTitle, indexBody, string(searchJSON))
	if err := addFile("index.html", index); err != nil {
		return nil, err
	}
	if err := validateSiteAddresses(files); err != nil {
		return nil, err
	}
	targetName := siteTargetName(snap, selection)
	destRecord := dest
	destRecord.TargetName = targetName
	destView := DestinationView{Kind: "folder", Path: filepath.Join(dest.ParentPath, targetName), Name: targetName, Directory: dest.ParentPath}
	issues := annotator.sortedIssues()
	exclusions := sortedExclusions(append(selectionExclusions, annotator.sortedExclusions()...))
	summary := Summary{Documents: []DocumentSummary{}, Assets: annotator.assetSummaries(), Exclusions: exclusions, Warnings: []Warning{}}
	for _, doc := range docs {
		summary.Documents = append(summary.Documents, DocumentSummary{Path: doc.File.Path, Title: doc.Title, Revision: doc.File.Revision})
	}
	resources := make(map[string]string, len(annotator.resources))
	for key, value := range annotator.resources {
		resources[key] = value
	}
	now := s.now()
	rec := &planRecord{planID: uuid.NewString(), kind: "site", format: FormatSite, createdAt: now,
		expiresAt: now.Add(s.ttl), snapshot: snap, rendererIdentity: rendererIdentity, resources: resources,
		selection: selection, destinationID: destinationID, destRecord: destRecord, destView: destView,
		assets: assets, exclusions: exclusions, issues: issues, summary: summary, siteFiles: files}
	return rec, nil
}

func cancellationSiteError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return errors.Join(ErrCancelled, err)
	}
	return err
}
