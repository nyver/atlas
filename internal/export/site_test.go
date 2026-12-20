package exporter

import (
	"encoding/json"
	"errors"
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func siteFixture(t *testing.T) (string, string) {
	t.Helper()
	root, profile := t.TempDir(), t.TempDir()
	writeFile(t, root, "Root.md", "# Корень\n\nКорневой текст.\n")
	writeFile(t, root, "A/one.md", `---
title: Первая
---
# Первая

Ссылка на [[B/target|Цель]] и [[B/target#Раздел]] и [Пробел](пробел%20%231.md) и [свой раздел](#свой-раздел).

Цикл: [[B/target|Цель]] и [[B/target]].

Приватная [[Private/secret]] и [[Private/secret|Секретная подпись]], внешняя [сайт](https://example.org/path), отсутствующая [[nope]], неоднозначная [[same]].

![[B/target]]

![Общая](../assets/shared.png)<!--atlas-image {"width":200,"caption":"Общая подпись"}-->

![[../assets/shared.png|180]]

![[diagram.mmd]]

`+"```mermaid\nflowchart LR\nA-->B\n```"+`

## Свой раздел

Текст своего раздела.
`)
	writeFile(t, root, "A/dup.md", "# Дубль\n\nТекст дубля из A.\n")
	writeFile(t, root, "A/dupheads.md", "# Дубли заголовков\n\n## Повтор\n\nПервый повтор.\n\n## Повтор\n\nВторой повтор.\n")
	writeFile(t, root, "A/removed.md", "# Снята\n\nExcludedControlString 555\n")
	writeFile(t, root, "A/пробел #1.md", "# Пробел и решётка\n\nТекст с пробелом и решёткой.\n")
	writeFile(t, root, "A/diagram.mmd", "flowchart LR\nA-->B\n")
	writeBytes(t, root, "A/unused-neighbor.png", makePNG(t, 4, 4, color.RGBA{1, 2, 3, 255}))
	writeFile(t, root, "A/sub/note.md", "# Заметка из подпапки\n\nSubControlString 777\n")
	writeFile(t, root, "A/sub/same.md", "# Одинаковая\n\nОдинаковая из A.\n")
	writeFile(t, root, "B/target.md", `# Цель B

## Раздел

Текст цели B. [[A/one|Назад]].

[[A/dupheads#Повтор]] и [[A/dupheads#Нет раздела]].
`)
	writeFile(t, root, "B/dup.md", "# Дубль\n\nТекст дубля из B.\n")
	writeFile(t, root, "B/same.md", "# Одинаковая\n\nОдинаковая из B.\n")
	writeBytes(t, root, "assets/shared.png", makePNG(t, 6, 3, color.RGBA{220, 30, 40, 255}))
	writeBytes(t, root, "assets/unused.png", makePNG(t, 7, 4, color.RGBA{40, 30, 220, 255}))
	writeFile(t, root, "Private/secret.md", "# Приватная\n\nUniquePrivateControlString 987654\n\n[[A/one]]\n")
	writeBytes(t, root, "Private/secret.png", makePNG(t, 5, 5, color.RGBA{250, 250, 1, 255}))
	addPrivateFolder(t, root, profile, "Private")
	return root, profile
}

func siteA() SiteSelection {
	return SiteSelection{
		IncludeDirs:  []string{"A"},
		ExcludeDirs:  []string{"A/sub"},
		ExcludeNotes: []string{"A/removed.md"},
	}
}

func extractSearchPages(t *testing.T, index string) []searchPage {
	t.Helper()
	pattern := regexp.MustCompile(`(?s)<template id="atlas-search-data">(.*?)</template>`)
	match := pattern.FindStringSubmatch(index)
	if len(match) != 2 {
		t.Fatal("search data template missing")
	}
	var pages []searchPage
	if err := json.Unmarshal([]byte(match[1]), &pages); err != nil {
		t.Fatalf("search data invalid: %v", err)
	}
	return pages
}

func readTree(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(filename string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, filename)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filename)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(relative)] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestSiteExportSelectionLinksPrivacyAndSearch(t *testing.T) {
	root, profile := siteFixture(t)
	renderer := newFakeRenderer()
	service := newTestService(t, root, profile, renderer, nil)
	parent := t.TempDir()
	destID := registerFolderDest(t, service, parent)
	start, err := service.BeginSiteExport(siteA(), destID)
	if err != nil {
		t.Fatalf("begin site: %v", err)
	}
	finished := awaitTask(t, service, start.ID)
	if finished.State != StateCompleted || finished.Err != nil || finished.Plan == nil {
		t.Fatalf("site prepare failed: %+v", finished)
	}
	plan := finished.Plan
	if !plan.CanConfirm || plan.State != PlanReady || len(plan.Issues) != 0 {
		t.Fatalf("unexpected site plan: %+v", plan)
	}
	documents := plan.Summary.Documents
	if len(documents) != 4 {
		t.Fatalf("unexpected selected documents: %+v", documents)
	}
	wantDocs := []string{"A/dup.md", "A/dupheads.md", "A/one.md", "A/пробел #1.md"}
	for index, want := range wantDocs {
		if documents[index].Path != want {
			t.Fatalf("document order/path %d = %q, want %q", index, documents[index].Path, want)
		}
	}
	assetKinds := map[string]int{}
	for _, asset := range plan.Summary.Assets {
		assetKinds[asset.Kind]++
		if strings.Contains(asset.Path, "unused") {
			t.Fatalf("unused asset included: %+v", asset)
		}
		if asset.Kind == "image" && len(asset.UsedBy) != 1 {
			t.Fatalf("shared image not deduplicated: %+v", asset)
		}
	}
	if assetKinds["image"] != 1 || assetKinds["mermaid"] != 1 {
		t.Fatalf("asset summary: %+v", plan.Summary.Assets)
	}
	exclusionCodes := map[string]int{}
	for _, exclusion := range plan.Summary.Exclusions {
		exclusionCodes[exclusion.Code]++
		if exclusion.Code == ExclusionPrivate && !strings.HasPrefix(exclusion.Target, "Private/") {
			t.Fatalf("private exclusion target: %+v", exclusion)
		}
	}
	for _, code := range []string{ExclusionNotSelected, ExclusionPrivate, ExclusionExternal, ExclusionMissing, ExclusionAmbiguous} {
		if exclusionCodes[code] == 0 {
			t.Fatalf("missing exclusion %s: %+v", code, plan.Summary.Exclusions)
		}
	}
	if plan.Destination == nil || plan.Destination.Path != filepath.Join(parent, "A") {
		t.Fatalf("destination: %+v", plan.Destination)
	}
	writeTask, err := service.Confirm(plan.ID)
	if err != nil {
		t.Fatalf("confirm site: %v", err)
	}
	done := awaitTask(t, service, writeTask.ID)
	if done.State != StateCompleted || done.Result == nil || done.Result.Path != filepath.Join(parent, "A") {
		t.Fatalf("site write: %+v", done)
	}
	files := readTree(t, filepath.Join(parent, "A"))
	if len(files) != 4+2+1 {
		names := make([]string, 0, len(files))
		for name := range files {
			names = append(names, name)
		}
		t.Fatalf("unexpected site file set: %v", names)
	}
	index := string(files["index.html"])
	if !strings.Contains(index, "<template id=\"atlas-search-data\">") || !strings.Contains(index, "site-search") ||
		!strings.Contains(index, `script-src 'sha256-`) || !strings.Contains(index, "Оглавление") {
		t.Fatal("index page missing TOC/search/CSP")
	}
	searchPages := extractSearchPages(t, index)
	if len(searchPages) != 4 {
		t.Fatalf("search pages count %d, want 4", len(searchPages))
	}
	pageBySource := map[string]sitePage{}
	for _, page := range searchPages {
		if !strings.HasPrefix(page.Path, "pages/p-") {
			t.Fatalf("search page path: %s", page.Path)
		}
		for _, section := range page.Sections {
			for _, forbidden := range []string{"ExcludedControlString", "UniquePrivateControlString", "SubControlString", "987654", "555", "777"} {
				if strings.Contains(section.Text, forbidden) {
					t.Fatalf("excluded text leaked into search data: %q", forbidden)
				}
			}
		}
	}
	_ = pageBySource
	// Map page files to their breadcrumb paths and check contents/links.
	pagesBySource := map[string]string{}
	for name, data := range files {
		if !strings.HasPrefix(name, "pages/") || !strings.HasSuffix(name, ".html") {
			continue
		}
		text := string(data)
		if !strings.Contains(text, `href="../index.html"`) || !strings.Contains(text, "К оглавлению") {
			t.Fatalf("page %s has no return link", name)
		}
		for _, source := range wantDocs {
			if strings.Contains(text, `<span class="page-path">`+source+`</span>`) {
				pagesBySource[source] = name
			}
		}
	}
	if len(pagesBySource) != len(wantDocs) {
		t.Fatalf("not all pages mapped: %+v", pagesBySource)
	}
	onePage := string(files[pagesBySource["A/one.md"]])
	for _, forbidden := range []string{"ExcludedControlString", "UniquePrivateControlString", "987654", "https://example.org", "example.org/path", "unused", "flowchart", "Private/secret"} {
		if strings.Contains(onePage, forbidden) {
			t.Fatalf("one page leaked %q", forbidden)
		}
	}
	if !strings.Contains(onePage, `width="200"`) || !strings.Contains(onePage, `width="180"`) ||
		!strings.Contains(onePage, "Общая подпись") || !strings.Contains(onePage, `src="../assets/a-`) {
		t.Fatal("site image width/caption/relative asset missing")
	}
	if strings.Count(onePage, `src="../assets/a-`) != 4 {
		t.Fatalf("expected shared image twice and both diagram usages, got %d", strings.Count(onePage, `src="../assets/a-`))
	}
	if !strings.Contains(onePage, `href="#`+escapeFragment("свой-раздел")+`"`) {
		t.Fatal("local section link not active")
	}
	spacePage := pagesBySource["A/пробел #1.md"]
	if !strings.Contains(onePage, `href="`+filepath.Base(spacePage)+`"`) {
		t.Fatal("encoded name link to selected page not active")
	}
	for _, plain := range []string{`plain-link">Цель</span>`, `plain-link">Цель</span>`, `plain-link">Ссылка недоступна</span>`, `plain-link">сайт</span>`} {
		if !strings.Contains(onePage, plain) {
			t.Fatalf("inactive links not rendered as text: missing %q", plain)
		}
	}
	if strings.Contains(onePage, `href="p-`) && strings.Contains(onePage, `>Цель</a>`) {
		t.Fatal("not-selected page link became active")
	}
	// Scan every output file for control strings and private/excluded names.
	for name, data := range files {
		text := string(data)
		for _, forbidden := range []string{"ExcludedControlString", "UniquePrivateControlString", "SubControlString", "987654", "555", "777", "unused-neighbor", "assets/unused", "Private/secret", "flowchart"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("output file %s leaked %q", name, forbidden)
			}
		}
		if strings.HasSuffix(name, ".png") && (len(data) == 0 || string(data[:8]) != "\x89PNG\r\n\x1a\n") {
			t.Fatalf("asset %s is not a PNG", name)
		}
	}
	// Root selection adds B pages and activates both sides of the cycle while
	// keeping ambiguous/excluded links inactive.
	rootSelection := SiteSelection{Root: true, ExcludeDirs: []string{"A/sub"}, ExcludeNotes: []string{"A/removed.md"}}
	startRoot, err := service.BeginSiteExport(rootSelection, destID)
	if err != nil {
		t.Fatalf("begin root site: %v", err)
	}
	rootFinished := awaitTask(t, service, startRoot.ID)
	if rootFinished.State != StateCompleted || rootFinished.Plan == nil {
		t.Fatalf("root site prepare: %+v", rootFinished)
	}
	rootPlan := rootFinished.Plan
	rootDocs := map[string]bool{}
	for _, doc := range rootPlan.Summary.Documents {
		rootDocs[doc.Path] = true
	}
	for _, want := range []string{"Root.md", "A/one.md", "B/target.md", "B/dup.md", "B/same.md"} {
		if !rootDocs[want] {
			t.Fatalf("root selection missed %s: %+v", want, rootPlan.Summary.Documents)
		}
	}
	for _, forbidden := range []string{"A/removed.md", "A/sub/note.md", "A/sub/same.md", "Private/secret.md"} {
		if rootDocs[forbidden] {
			t.Fatalf("excluded note %s listed: %+v", forbidden, rootPlan.Summary.Documents)
		}
	}
	hasPrivateExclusion := false
	for _, exclusion := range rootPlan.Summary.Exclusions {
		if exclusion.Code == ExclusionPrivate && strings.HasPrefix(exclusion.Target, "Private/") {
			hasPrivateExclusion = true
		}
	}
	if !hasPrivateExclusion {
		t.Fatalf("private exclusion missing in root plan: %+v", rootPlan.Summary.Exclusions)
	}
	// Non-empty ambiguous target is still ambiguous in root selection because
	// A/sub/same.md and B/same.md are both candidates; A/one's [[same]] stays text.
	rootTask, err := service.Confirm(rootPlan.ID)
	if err != nil {
		t.Fatalf("confirm root site: %v", err)
	}
	rootDone := awaitTask(t, service, rootTask.ID)
	if rootDone.State != StateCompleted || rootDone.Result == nil {
		t.Fatalf("root site write: %+v", rootDone)
	}
	rootFiles := readTree(t, rootDone.Result.Path)
	rootPages := map[string]string{}
	rootSearch := extractSearchPages(t, string(rootFiles["index.html"]))
	if len(rootSearch) != len(rootPlan.Summary.Documents) {
		t.Fatalf("root search pages count %d != %d", len(rootSearch), len(rootPlan.Summary.Documents))
	}
	for name, data := range rootFiles {
		if !strings.HasPrefix(name, "pages/") || !strings.HasSuffix(name, ".html") {
			continue
		}
		text := string(data)
		for _, source := range []string{"A/one.md", "B/target.md", "B/dup.md", "B/same.md"} {
			if strings.Contains(text, `<span class="page-path">`+source+`</span>`) {
				rootPages[source] = name
			}
		}
	}
	if len(rootPages) != 4 {
		t.Fatalf("root pages not mapped: %+v", rootPages)
	}
	oneRoot := string(rootFiles[rootPages["A/one.md"]])
	targetRoot := string(rootFiles[rootPages["B/target.md"]])
	oneBase := filepath.Base(rootPages["A/one.md"])
	targetBase := filepath.Base(rootPages["B/target.md"])
	if !strings.Contains(oneRoot, `href="`+targetBase+`"`) || !strings.Contains(oneRoot, `>Цель</a>`) {
		t.Fatal("selected cross-page link in A/one is not active")
	}
	if !strings.Contains(oneRoot, `href="`+targetBase+`#`+escapeFragment("раздел")+`"`) {
		t.Fatal("cross-page anchor link is not active")
	}
	if !strings.Contains(targetRoot, `href="`+oneBase+`"`) || !strings.Contains(targetRoot, `>Назад</a>`) {
		t.Fatal("cycle link back to A/one is not active")
	}
	if strings.Contains(oneRoot, `>Цель</a>`) && strings.Contains(oneRoot, `plain-link">Цель</span>`) {
		// Both active (root selection) and plain forms are distinct spans; the
		// active form is asserted above.
	}
	for name, data := range rootFiles {
		text := string(data)
		for _, forbidden := range []string{"ExcludedControlString", "UniquePrivateControlString", "987654", "555", "Private/secret", "flowchart"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("root output file %s leaked %q", name, forbidden)
			}
		}
	}
}

