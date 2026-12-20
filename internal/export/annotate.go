package exporter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"sort"
	"strings"

	"atlas/internal/document"
	"atlas/internal/platform"
	"atlas/internal/render"
	"atlas/internal/vault"
)

type builtAsset struct {
	Key    string
	Kind   string // image, svg, mermaid, plantuml
	Path   string
	Source string
	MIME   string
	Data   []byte
	Width  int
	Height int
	UsedBy map[string]bool
}

func (a *builtAsset) clone() *builtAsset {
	out := *a
	out.UsedBy = make(map[string]bool, len(a.UsedBy))
	for key, value := range a.UsedBy {
		out.UsedBy[key] = value
	}
	return &out
}

func (a *builtAsset) extension() string {
	switch a.MIME {
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ".png"
	}
}

type renderInline struct {
	Kind       string
	Text       string
	Children   []renderInline
	Active     bool
	TargetKind string // local, page
	TargetPath string
	AnchorID   string
	AssetKey   string
	Width      int
	Caption    string
	Alt        string
	Hint       string
	Line       int
}

type renderItem struct {
	Task   string
	Blocks []renderBlock
}

type renderBlock struct {
	Kind     string
	Level    int
	ID       string
	Text     string
	Language string
	Inlines  []renderInline
	Ordered  bool
	Start    int
	Items    []renderItem
	Children []renderBlock
	Align    []string
	Header   [][]renderInline
	Rows     [][][]renderInline
	AssetKey string
	Caption  string
	Alt      string
	Hint     string
}

func (b renderBlock) empty() bool {
	return b.Kind == "" && len(b.Inlines) == 0 && len(b.Items) == 0 && len(b.Children) == 0
}

type annotator struct {
	ctx        context.Context
	snap       *snapshot
	renderer   Renderer
	opts       Options
	mode       string // note or site
	selected   map[string]bool
	reuse      map[string]*builtAsset
	assets     map[string]*builtAsset
	exclusions []Exclusion
	issues     map[string]Issue
	docPath    string
	docTitle   string
	headingIDs map[int]string
	anchorKeys map[string]int
	resources  map[string]string // lower relative path -> content revision read during build
}

func newAnnotator(ctx context.Context, snap *snapshot, renderer Renderer, opts Options, mode string, reuse map[string]*builtAsset) *annotator {
	return &annotator{ctx: ctx, snap: snap, renderer: renderer, opts: opts, mode: mode, reuse: reuse,
		assets: map[string]*builtAsset{}, issues: map[string]Issue{}, resources: map[string]string{}}
}

func (a *annotator) readResource(relative string, maxBytes int64) ([]byte, string, error) {
	data, rev, err := a.snap.readFile(a.ctx, relative, maxBytes)
	if err == nil {
		a.resources[lowerPath(relative)] = rev
	}
	return data, rev, err
}

func (a *annotator) existingAsset(key string) *builtAsset {
	if asset := a.assets[key]; asset != nil {
		return asset
	}
	if a.reuse != nil {
		if old, ok := a.reuse[key]; ok && old != nil {
			cloned := old.clone()
			a.assets[key] = cloned
			return cloned
		}
	}
	return nil
}

func (a *annotator) useAsset(key string) *builtAsset {
	asset := a.existingAsset(key)
	if asset == nil {
		return nil
	}
	if a.docPath != "" {
		asset.UsedBy[lowerPath(a.docPath)] = true
	}
	return asset
}