func TestSiteSelectionEmptyAndIncomplete(t *testing.T) {
	root, profile := siteFixture(t)
	renderer := newFakeRenderer()
	service := newTestService(t, root, profile, renderer, nil)
	destID := registerFolderDest(t, service, t.TempDir())
	start, err := service.BeginSiteExport(SiteSelection{IncludeDirs: []string{"A"}, ExcludeDirs: []string{"A"}}, destID)
	if err != nil {
		t.Fatal(err)
	}
	finished := awaitTask(t, service, start.ID)
	if finished.State != StateFailed || !errors.Is(finished.Err, ErrEmptySelection) {
		t.Fatalf("empty selection: %+v", finished)
	}
	startPrivate, err := service.BeginSiteExport(SiteSelection{IncludeNotes: []string{"Private/secret.md"}}, destID)
	if err != nil {
		t.Fatal(err)
	}
	privateFinished := awaitTask(t, service, startPrivate.ID)
	if privateFinished.State != StateFailed || !errors.Is(privateFinished.Err, ErrEmptySelection) {
		t.Fatalf("private-only selection: %+v", privateFinished)
	}

	blocked := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.ScanHook = func(relative string) error {
			if relative == "A/sub" {
				return errors.New("access denied")
			}
			return nil
		}
	})
	blockedDest := registerFolderDest(t, blocked, t.TempDir())
	startBlocked, err := blocked.BeginSiteExport(siteAWithoutSub(), blockedDest)
	if err != nil {
		t.Fatal(err)
	}
	blockedFinished := awaitTask(t, blocked, startBlocked.ID)
	if blockedFinished.State != StateFailed || !errors.Is(blockedFinished.Err, ErrScanIncomplete) {
		t.Fatalf("incomplete traversal not reported: %+v", blockedFinished)
	}
}