func hashText(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func issueID(path string, line int, code, target string) string {
	return hashText(strings.ToLower(path) + "|" + itoa(line) + "|" + code + "|" + target)[:16]
}

func (a *annotator) addIssue(line int, code, message, target string) {
	id := issueID(a.docPath, line, code, target)
	if _, exists := a.issues[id]; exists {
		return
	}
	a.issues[id] = Issue{ID: id, Code: code, Message: message, Path: a.docPath, Line: line, Target: target,
		Retryable: true, Status: "pending"}
}

func (a *annotator) addExclusion(code, message string, line int, target string) {
	// Deduplicate identical occurrences while retaining multiple links to
	// different targets on the same line.
	for _, existing := range a.exclusions {
		if existing.Code == code && existing.Path == a.docPath && existing.Line == line && existing.Target == target {
			return
		}
	}
	a.exclusions = append(a.exclusions, Exclusion{Code: code, Message: message, Path: a.docPath, Line: line, Target: target})
}

func sanitizePNG(raw []byte) ([]byte, int, int, error) {
	picture, err := render.SanitizePNG(raw)
	if err != nil {
		return nil, 0, 0, err
	}
	return picture.PNG, picture.Width, picture.Height, nil
}

func externalLink(raw string) bool {
	value := strings.TrimSpace(raw)
	if value == "" {
		return false
	}
	if strings.HasPrefix(value, "//") || strings.HasPrefix(value, `\\`) {
		return true
	}
	if index := strings.IndexByte(value, ':'); index > 0 {
		scheme := value[:index]
		for i, r := range scheme {
			if i == 0 {
				if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
					return false
				}
			} else if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '+' || r == '-' || r == '.') {
				return false
			}
		}
		return true
	}
	return false
}

func isImageExt(relative string) bool {
	switch strings.ToLower(path.Ext(relative)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return true
	}
	return false
}

func isSourceExt(relative string) bool {
	switch strings.ToLower(path.Ext(relative)) {
	case ".mmd", ".mermaid", ".puml", ".plantuml":
		return true
	}
	return false
}

func diagramEngineForExt(relative string) string {
	switch strings.ToLower(path.Ext(relative)) {
	case ".mmd", ".mermaid":
		return "mermaid"
	case ".puml", ".plantuml":
		return "plantuml"
	}
	return ""
}

func rawTargetPath(raw string) string {
	value := strings.TrimSpace(raw)
	if index := strings.Index(value, "#"); index >= 0 {
		value = value[:index]
	}
	return value
}

func renderIssueMessage(err error) (string, string) {
	switch {
	case errors.Is(err, render.ErrTimeout):
		return "Не удалось подготовить иллюстрацию: истекло время ожидания.", IssueRenderFailed
	case errors.Is(err, render.ErrLimit):
		return "Не удалось подготовить иллюстрацию: превышен допустимый размер или лимит.", IssueLimit
	case errors.Is(err, render.ErrSyntax):
		return "Не удалось подготовить схему: проверьте её синтаксис.", IssueRenderFailed
	case errors.Is(err, render.ErrJava), errors.Is(err, render.ErrJAR), errors.Is(err, render.ErrGraphviz), errors.Is(err, render.ErrBundle):
		return "Локальный движок схем недоступен. Проверьте настройки рендереров и повторите.", IssueRenderFailed
	case errors.Is(err, render.ErrSVG):
		return "Не удалось безопасно преобразовать SVG в изображение.", IssueRenderFailed
	case errors.Is(err, render.ErrEngine):
		return "Локальный рендерер недоступен. Повторите подготовку.", IssueRenderFailed
	default:
		return "Не удалось подготовить иллюстрацию. Повторите попытку.", IssueRenderFailed
	}
}

func (a *annotator) loadRaster(candidate *vaultFile) (*builtAsset, error) {
	raw, _, err := a.readResource(candidate.Path, vault.MaxImage)
	if err != nil {
		return nil, err
	}
	validated, err := vault.RasterAsset(raw)
	if err != nil {
		return nil, err
	}
	return &builtAsset{Key: "raster:" + lowerPath(candidate.Path), Kind: "image", Path: candidate.Path,
		Source: candidate.Path, MIME: validated.MIME, Data: raw, Width: validated.Width, Height: validated.Height,
		UsedBy: map[string]bool{}}, nil
}

func (a *annotator) renderAsset(engine, source, key, kind, sourcePath, description string) (*builtAsset, error) {
	if existing := a.existingAsset(key); existing != nil {
		if a.docPath != "" {
			existing.UsedBy[lowerPath(a.docPath)] = true
		}
		return existing, nil
	}
	if err := a.ctx.Err(); err != nil {
		return nil, err
	}
	raw, width, height, err := a.renderer.Render(a.ctx, engine, source)
	if err != nil {
		if a.ctx.Err() != nil {
			return nil, a.ctx.Err()
		}
		return nil, err
	}
	clean, width2, height2, cleanErr := sanitizePNG(raw)
	if cleanErr != nil {
		return nil, cleanErr
	}
	if width <= 0 || height <= 0 {
		width, height = width2, height2
	}
	asset := &builtAsset{Key: key, Kind: kind, Path: sourcePath, Source: description, MIME: "image/png",
		Data: clean, Width: width, Height: height, UsedBy: map[string]bool{}}
	if a.docPath != "" {
		asset.UsedBy[lowerPath(a.docPath)] = true
	}
	a.assets[key] = asset
	return asset, nil
}

type targetOutcome struct {
	kind       string // external, blocked, missing, ambiguous, missing_anchor, resolved
	candidate  *vaultFile
	resolution Resolution
	parsed     vault.LocalLinkTarget
	raw        string
	wiki       bool
	self       bool
}

func (a *annotator) resolveTarget(docPath, raw string, wiki bool) targetOutcome {
	outcome := targetOutcome{raw: raw, wiki: wiki}
	if externalLink(raw) {
		outcome.kind = "external"
		return outcome
	}
	outcome.parsed = vault.ResolveLocalTarget(docPath, raw, wiki)
	if outcome.parsed.Blocked {
		outcome.kind = "blocked"
		return outcome
	}
	resolution := a.snap.Resolve(docPath, raw, wiki)
	outcome.resolution = resolution
	switch resolution.State {
	case "blocked":
		outcome.kind = "blocked"
	case "ambiguous":
		outcome.kind = "ambiguous"
	case "missing":
		outcome.kind = "missing"
	case "missing_anchor":
		outcome.kind = "missing_anchor"
	case "resolved":
		outcome.kind = "resolved"
		if len(resolution.Candidates) == 1 {
			candidate := a.snap.files[lowerPath(resolution.Candidates[0].Path)]
			outcome.candidate = candidate
			outcome.self = candidate != nil && lowerPath(candidate.Path) == lowerPath(docPath)
		} else {
			outcome.kind = "missing"
		}
	default:
		outcome.kind = "missing"
	}
	return outcome
}

func (a *annotator) candidateExclusion(candidate *vaultFile, line int, _ bool) (string, bool) {
	if candidate == nil {
		return ExclusionMissing, false
	}
	if candidate.Private || a.snap.priv.Covers(candidate.Path) {
		message := "Цель находится в приватной папке и исключена из экспорта."
		a.addExclusion(ExclusionPrivate, message, line, candidate.Path)
		return ExclusionPrivate, false
	}
	// Selection boundaries apply to published pages (notes). Image and diagram
	// dependencies may live outside the selected branch as long as they are
	// not private.
	if candidate.Kind == "note" && a.mode == "site" && !a.selected[lowerPath(candidate.Path)] {
		a.addExclusion(ExclusionNotSelected, "Цель не входит в выбранный состав сайта.", line, candidate.Path)
		return ExclusionNotSelected, false
	}
	return "", true
}