func siteAWithoutSub() SiteSelection {
	selection := siteA()
	selection.ExcludeDirs = nil
	return selection
}

func TestValidateSiteAddressesRejectsBrokenInternalPathsAndAnchors(t *testing.T) {
	files := map[string][]byte{
		"index.html":     []byte(`<a href="pages/p-1.html">ok</a><a href="pages/missing.html">bad</a>`),
		"pages/p-1.html": []byte(`<h2 id="раздел">Раздел</h2><a href="../index.html">up</a><a href="p-1.html#раздел">self</a><a href="p-1.html#other">bad</a><img src="../assets/a-1.png">`),
		"assets/a-1.png": []byte("png"),
	}
	if err := validateSiteAddresses(files); !errors.Is(err, ErrSiteIntegrity) {
		t.Fatalf("missing path/anchor accepted: %v", err)
	}
	files["pages/p-1.html"] = []byte(`<h2 id="раздел">Раздел</h2><a href="../index.html">up</a><a href="p-1.html#раздел">self</a><img src="../assets/a-1.png">`)
	files["index.html"] = []byte(`<a href="pages/p-1.html">ok</a><a href="https://example.org">bad</a>`)
	if err := validateSiteAddresses(files); !errors.Is(err, ErrSiteIntegrity) {
		t.Fatalf("active external address accepted: %v", err)
	}
	files["index.html"] = []byte(`<a href="pages/p-1.html">ok</a><a href="pages/p-1.html#%D1%80%D0%B0%D0%B7%D0%B4%D0%B5%D0%BB">anchor</a>`)
	if err := validateSiteAddresses(files); err != nil {
		t.Fatalf("valid site addresses rejected: %v", err)
	}
}

func TestSiteAliasLinksAndIncludeNotesSelection(t *testing.T) {
	root, profile := t.TempDir(), t.TempDir()
	writeFile(t, root, "B/target.md", "---\naliases: [Псевдоним]\n---\n# Цель\n\nТекст цели.\n")
	writeFile(t, root, "A/alias.md", "# Источник\n\n[[Псевдоним|По псевдониму]] и [[B/target#Нет|Без раздела]] и [[nope|Битая]].\n")
	writeFile(t, root, "Root.md", "# Корень\n")
	service := newTestService(t, root, profile, newFakeRenderer(), nil)
	parent := t.TempDir()
	destID := registerFolderDest(t, service, parent)
	start, err := service.BeginSiteExport(SiteSelection{IncludeNotes: []string{"Root.md", "A/alias.md", "B/target.md"}}, destID)
	if err != nil {
		t.Fatal(err)
	}
	finished := awaitTask(t, service, start.ID)
	if finished.State != StateCompleted || finished.Plan == nil || !finished.Plan.CanConfirm {
		t.Fatalf("alias site prepare: %+v", finished)
	}
	if len(finished.Plan.Summary.Documents) != 3 {
		t.Fatalf("include notes selection documents: %+v", finished.Plan.Summary.Documents)
	}
	exclusions := map[string]int{}
	for _, exclusion := range finished.Plan.Summary.Exclusions {
		exclusions[exclusion.Code]++
	}
	if exclusions[ExclusionBrokenLink] < 1 || exclusions[ExclusionMissing] < 1 {
		t.Fatalf("broken link exclusions missing: %+v", finished.Plan.Summary.Exclusions)
	}
	confirm, err := service.Confirm(finished.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitTask(t, service, confirm.ID)
	if done.State != StateCompleted || done.Result == nil {
		t.Fatalf("alias site write: %+v", done)
	}
	files := readTree(t, done.Result.Path)
	var aliasPage, targetPage string
	for name, data := range files {
		if !strings.HasPrefix(name, "pages/") || !strings.HasSuffix(name, ".html") {
			continue
		}
		text := string(data)
		if strings.Contains(text, "По псевдониму") {
			aliasPage = name
		}
		if strings.Contains(text, `<span class="page-path">B/target.md</span>`) {
			targetPage = name
		}
	}
	if aliasPage == "" || targetPage == "" {
		t.Fatalf("alias or target page missing: alias=%q target=%q", aliasPage, targetPage)
	}
	aliasHTML := string(files[aliasPage])
	targetBase := filepath.Base(targetPage)
	if !strings.Contains(aliasHTML, `<a href="`+targetBase+`">По псевдониму</a>`) {
		t.Fatal("wiki alias link to published page is not active")
	}
	if !strings.Contains(aliasHTML, `<span class="plain-link">Без раздела</span>`) ||
		!strings.Contains(aliasHTML, `<span class="plain-link">Битая</span>`) {
		t.Fatal("missing anchor or missing target became active or lost its label")
	}
}

func TestSiteTraversalBeyondFirstPage(t *testing.T) {
	root, profile := t.TempDir(), t.TempDir()
	for index := 0; index < 205; index++ {
		name := "A/many/n-" + itoa(index) + ".md"
		writeFile(t, root, name, "# Страница "+itoa(index)+"\n\nТекст.\n")
	}
	service := newTestService(t, root, profile, newFakeRenderer(), nil)
	destID := registerFolderDest(t, service, t.TempDir())
	start, err := service.BeginSiteExport(SiteSelection{IncludeDirs: []string{"A/many"}}, destID)
	if err != nil {
		t.Fatal(err)
	}
	finished := awaitTask(t, service, start.ID)
	if finished.State != StateCompleted || finished.Plan == nil {
		t.Fatalf("large selection prepare: %+v", finished)
	}
	if len(finished.Plan.Summary.Documents) != 205 {
		t.Fatalf("traversal stopped early: %d documents", len(finished.Plan.Summary.Documents))
	}
	if finished.Plan.Destination == nil || finished.Plan.Destination.Name != "many" {
		t.Fatalf("site folder name: %+v", finished.Plan.Destination)
	}
}