func (a *annotator) annotateImage(docPath string, inline document.SafeInline) renderInline {
	line := inline.Line
	wiki := inline.Kind == "wiki"
	embed := inline.Embed || inline.Kind == "image"
	caption := inline.Caption
	if wiki && caption == "" && !inline.AutoLabel && inline.Text != "" {
		caption = inline.Text
	}
	alt := inline.Text
	if alt == "" {
		alt = "Изображение"
	}
	if wiki && inline.AutoLabel {
		alt = "Изображение"
	}
	placeholder := func(hint string) renderInline {
		return renderInline{Kind: "placeholder", Hint: hint, Caption: caption, Line: line}
	}
	if !embed {
		return a.annotateLink(docPath, inline.Dest, inline.Wiki, false, inline.Text, inline.AutoLabel, nil, line)
	}
	if externalLink(inline.Dest) {
		a.addExclusion(ExclusionExternal, "Внешнее изображение не загружается в автономный материал.", line, inline.Dest)
		return placeholder("Изображение недоступно")
	}
	outcome := a.resolveTarget(docPath, inline.Dest, wiki)
	switch outcome.kind {
	case "blocked":
		a.addExclusion(ExclusionBlocked, "Адрес иллюстрации отклонён правилами безопасности.", line, inline.Dest)
		return placeholder("Изображение недоступно")
	case "ambiguous":
		a.addExclusion(ExclusionAmbiguous, "Ссылка на иллюстрацию неоднозначна: найдено несколько целей.", line, inline.Dest)
		return placeholder("Изображение недоступно")
	case "missing", "missing_anchor":
		ext := strings.ToLower(path.Ext(rawTargetPath(inline.Dest)))
		if wiki && !isImageExt(ext) && !isSourceExt(ext) {
			// An embedded note or unknown target remains a plain link, not a
			// failed illustration.
			return a.annotateResolvedLink(docPath, outcome, inline.Dest, true, inline.Text, inline.AutoLabel, nil, line, true)
		}
		if wiki && isSourceExt(ext) {
			a.addIssue(line, "missing_source", "Файл схемы не найден или недоступен.", inline.Dest)
			return placeholder("Схема недоступна")
		}
		a.addIssue(line, IssueMissingImage, "Файл изображения не найден или недоступен.", inline.Dest)
		return placeholder("Изображение недоступно")
	case "resolved":
		// handled below
	default:
		a.addExclusion(ExclusionBlocked, "Адрес иллюстрации отклонён правилами безопасности.", line, inline.Dest)
		return placeholder("Изображение недоступно")
	}
	candidate := outcome.candidate
	if candidate == nil {
		a.addIssue(line, IssueMissingImage, "Файл изображения не найден или недоступен.", inline.Dest)
		return placeholder("Изображение недоступно")
	}
	ext := strings.ToLower(path.Ext(candidate.Path))
	if wiki && candidate.Kind != "image" && !isSourceExt(candidate.Path) {
		// A note embed always remains a link to that note (or plain text when
		// the target is unavailable); it is never expanded as an image.
		return a.annotateResolvedLink(docPath, outcome, inline.Dest, true, inline.Text, inline.AutoLabel, nil, line, true)
	}
	if _, ok := a.candidateExclusion(candidate, line, true); !ok {
		if wiki && isSourceExt(candidate.Path) {
			return placeholder("Схема недоступна")
		}
		return placeholder("Изображение недоступно")
	}
	if wiki && isSourceExt(candidate.Path) {
		if !candidate.Readable {
			a.addIssue(line, IssueMissingImage, "Файл схемы недоступен для чтения.", candidate.Path)
			return placeholder("Схема недоступна")
		}
		raw, _, err := a.readResource(candidate.Path, render.MaxSource)
		if err != nil {
			if a.ctx.Err() != nil {
				return placeholder("Схема недоступна")
			}
			message, code := "Не удалось прочитать файл схемы: превышен допустимый размер или файл недоступен.", IssueRenderFailed
			if errors.Is(err, vault.ErrExceeded) || errors.Is(err, render.ErrLimit) {
				message, code = "Файл схемы превышает допустимый размер.", IssueLimit
			}
			a.addIssue(line, code, message, candidate.Path)
			return placeholder("Схема недоступна")
		}
		engine := diagramEngineForExt(candidate.Path)
		key := "diagram:" + engine + ":" + hashText(string(raw))
		if existing := a.existingAsset(key); existing != nil {
			a.useAsset(key)
			return renderInline{Kind: "image", AssetKey: key, Width: inline.Width, Caption: caption, Alt: alt, Hint: "Схема недоступна", Line: line}
		}
		asset, renderErr := a.renderAsset(engine, string(raw), key, engine, candidate.Path, candidate.Path)
		if renderErr != nil {
			if a.ctx.Err() != nil {
				return placeholder("Схема недоступна")
			}
			message, code := renderIssueMessage(renderErr)
			a.addIssue(line, code, message, candidate.Path)
			return placeholder("Схема недоступна")
		}
		_ = asset
		return renderInline{Kind: "image", AssetKey: key, Width: inline.Width, Caption: caption, Alt: alt, Hint: "Схема недоступна", Line: line}
	}
	if candidate.Kind != "image" || !isImageExt(candidate.Path) {
		if wiki && candidate.Kind == "note" {
			// An embedded note remains a link and is never expanded.
			return a.annotateResolvedLink(docPath, outcome, inline.Dest, true, inline.Text, inline.AutoLabel, nil, line, true)
		}
		a.addExclusion(ExclusionUnsupported, "Формат цели не поддерживается для встраивания.", line, candidate.Path)
		return placeholder("Изображение недоступно")
	}
	if ext == ".svg" {
		key := "svg:" + lowerPath(candidate.Path)
		if existing := a.existingAsset(key); existing != nil {
			a.useAsset(key)
			return renderInline{Kind: "image", AssetKey: key, Width: inline.Width, Caption: caption, Alt: alt, Hint: "Изображение недоступно", Line: line}
		}
		raw, _, err := a.readResource(candidate.Path, vault.MaxText)
		if err != nil {
			if a.ctx.Err() != nil {
				return placeholder("Изображение недоступно")
			}
			if errors.Is(err, vault.ErrExceeded) {
				a.addIssue(line, IssueLimit, "SVG превышает допустимый размер.", candidate.Path)
			} else {
				a.addIssue(line, IssueMissingImage, "Файл изображения не найден или недоступен.", candidate.Path)
			}
			return placeholder("Изображение недоступно")
		}
		asset, renderErr := a.renderAsset("svg", string(raw), key, "svg", candidate.Path, candidate.Path)
		if renderErr != nil {
			if a.ctx.Err() != nil {
				return placeholder("Изображение недоступно")
			}
			message, code := renderIssueMessage(renderErr)
			a.addIssue(line, code, message, candidate.Path)
			return placeholder("Изображение недоступно")
		}
		_ = asset
		return renderInline{Kind: "image", AssetKey: key, Width: inline.Width, Caption: caption, Alt: alt, Hint: "Изображение недоступно", Line: line}
	}
	// Raster formats: reuse an already prepared asset, otherwise read and
	// validate the actual file bytes through internal/vault.
	key := "raster:" + lowerPath(candidate.Path)
	if existing := a.existingAsset(key); existing != nil {
		a.useAsset(key)
		return renderInline{Kind: "image", AssetKey: key, Width: inline.Width, Caption: caption, Alt: alt, Hint: "Изображение недоступно", Line: line}
	}
	asset, err := a.loadRaster(candidate)
	if err != nil {
		if a.ctx.Err() != nil {
			return placeholder("Изображение недоступно")
		}
		switch {
		case errors.Is(err, vault.ErrExceeded):
			a.addIssue(line, IssueLimit, "Изображение превышает допустимый размер.", candidate.Path)
		case errors.Is(err, vault.ErrUnsupported):
			a.addIssue(line, IssueRenderFailed, "Файл изображения повреждён или имеет неподдерживаемый формат.", candidate.Path)
		case errors.Is(err, vault.ErrConflict), errors.Is(err, ErrPlanStale):
			a.addIssue(line, IssueMissingImage, "Файл изображения изменился во время подготовки. Повторите.", candidate.Path)
		default:
			a.addIssue(line, IssueMissingImage, "Файл изображения не найден или недоступен.", candidate.Path)
		}
		return placeholder("Изображение недоступно")
	}
	asset.UsedBy[lowerPath(docPath)] = true
	a.assets[key] = asset
	return renderInline{Kind: "image", AssetKey: key, Width: inline.Width, Caption: caption, Alt: alt, Hint: "Изображение недоступно", Line: line}
}

func (a *annotator) removeFailedAsset(key string) {
	if asset := a.assets[key]; asset != nil && len(asset.Data) == 0 {
		delete(a.assets, key)
	}
}

func (a *annotator) annotateLink(docPath, raw string, wiki, embed bool, label string, autoLabel bool, children []document.SafeInline, line int) renderInline {
	if len(children) > 0 {
		label = document.InlinePlainText(children)
		// Markdown links always have an explicitly authored label even when
		// it is empty; an empty label is replaced by the target below.
		autoLabel = label == ""
	}
	if externalLink(raw) {
		if a.mode == "site" {
			a.addExclusion(ExclusionExternal, "Внешняя ссылка остаётся текстом без активного адреса.", line, raw)
		}
		text := label
		if text == "" {
			text = raw
		}
		return renderInline{Kind: "link", Active: false, Text: text, Line: line}
	}
	outcome := a.resolveTarget(docPath, raw, wiki)
	return a.annotateResolvedLink(docPath, outcome, raw, wiki, label, autoLabel, children, line, embed)
}

func (a *annotator) annotateResolvedLink(docPath string, outcome targetOutcome, raw string, wiki bool, label string, autoLabel bool, _ []document.SafeInline, line int, embed bool) renderInline {
	neutral := "Ссылка недоступна"
	candidate := outcome.candidate
	self := outcome.self
	// Resolve the display label after privacy checks so automatic labels of
	// private, ambiguous or unpublished targets never leak their names.
	active := false
	targetKind := ""
	targetPath := ""
	anchorID := ""
	status := outcome.kind

	if outcome.kind == "blocked" {
		a.addExclusion(ExclusionBlocked, "Адрес ссылки отклонён правилами безопасности.", line, raw)
	} else if outcome.kind == "ambiguous" {
		a.addExclusion(ExclusionAmbiguous, "Ссылка неоднозначна: найдено несколько целей.", line, raw)
	} else if outcome.kind == "missing" {
		a.addExclusion(ExclusionMissing, "Цель ссылки не найдена.", line, raw)
	} else if outcome.kind == "missing_anchor" {
		a.addExclusion(ExclusionBrokenLink, "Раздел не найден в целевой заметке.", line, raw)
	} else if outcome.kind == "resolved" {
		if candidate == nil {
			status = "missing"
			a.addExclusion(ExclusionMissing, "Цель ссылки не найдена.", line, raw)
		} else if code, ok := a.candidateExclusion(candidate, line, false); !ok {
			status = code
		} else if candidate.Kind != "note" {
			if a.mode == "site" {
				status = ExclusionNotSelected
				a.addExclusion(ExclusionNotSelected, "Цель не является опубликованной страницей сайта.", line, candidate.Path)
			} else {
				status = "plain_other"
			}
		} else if self {
			if outcome.parsed.Anchor == "" {
				if a.mode == "site" {
					active, targetKind, targetPath = true, "page", candidate.Path
					status = "active"
				} else {
					status = "plain_other"
				}
			} else if outcome.resolution.State == "resolved" && len(outcome.resolution.Candidates) == 1 &&
				outcome.resolution.Candidates[0].AnchorID != "" {
				active = true
				targetKind, targetPath = "page", candidate.Path
				anchorID = outcome.resolution.Candidates[0].AnchorID
				status = "active"
			} else if outcome.resolution.State == "ambiguous" {
				status = ExclusionAmbiguous
				a.addExclusion(ExclusionAmbiguous, "Якорь неоднозначен: найдено несколько разделов.", line, raw)
			} else {
				status = ExclusionBrokenLink
				a.addExclusion(ExclusionBrokenLink, "Раздел не найден в целевой заметке.", line, raw)
			}
		} else {
			anchorOK := outcome.parsed.Anchor == ""
			if !anchorOK {
				if outcome.resolution.State == "resolved" && len(outcome.resolution.Candidates) == 1 &&
					outcome.resolution.Candidates[0].AnchorID != "" {
					anchorID = outcome.resolution.Candidates[0].AnchorID
					anchorOK = true
				} else if outcome.resolution.State == "ambiguous" {
					status = ExclusionAmbiguous
					a.addExclusion(ExclusionAmbiguous, "Якорь неоднозначен: найдено несколько разделов.", line, raw)
				} else {
					status = ExclusionBrokenLink
					a.addExclusion(ExclusionBrokenLink, "Раздел не найден в целевой заметке.", line, raw)
				}
			}
			if anchorOK {
				if a.mode == "site" {
					active, targetKind, targetPath = true, "page", candidate.Path
					status = "active"
				} else {
					status = "plain_other"
				}
			}
		}
	}

	// Choose the visible label.
	var text string
	if !autoLabel {
		text = label
	} else {
		switch {
		case status == "active" || status == "plain_other":
			if candidate != nil && candidate.Kind == "note" && candidate.Readable && !candidate.Private {
				text = candidate.Parsed.Title
				if text == "" {
					text = path.Base(candidate.Path)
				}
			}
			if text == "" {
				text = raw
			}
		case status == "missing":
			if embed {
				text = neutral
			} else if outcome.kind == "missing_anchor" || (outcome.parsed.RawTarget == "" && outcome.parsed.Anchor != "") {
				text = raw
			} else if strings.ContainsAny(raw, `/\`) && strings.HasPrefix(strings.TrimSpace(raw), "..") {
				text = neutral
			} else {
				text = raw
			}
		case status == ExclusionExternal:
			text = raw
		default:
			// Private, not selected, ambiguous, blocked, unsafe and broken
			// anchors use a neutral mark for automatic labels.
			text = neutral
		}
	}
	return renderInline{Kind: "link", Active: active, TargetKind: targetKind, TargetPath: targetPath, AnchorID: anchorID,
		Text: text, Line: line}
}

func (a *annotator) annotateInlines(inlines []document.SafeInline) []renderInline {
	result := make([]renderInline, 0, len(inlines))
	for _, inline := range inlines {
		line := inline.Line
		switch inline.Kind {
		case "text":
			result = append(result, renderInline{Kind: "text", Text: inline.Text, Line: line})
		case "softbreak":
			result = append(result, renderInline{Kind: "softbreak", Text: " ", Line: line})
		case "hardbreak":
			result = append(result, renderInline{Kind: "hardbreak", Line: line})
		case "code":
			result = append(result, renderInline{Kind: "code", Text: inline.Text, Line: line})
		case "emphasis", "strong", "delete":
			result = append(result, renderInline{Kind: inline.Kind, Children: a.annotateInlines(inline.Children), Line: line})
		case "link":
			result = append(result, a.annotateLink(a.docPath, inline.Dest, false, false, "", false, inline.Children, line))
		case "image":
			result = append(result, a.annotateImage(a.docPath, inline))
		case "wiki":
			if inline.Embed {
				// Embedded wiki targets may be images, diagrams or links to
				// notes. annotateImage dispatches non-image text targets to the
				// link path.
				result = append(result, a.annotateImage(a.docPath, inline))
			} else {
				result = append(result, a.annotateLink(a.docPath, inline.Dest, true, false, inline.Text, inline.AutoLabel, nil, line))
			}
		default:
			if inline.Text != "" {
				result = append(result, renderInline{Kind: "text", Text: inline.Text, Line: line})
			}
		}
	}
	return result
}

func (a *annotator) annotateDiagram(block document.SafeBlock) renderBlock {
	engine := block.Engine
	if engine != "mermaid" && engine != "plantuml" {
		engine = "mermaid"
	}
	label := "Mermaid"
	if engine == "plantuml" {
		label = "PlantUML"
	}
	key := "diagram:" + engine + ":" + hashText(block.Source)
	if existing := a.existingAsset(key); existing != nil {
		a.useAsset(key)
		return renderBlock{Kind: "figure", AssetKey: key, Alt: "Схема " + label, Hint: "Схема недоступна"}
	}
	if strings.TrimSpace(block.Source) == "" {
		a.addIssue(block.Line, IssueRenderFailed, "Не удалось подготовить схему: исходный код пуст.", label)
		return renderBlock{Kind: "figure", Hint: "Схема недоступна"}
	}
	_, renderErr := a.renderAsset(engine, block.Source, key, engine, "", label+" (встроенная схема)")
	if renderErr != nil {
		if a.ctx.Err() != nil {
			return renderBlock{Kind: "figure", Hint: "Схема недоступна"}
		}
		message, code := renderIssueMessage(renderErr)
		a.addIssue(block.Line, code, message, label)
		return renderBlock{Kind: "figure", Hint: "Схема недоступна"}
	}
	return renderBlock{Kind: "figure", AssetKey: key, Alt: "Схема " + label, Hint: "Схема недоступна"}
}

func (a *annotator) annotateBlocks(blocks []document.SafeBlock) []renderBlock {
	result := make([]renderBlock, 0, len(blocks))
	for _, block := range blocks {
		switch block.Kind {
		case "heading":
			result = append(result, renderBlock{Kind: "heading", Level: block.Level, ID: block.ID,
				Inlines: a.annotateInlines(block.Inlines)})
		case "paragraph":
			result = append(result, renderBlock{Kind: "paragraph", Inlines: a.annotateInlines(block.Inlines)})
		case "list":
			renderList := renderBlock{Kind: "list", Ordered: block.Ordered, Start: block.Start}
			for _, item := range block.Items {
				renderList.Items = append(renderList.Items, renderItem{Task: item.Task, Blocks: a.annotateBlocks(item.Blocks)})
			}
			result = append(result, renderList)
		case "blockquote":
			result = append(result, renderBlock{Kind: "blockquote", Children: a.annotateBlocks(block.Children)})
		case "code":
			result = append(result, renderBlock{Kind: "code", Language: safeLanguage(block.Language), Text: block.Text})
		case "table":
			renderTable := renderBlock{Kind: "table", Align: append([]string(nil), block.Align...)}
			for _, cell := range block.Header {
				renderTable.Header = append(renderTable.Header, a.annotateInlines(cell))
			}
			for _, row := range block.Rows {
				renderedRow := make([][]renderInline, 0, len(row))
				for _, cell := range row {
					renderedRow = append(renderedRow, a.annotateInlines(cell))
				}
				renderTable.Rows = append(renderTable.Rows, renderedRow)
			}
			result = append(result, renderTable)
		case "thematic":
			result = append(result, renderBlock{Kind: "thematic"})
		case "html":
			result = append(result, renderBlock{Kind: "html", Text: block.Text})
		case "diagram":
			result = append(result, a.annotateDiagram(block))
		default:
			if block.Text != "" {
				result = append(result, renderBlock{Kind: "paragraph", Inlines: []renderInline{{Kind: "text", Text: block.Text}}})
			}
		}
	}
	return result
}

func safeLanguage(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) > 32 {
		value = value[:32]
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '+' || r == '#' || r == '.' || r == '_' || r == '-') {
			return ""
		}
	}
	return value
}

type builtDocument struct {
	File    *vaultFile
	Title   string
	Blocks  []renderBlock
	Plain   string
	Raw     []byte
	Safe    document.SafeDocument
	Unsaved bool
}

func (a *annotator) annotateDocument(file *vaultFile, raw []byte, dirty bool) (*builtDocument, error) {
	safe := document.BuildSafeDocument(file.Path, raw)
	a.docPath = file.Path
	a.docTitle = safe.Title
	a.headingIDs = map[int]string{}
	a.anchorKeys = map[string]int{}
	for _, heading := range safe.Headings {
		a.headingIDs[heading.Line] = heading.ID
		a.anchorKeys[heading.Anchor]++
	}
	blocks := a.annotateBlocks(safe.Blocks)
	return &builtDocument{File: file, Title: safe.Title, Blocks: blocks, Plain: safe.PlainText(), Raw: raw, Safe: safe, Unsaved: dirty}, nil
}

func (a *annotator) sortedExclusions() []Exclusion {
	result := append([]Exclusion(nil), a.exclusions...)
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

func (a *annotator) sortedIssues() []Issue {
	result := make([]Issue, 0, len(a.issues))
	for _, issue := range a.issues {
		result = append(result, issue)
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Path != result[j].Path {
			return result[i].Path < result[j].Path
		}
		if result[i].Line != result[j].Line {
			return result[i].Line < result[j].Line
		}
		return result[i].ID < result[j].ID
	})
	return result
}

func (a *annotator) sortedAssets() []*builtAsset {
	result := make([]*builtAsset, 0, len(a.assets))
	for _, asset := range a.assets {
		if len(asset.Data) == 0 {
			continue
		}
		result = append(result, asset)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result
}

func (a *annotator) assetSummaries() []AssetSummary {
	result := []AssetSummary{}
	for _, asset := range a.sortedAssets() {
		usedBy := make([]string, 0, len(asset.UsedBy))
		for path := range asset.UsedBy {
			usedBy = append(usedBy, path)
		}
		sort.Strings(usedBy)
		// Restore the original document casing for author-facing summaries.
		for index, lower := range usedBy {
			if file := a.snap.files[lower]; file != nil {
				usedBy[index] = file.Path
			}
		}
		result = append(result, AssetSummary{Key: asset.Key, Kind: asset.Kind, Path: asset.Path, Source: asset.Source,
			Width: asset.Width, Height: asset.Height, UsedBy: usedBy})
	}
	return result
}

var _ = platform.ErrBoundary
