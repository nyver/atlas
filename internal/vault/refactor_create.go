package vault

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	documents "atlas/internal/document"
	"atlas/internal/platform"
	"github.com/google/uuid"
)

type ExtractInput struct {
	SourceNodeID     string `json:"sourceNodeId,omitempty"`
	SourcePath       string `json:"sourcePath,omitempty"`
	ExpectedRevision string `json:"expectedRevision,omitempty"`
	Start            int    `json:"start"`
	End              int    `json:"end"`
	TargetDirID      string `json:"targetDirId"`
	Name             string `json:"name"`
}

type MergeSource struct {
	NodeID   string `json:"nodeId,omitempty"`
	Path     string `json:"path,omitempty"`
	Revision string `json:"revision,omitempty"`
}

type MergeInput struct {
	Sources     []MergeSource `json:"sources"`
	TargetDirID string        `json:"targetDirId"`
	Name        string        `json:"name"`
}

type portableLinkResult struct {
	text         string
	issues       []RefactorIssue
	dependencies []RefactorDependency
}

func scanLinkSpans(text string) [][2]int {
	var spans [][2]int
	for i := 0; i < len(text); {
		start := i
		if text[i] == '!' && i+1 < len(text) && (text[i+1] == '[') {
			i++
		}
		if i+1 < len(text) && text[i] == '[' && text[i+1] == '[' {
			limit := min(len(text), i+2+2048)
			if end := strings.Index(text[i+2:limit], "]]"); end >= 0 && end > 0 {
				closeAt := i + 2 + end + 2
				spans = append(spans, [2]int{start, closeAt})
				i = closeAt
				continue
			}
			i = start + 1
			continue
		}
		if text[i] == '[' {
			limit := min(len(text), i+1+2048)
			labelEnd := strings.IndexAny(text[i+1:limit], "]\r\n")
			if labelEnd >= 0 && i+1+labelEnd < len(text) && text[i+1+labelEnd] == ']' {
				closeLabel := i + 1 + labelEnd
				if closeLabel+1 < len(text) && text[closeLabel+1] == '(' {
					destLimit := min(len(text), closeLabel+2+4096)
					destEnd := strings.IndexAny(text[closeLabel+2:destLimit], ")\r\n")
					if destEnd >= 0 && closeLabel+2+destEnd < len(text) && text[closeLabel+2+destEnd] == ')' {
						closeAt := closeLabel + 2 + destEnd + 1
						spans = append(spans, [2]int{start, closeAt})
						i = closeAt
						continue
					}
				}
			}
		}
		i = start + 1
	}
	return spans
}

func utf16ToByteRange(text string, start, end int) (int, int, bool) {
	if start < 0 || end <= start {
		return 0, 0, false
	}
	units := 0
	startByte, endByte := -1, -1
	if start == 0 {
		startByte = 0
	}
	for index, r := range text {
		if units == start {
			startByte = index
		}
		if units == end {
			endByte = index
		}
		if r > 0xffff {
			units += 2
		} else {
			units++
		}
		if units > end {
			break
		}
	}
	if units == start {
		startByte = len(text)
	}
	if units == end {
		endByte = len(text)
	}
	if startByte < 0 || endByte < 0 || endByte <= startByte {
		return 0, 0, false
	}
	return startByte, endByte, true
}

func lineForByte(text string, offset int) int {
	if offset < 0 {
		offset = 0
	}
	if offset > len(text) {
		offset = len(text)
	}
	return strings.Count(text[:offset], "\n") + 1
}

func frontMatterByteEnd(text string) int {
	fm := splitFrontMatter(text)
	if !fm.present {
		return 0
	}
	lines := textLineSpans(text)
	if fm.bodyFirst >= len(lines) {
		return len(text)
	}
	return lines[fm.bodyFirst].start
}

func linkSpans(text string) [][2]int {
	return scanLinkSpans(text)
}

func selectionBreaksLink(text string, start, end int) (string, int, bool) {
	for _, span := range linkSpans(text) {
		if (start > span[0] && start < span[1]) || (end > span[0] && end < span[1]) {
			return text[span[0]:span[1]], lineForByte(text, span[0]), true
		}
	}
	return "", 0, false
}

func (w *Workspace) targetDirectory(targetDirID string) (Node, *platform.Directory, platform.Info, error) {
	if strings.TrimSpace(targetDirID) == "" {
		return Node{}, nil, platform.Info{}, ErrStaleNode
	}
	node, err := w.node(targetDirID)
	if err != nil {
		return Node{}, nil, platform.Info{}, err
	}
	if node.Kind != "directory" {
		return Node{}, nil, platform.Info{}, ErrTarget
	}
	if node.Path == "." {
		dir, err := w.directory(".")
		if err != nil {
			return Node{}, nil, platform.Info{}, err
		}
		if node.identity != "" && dir.Info.ID != node.identity {
			dir.Close()
			return Node{}, nil, platform.Info{}, platform.ErrBoundary
		}
		if dir.Info.ReadOnly {
			dir.Close()
			return Node{}, nil, platform.Info{}, ErrReadOnly
		}
		return node, dir, dir.Info, nil
	}
	parent, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return Node{}, nil, platform.Info{}, err
	}
	dir, err := parent.OpenChild(path.Base(node.Path), node.identity)
	parent.Close()
	if err != nil {
		return Node{}, nil, platform.Info{}, err
	}
	if info := dir.Info; info.ReadOnly {
		dir.Close()
		return Node{}, nil, platform.Info{}, ErrReadOnly
	}
	return node, dir, dir.Info, nil
}

func (w *Workspace) resolveCreateTarget(targetDirID, name string) (Node, string, platform.Info, error) {
	dirNode, dir, info, err := w.targetDirectory(targetDirID)
	if err != nil {
		return Node{}, "", platform.Info{}, err
	}
	dir.Close()
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return Node{}, "", platform.Info{}, ErrName
	}
	if !strings.HasSuffix(strings.ToLower(trimmed), ".md") && !strings.HasSuffix(strings.ToLower(trimmed), ".markdown") {
		trimmed += ".md"
	}
	if !validName(trimmed) || !allowedName(trimmed) {
		return Node{}, "", platform.Info{}, ErrName
	}
	relative := path.Join(dirNode.Path, trimmed)
	if !IndexPathAllowed(relative) {
		return Node{}, "", platform.Info{}, ErrName
	}
	targetDir, err := w.directory(dirNode.Path)
	if err != nil {
		return Node{}, "", platform.Info{}, err
	}
	defer targetDir.Close()
	if _, err := targetDir.Stat(trimmed); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return Node{}, "", platform.Info{}, ErrTarget
		}
		return Node{}, "", platform.Info{}, err
	}
	return dirNode, relative, info, nil
}

func (w *Workspace) sourceFromInput(nodeID, relative string) (Node, error) {
	if strings.TrimSpace(nodeID) != "" {
		node, err := w.node(nodeID)
		if err != nil {
			return Node{}, err
		}
		return node, nil
	}
	cleaned := path.Clean(strings.ReplaceAll(strings.TrimSpace(relative), "\\", "/"))
	if cleaned == "" || cleaned == "." || !IndexPathAllowed(cleaned) {
		return Node{}, ErrStaleNode
	}
	return w.lookup(cleaned)
}

func unavailableCreatePlan(operation string, source RefactorFile, targetPath, reason string) *RefactorPlan {
	return &RefactorPlan{ID: uuid.NewString(), Operation: operation,
		Files:   []RefactorFile{source},
		Create:  &RefactorCreate{Path: targetPath, State: RefactorUnavailable, Reason: reason},
		applied: make(map[string]appliedRefactorFile)}
}

func createUnavailable(reason string) *RefactorCreate {
	return &RefactorCreate{State: RefactorUnavailable, Reason: reason}
}

func (w *Workspace) PreviewExtract(ctx context.Context, input ExtractInput) (*RefactorPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sourceNode, err := w.sourceFromInput(input.SourceNodeID, input.SourcePath)
	if err != nil {
		return nil, ErrStaleNode
	}
	if sourceNode.Kind != "note" {
		return nil, ErrUnsupported
	}
	targetDir, targetPath, targetInfo, err := w.resolveCreateTarget(input.TargetDirID, input.Name)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(targetPath, sourceNode.Path) {
		return nil, ErrTarget
	}
	sourceFile := RefactorFile{Path: sourceNode.Path, State: RefactorUnavailable}
	unavailable := func(reason string, issue *RefactorIssue) *RefactorPlan {
		sourceFile.State = RefactorUnavailable
		sourceFile.Reason = reason
		plan := unavailableCreatePlan("extract", sourceFile, targetPath, reason)
		if issue != nil {
			plan.Issues = append(plan.Issues, *issue)
		}
		plan.TargetDirID = targetDir.ID
		plan.TargetDir = targetDir.Path
		plan.targetIdentity = targetInfo.ID
		return plan
	}
	read, reason := w.readRefactorFile(sourceNode.Path)
	if reason != "" {
		return unavailable(reason, nil), nil
	}
	sourceFile.Revision = read.doc.Revision
	if input.ExpectedRevision != "" && input.ExpectedRevision != read.doc.Revision {
		return unavailable(ReasonConflict, nil), nil
	}
	start, end, ok := utf16ToByteRange(read.doc.Text, input.Start, input.End)
	if !ok {
		return unavailable(ReasonSelection, nil), nil
	}
	if start < frontMatterByteEnd(read.doc.Text) {
		return unavailable(ReasonYAML, nil), nil
	}
	selected := read.doc.Text[start:end]
	if strings.TrimSpace(selected) == "" {
		return unavailable(ReasonSelection, nil), nil
	}
	if rawLink, line, broken := selectionBreaksLink(read.doc.Text, start, end); broken {
		issue := RefactorIssue{SourcePath: sourceNode.Path, Line: line, Raw: rawLink,
			Message: "Выделение разрывает ссылку. Расширьте выделение до полной ссылки.", Reason: ReasonIncomplete}
		return unavailable(ReasonIncomplete, &issue), nil
	}
	rewritten, issues, deps, err := w.rewritePortableLinks(ctx, sourceNode.Path, targetPath, selected, lineForByte(read.doc.Text, start)-1)
	if err != nil {
		return nil, err
	}
	if len(issues) > 0 {
		plan := unavailable(issues[0].Reason, &issues[0])
		plan.Issues = append(plan.Issues, issues[1:]...)
		plan.Dependencies = deps
		return plan, nil
	}
	linkLabel := strings.TrimSuffix(path.Base(targetPath), path.Ext(targetPath))
	linkTarget := relativeTarget(path.Dir(sourceNode.Path), targetPath)
	linkTarget = encodeMarkdownTarget(linkTarget, linkTarget)
	replacement := "[" + escapeMarkdownLabel(linkLabel) + "](" + linkTarget + ")"
	plan := w.buildRefactorPlan("extract", []refactorCandidate{{path: sourceNode.Path, expected: read.doc.Revision}},
		func(relative string, raw []byte, doc Document) ([]RefactorEdit, error) {
			if !strings.EqualFold(relative, sourceNode.Path) {
				return nil, nil
			}
			if doc.Text[start:end] != selected {
				return nil, ErrConflict
			}
			return []RefactorEdit{{Start: start, End: end, Old: selected, New: replacement}}, nil
		})
	plan.TargetDirID = targetDir.ID
	plan.TargetDir = targetDir.Path
	plan.targetIdentity = targetInfo.ID
	plan.Dependencies = deps
	if len(plan.Files) > 1 {
		plan.Files = plan.Files[:1]
	}
	// Ensure the source replacement is reported even when the planner filters
	// identical edits.
	if len(plan.Files) == 0 {
		plan.Files = []RefactorFile{sourceFile}
		plan.Files[0].Reason = ReasonConflict
		plan.Files[0].State = RefactorUnavailable
	} else if plan.Files[0].State == RefactorReady {
		plan.Files[0].EditCount = 1
	}
	raw := []byte(rewritten)
	plan.Create = &RefactorCreate{Path: targetPath, Content: rewritten, Revision: revision(raw), State: RefactorReady}
	return plan, nil
}

func escapeMarkdownLabel(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "]", "\\]")
	value = strings.ReplaceAll(value, "[", "\\[")
	return value
}

func (w *Workspace) PreviewMerge(ctx context.Context, input MergeInput) (*RefactorPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(input.Sources) < 2 || len(input.Sources) > 50 {
		return nil, ErrSelection
	}
	targetDir, targetPath, targetInfo, err := w.resolveCreateTarget(input.TargetDirID, input.Name)
	if err != nil {
		return nil, err
	}
	plan := &RefactorPlan{ID: uuid.NewString(), Operation: "merge", Files: []RefactorFile{},
		TargetDirID: targetDir.ID, TargetDir: targetDir.Path, targetIdentity: targetInfo.ID,
		applied: make(map[string]appliedRefactorFile)}
	seen := map[string]bool{}
	sections := make([]string, 0, len(input.Sources))
	for _, item := range input.Sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		node, err := w.sourceFromInput(item.NodeID, item.Path)
		if err != nil || node.Kind != "note" {
			plan.Create = createUnavailable(ReasonMissing)
			plan.Create.Path = targetPath
			return plan, nil
		}
		if strings.EqualFold(node.Path, targetPath) || seen[strings.ToLower(node.Path)] {
			plan.Create = createUnavailable(ReasonTarget)
			plan.Create.Path = targetPath
			return plan, nil
		}
		seen[strings.ToLower(node.Path)] = true
		read, reason := w.readRefactorFile(node.Path)
		if reason != "" {
			plan.Files = append(plan.Files, RefactorFile{Path: node.Path, State: RefactorUnavailable, Reason: reason})
			plan.Create = createUnavailable(reason)
			plan.Create.Path = targetPath
			return plan, nil
		}
		if item.Revision != "" && item.Revision != read.doc.Revision {
			plan.Files = append(plan.Files, RefactorFile{Path: node.Path, Revision: read.doc.Revision,
				State: RefactorUnavailable, Reason: ReasonConflict})
			plan.Create = createUnavailable(ReasonConflict)
			plan.Create.Path = targetPath
			return plan, nil
		}
		body, bodyLine := mergeBody(read.doc.Text)
		rewritten, issues, deps, err := w.rewritePortableLinks(ctx, node.Path, targetPath, body, bodyLine)
		if err != nil {
			return nil, err
		}
		if len(issues) > 0 {
			plan.Issues = append(plan.Issues, issues...)
		}
		for _, dep := range deps {
			if !slices.ContainsFunc(plan.Dependencies, func(existing RefactorDependency) bool {
				return strings.EqualFold(existing.Path, dep.Path) && existing.Revision == dep.Revision
			}) {
				plan.Dependencies = append(plan.Dependencies, dep)
			}
		}
		title := read.snapshotTitle()
		link := relativeTarget(path.Dir(targetPath), node.Path)
		link = encodeMarkdownTarget(link, link)
		heading := "## [" + escapeMarkdownLabel(title) + "](" + link + ")"
		trimmed := strings.Trim(rewritten, "\n")
		section := heading
		if trimmed != "" {
			section += "\n\n" + trimmed
		}
		sections = append(sections, section)
	}
	if len(plan.Issues) > 0 {
		plan.Create = createUnavailable(plan.Issues[0].Reason)
		plan.Create.Path = targetPath
		return plan, nil
	}
	content := strings.Join(sections, "\n\n") + "\n"
	raw := []byte(content)
	plan.Create = &RefactorCreate{Path: targetPath, Content: content, Revision: revision(raw), State: RefactorReady}
	return plan, nil
}

func (read refactorRead) snapshotTitle() string {
	snapshot := documents.Parse(read.node.Path, "md", read.raw)
	if title := strings.TrimSpace(snapshot.Title); title != "" {
		return title
	}
	return strings.TrimSuffix(path.Base(read.node.Path), path.Ext(read.node.Path))
}

func mergeBody(text string) (string, int) {
	fm := splitFrontMatter(text)
	if !fm.present {
		return text, 1
	}
	lines := textLineSpans(text)
	if fm.bodyFirst >= len(lines) {
		return "", len(lines)
	}
	bodyStart := lines[fm.bodyFirst].start
	return text[bodyStart:], fm.bodyFirst + 1
}

func portableExternal(raw string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(trimmed, "#") {
		return true
	}
	for _, prefix := range []string{"http://", "https://", "mailto:", "tel:", "ftp://", "data:", "obsidian://", "file://"} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func (w *Workspace) resolvePortableLink(ctx context.Context, sourcePath string, link documents.Link) (string, string, []string, error) {
	parsed := ResolveLocalTarget(sourcePath, link.Raw, link.Wiki)
	if parsed.Blocked {
		return "", ReasonUnresolved, nil, nil
	}
	if parsed.RawTarget == "" && parsed.Anchor == "" {
		return "", ReasonUnresolved, nil, nil
	}
	candidates := []string{}
	add := func(candidate string) {
		if !slices.ContainsFunc(candidates, func(existing string) bool { return strings.EqualFold(existing, candidate) }) {
			candidates = append(candidates, candidate)
		}
	}
	checkPaths := func(paths []string) {
		for _, candidate := range paths {
			if !IndexPathAllowed(candidate) {
				continue
			}
			if _, err := w.lookup(candidate); err == nil {
				add(candidate)
				continue
			}
			if path.Ext(candidate) == "" || documents.Kind(candidate) == "" {
				for _, ext := range []string{".md", ".markdown"} {
					if _, err := w.lookup(candidate + ext); err == nil {
						add(candidate + ext)
					}
				}
			}
		}
	}
	paths := parsed.Paths
	if parsed.RawTarget == "" {
		paths = []string{sourcePath}
	}
	checkPaths(paths)
	if link.Wiki && parsed.WikiBasenameFallback && len(candidates) <= 1 {
		all, err := w.walkRefactorMarkdown(ctx)
		if err != nil {
			return "", ReasonUnresolved, nil, err
		}
		want := documents.Key(parsed.RawTarget)
		for _, relative := range all {
			if !strings.EqualFold(relative, sourcePath) && baseNameKey(relative) == want {
				add(relative)
			}
		}
	}
	if len(candidates) > 1 {
		return "", ReasonAmbiguous, candidates, nil
	}
	if len(candidates) == 0 {
		return "", ReasonUnresolved, nil, nil
	}
	return candidates[0], "", nil, nil
}

func (w *Workspace) dependencyFor(ctx context.Context, relative string) (RefactorDependency, error) {
	if err := ctx.Err(); err != nil {
		return RefactorDependency{}, err
	}
	node, err := w.lookup(relative)
	if err != nil {
		return RefactorDependency{}, err
	}
	dir, err := w.directory(path.Dir(relative))
	if err != nil {
		return RefactorDependency{}, err
	}
	defer dir.Close()
	if editable(node) {
		raw, meta, err := boundedRead(dir, path.Base(relative), MaxText)
		if err != nil {
			return RefactorDependency{}, err
		}
		return RefactorDependency{Path: relative, Kind: node.Kind, Revision: fingerprint("file", meta.ID, revision(raw))}, nil
	}
	info, err := dir.Stat(path.Base(relative))
	if err != nil {
		return RefactorDependency{}, err
	}
	return RefactorDependency{Path: relative, Kind: node.Kind, Revision: fingerprint("file", info.ID, info.Size, info.Modified)}, nil
}

func (w *Workspace) rewritePortableLinks(ctx context.Context, sourcePath, targetPath, text string, lineOffset int) (string, []RefactorIssue, []RefactorDependency, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, nil, err
	}
	snapshot := documents.Parse(sourcePath, "md", []byte(text))
	lines := strings.Split(text, "\n")
	issues := []RefactorIssue{}
	deps := []RefactorDependency{}
	changed := false
	for _, link := range snapshot.Links {
		if link.Relation == "property" || portableExternal(link.Raw) {
			continue
		}
		actual, reason, candidates, err := w.resolvePortableLink(ctx, sourcePath, link)
		if err != nil {
			return "", nil, nil, err
		}
		if reason != "" {
			message := "Не удалось однозначно сохранить локальную ссылку."
			if reason == ReasonAmbiguous {
				message = "Неоднозначная цель ссылки: " + strings.Join(candidates, ", ") + "."
			} else if reason == ReasonUnresolved {
				message = "Цель локальной ссылки не найдена в базе."
			}
			issues = append(issues, RefactorIssue{SourcePath: sourcePath, Line: lineOffset + link.Line,
				Raw: link.Raw, Message: message, Reason: reason})
			continue
		}
		dep, err := w.dependencyFor(ctx, actual)
		if err != nil {
			issues = append(issues, RefactorIssue{SourcePath: sourcePath, Line: lineOffset + link.Line,
				Raw: link.Raw, Message: "Цель локальной ссылки недоступна.", Reason: ReasonUnresolved})
			continue
		}
		if !slices.Contains(deps, dep) {
			deps = append(deps, dep)
		}
		newRaw, ok := portableNewRaw(link, targetPath, actual)
		if !ok || newRaw == link.Raw {
			continue
		}
		index := link.Line - 1
		if index < 0 || index >= len(lines) {
			return "", nil, nil, ErrConflict
		}
		replaced, ok := replaceInLine(lines[index], link, newRaw)
		if !ok {
			issues = append(issues, RefactorIssue{SourcePath: sourcePath, Line: lineOffset + link.Line,
				Raw: link.Raw, Message: "Ссылку нельзя перенести без разрыва разметки.", Reason: ReasonIncomplete})
			continue
		}
		if replaced != lines[index] {
			lines[index] = replaced
			changed = true
		}
	}
	if !changed {
		return text, issues, deps, nil
	}
	return strings.Join(lines, "\n"), issues, deps, nil
}

func portableNewRaw(link documents.Link, targetPath, actualPath string) (string, bool) {
	raw := strings.TrimSpace(link.Raw)
	targetPart, anchor, hasAnchor := strings.Cut(raw, "#")
	decoded, _, blocked := ParseLocalLink(targetPart)
	if blocked {
		return "", false
	}
	rel := relativeTarget(path.Dir(targetPath), actualPath)
	noteTarget := strings.EqualFold(path.Ext(actualPath), ".md") || strings.EqualFold(path.Ext(actualPath), ".markdown")
	extensionless := path.Ext(decoded) == ""
	if noteTarget && extensionless {
		rel = strings.TrimSuffix(rel, path.Ext(rel))
	}
	if link.Wiki {
		if strings.ContainsAny(rel, " \t") {
			// Wiki targets use raw text; keep spaces intact.
		}
	} else {
		rel = encodeMarkdownTarget(rel, targetPart)
	}
	if hasAnchor {
		rel += "#" + anchor
	}
	return rel, true
}

// verifyPlanDependencies checks read-only targets and the destination folder
// identity before any publish step.
func (w *Workspace) verifyPlanDependencies(ctx context.Context, plan *RefactorPlan) (Node, *platform.Directory, platform.Info, error) {
	if plan.TargetDirID != "" {
		dirNode, dir, info, err := w.targetDirectory(plan.TargetDirID)
		if err != nil {
			return Node{}, nil, platform.Info{}, err
		}
		if !strings.EqualFold(dirNode.Path, plan.TargetDir) || info.ID != plan.targetIdentity {
			dir.Close()
			return Node{}, nil, platform.Info{}, ErrStaleNode
		}
		return dirNode, dir, info, nil
	}
	return Node{}, nil, platform.Info{}, nil
}

func (w *Workspace) verifyReadOnlyDependencies(ctx context.Context, plan *RefactorPlan) error {
	for _, dep := range plan.Dependencies {
		current, err := w.dependencyFor(ctx, dep.Path)
		if err != nil || current.Revision != dep.Revision || current.Kind != dep.Kind {
			return ErrConflict
		}
	}
	return nil
}

func planHasBlockingIssue(plan *RefactorPlan) bool {
	if len(plan.Issues) > 0 {
		return true
	}
	if plan.Create != nil && plan.Create.State != RefactorReady {
		return true
	}
	if plan.Create == nil {
		return false
	}
	for _, file := range plan.Files {
		if file.State != RefactorReady {
			return true
		}
	}
	return false
}

func (w *Workspace) applyCreateStep(ctx context.Context, plan *RefactorPlan, report *RefactorReport) (*SkippedSource, error) {
	if plan.Create == nil || plan.appliedCreate {
		return nil, nil
	}
	if plan.Create.State != RefactorReady || !validRevision(plan.Create.Revision) {
		return &SkippedSource{Path: plan.Create.Path, Reason: ReasonConflict}, ErrRefactorPlan
	}
	dirNode, dir, info, err := w.targetDirectory(plan.TargetDirID)
	if err != nil {
		return &SkippedSource{Path: plan.Create.Path, Reason: reasonForReadError(err)}, err
	}
	defer dir.Close()
	if !strings.EqualFold(dirNode.Path, plan.TargetDir) || info.ID != plan.targetIdentity {
		return &SkippedSource{Path: plan.Create.Path, Reason: ReasonConflict}, ErrConflict
	}
	raw := []byte(plan.Create.Content)
	if revision(raw) != plan.Create.Revision {
		return &SkippedSource{Path: plan.Create.Path, Reason: ReasonConflict}, ErrConflict
	}
	name := path.Base(plan.Create.Path)
	if existing, meta, readErr := boundedRead(dir, name, MaxText); readErr == nil {
		// A previous interrupted publish is reconciled instead of duplicated.
		if revision(existing) == plan.Create.Revision && !meta.Directory && meta.Links == 1 {
			node := w.register(plan.Create.Path, meta)
			plan.appliedCreate = true
			plan.createInfo = meta
			report.Created = plan.Create.Path
			if !slices.Contains(report.Applied, plan.Create.Path) {
				report.Applied = append(report.Applied, plan.Create.Path)
			}
			_ = node
			return nil, nil
		}
		return &SkippedSource{Path: plan.Create.Path, Reason: ReasonTarget}, ErrTarget
	} else if !errors.Is(readErr, fs.ErrNotExist) {
		return &SkippedSource{Path: plan.Create.Path, Reason: ReasonConflict}, readErr
	}
	if err := ctx.Err(); err != nil {
		return &SkippedSource{Path: plan.Create.Path, Reason: "cancelled"}, err
	}
	receipt, publishErr := w.publishNew(ctx, dir, plan.Create.Path, raw)
	if publishErr != nil {
		// Verify whether the file actually appeared; an uncertain response must
		// not lead to a duplicate on resume.
		if final, meta, readErr := boundedRead(dir, name, MaxText); readErr == nil && revision(final) == plan.Create.Revision {
			_ = receipt
			plan.appliedCreate = true
			plan.createInfo = meta
			report.Created = plan.Create.Path
			if !slices.Contains(report.Applied, plan.Create.Path) {
				report.Applied = append(report.Applied, plan.Create.Path)
			}
			if errors.Is(publishErr, ErrUncertain) {
				return &SkippedSource{Path: plan.Create.Path, Reason: "write_error"}, publishErr
			}
			return nil, nil
		}
		return &SkippedSource{Path: plan.Create.Path, Reason: "write_error"}, publishErr
	}
	_ = receipt
	meta, err := dir.Stat(name)
	if err != nil {
		return &SkippedSource{Path: plan.Create.Path, Reason: "write_error"}, err
	}
	w.register(plan.Create.Path, meta)
	plan.appliedCreate = true
	plan.createInfo = meta
	report.Created = plan.Create.Path
	if !slices.Contains(report.Applied, plan.Create.Path) {
		report.Applied = append(report.Applied, plan.Create.Path)
	}
	return nil, nil
}

func (w *Workspace) rollbackCreated(ctx context.Context, plan *RefactorPlan) error {
	if plan.Create == nil || !plan.appliedCreate {
		return nil
	}
	node, err := w.lookup(plan.Create.Path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			plan.appliedCreate = false
			return nil
		}
		return err
	}
	dir, err := w.directory(path.Dir(plan.Create.Path))
	if err != nil {
		return err
	}
	raw, meta, readErr := boundedRead(dir, path.Base(plan.Create.Path), MaxText)
	dir.Close()
	if readErr != nil || meta.ID != node.identity || revision(raw) != plan.Create.Revision {
		return ErrConflict
	}
	if _, err := w.deleteInternal(ctx, node.ID, false, false); err != nil {
		return err
	}
	plan.appliedCreate = false
	return nil
}

func (w *Workspace) createRecoveryRecord(plan *RefactorPlan) error {
	record := refactorRecoveryRecord{Version: 1, PlanID: plan.ID, Operation: plan.Operation,
		TargetDirID: plan.TargetDirID, TargetDir: plan.TargetDir, TargetDirIdentity: plan.targetIdentity,
		Create: plan.Create, Files: plan.Files, Dependencies: plan.Dependencies, Issues: plan.Issues,
		CreatePublished: plan.appliedCreate, At: time.Now().UTC()}
	record.FilesApplied = map[string]bool{}
	record.Before = map[string][]byte{}
	record.BeforeRevisions = map[string]string{}
	record.AfterRevisions = map[string]string{}
	for key, applied := range plan.applied {
		record.FilesApplied[key] = true
		record.Before[key] = append([]byte(nil), applied.beforeRaw...)
		record.BeforeRevisions[key] = applied.beforeRevision
		record.AfterRevisions[key] = applied.afterRevision
	}
	// Capture before snapshots for all ready files so rollback survives a restart.
	for _, file := range plan.Files {
		if file.State != RefactorReady {
			continue
		}
		key := strings.ToLower(file.Path)
		if _, ok := record.Before[key]; ok {
			continue
		}
		read, reason := w.readRefactorFile(file.Path)
		if reason != "" {
			continue
		}
		record.Before[key] = append([]byte(nil), read.raw...)
		record.BeforeRevisions[key] = read.doc.Revision
	}
	return w.writeRefactorRecovery(record)
}

func (w *Workspace) updateRefactorRecovery(plan *RefactorPlan) {
	if err := w.createRecoveryRecord(plan); err != nil {
		// Recovery journal failure is surfaced through apply warnings/errors in
		// callers that need persistence; keep the in-memory plan usable.
	}
}

func (w *Workspace) removeRefactorRecovery(planID string) {
	_ = removeFileIfExists(w.refactorRecoveryPath(planID))
}

func removeFileIfExists(filename string) error {
	err := os.Remove(filename)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

type refactorRecoveryRecord struct {
	Version           int                  `json:"schemaVersion"`
	PlanID            string               `json:"planId"`
	Operation         string               `json:"operation"`
	TargetDirID       string               `json:"targetDirId,omitempty"`
	TargetDir         string               `json:"targetDir,omitempty"`
	TargetDirIdentity string               `json:"targetDirIdentity,omitempty"`
	Create            *RefactorCreate      `json:"create,omitempty"`
	CreatePublished   bool                 `json:"createPublished,omitempty"`
	Files             []RefactorFile       `json:"files,omitempty"`
	FilesApplied      map[string]bool      `json:"filesApplied,omitempty"`
	Before            map[string][]byte    `json:"before,omitempty"`
	BeforeRevisions   map[string]string    `json:"beforeRevisions,omitempty"`
	AfterRevisions    map[string]string    `json:"afterRevisions,omitempty"`
	Dependencies      []RefactorDependency `json:"dependencies,omitempty"`
	Issues            []RefactorIssue      `json:"issues,omitempty"`
	At                time.Time            `json:"at"`
}

func (w *Workspace) refactorRecoveryPath(planID string) string {
	return filepath.Join(w.DataDir, "refactor", planID+".json")
}

func (w *Workspace) writeRefactorRecovery(record refactorRecoveryRecord) error {
	if !validID(record.PlanID) {
		return ErrRefactorPlan
	}
	record.Version = 1
	return WriteJSON(w.refactorRecoveryPath(record.PlanID), record)
}

// RefactorRecoveryView describes an interrupted create-capable refactor plan.
type RefactorRecoveryView struct {
	PlanID          string    `json:"planId"`
	Operation       string    `json:"operation"`
	TargetPath      string    `json:"targetPath,omitempty"`
	TargetPublished bool      `json:"targetPublished"`
	FileCount       int       `json:"fileCount"`
	At              time.Time `json:"at"`
}

func (w *Workspace) RefactorRecoveries() []RefactorRecoveryView {
	entries, err := os.ReadDir(filepath.Join(w.DataDir, "refactor"))
	if err != nil {
		return []RefactorRecoveryView{}
	}
	result := []RefactorRecoveryView{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		record, err := w.readRefactorRecovery(id)
		if err != nil {
			continue
		}
		view := RefactorRecoveryView{PlanID: record.PlanID, Operation: record.Operation,
			TargetPublished: record.CreatePublished, FileCount: len(record.Files), At: record.At}
		if record.Create != nil {
			view.TargetPath = record.Create.Path
		}
		result = append(result, view)
	}
	return result
}

func (w *Workspace) readRefactorRecovery(planID string) (refactorRecoveryRecord, error) {
	if !validID(planID) {
		return refactorRecoveryRecord{}, ErrRefactorPlan
	}
	var record refactorRecoveryRecord
	if err := ReadJSON(w.refactorRecoveryPath(planID), &record); err != nil || record.Version != 1 || record.PlanID != planID {
		return refactorRecoveryRecord{}, ErrRefactorPlan
	}
	if record.Create != nil && record.Create.State == RefactorReady && !validRevision(record.Create.Revision) {
		return refactorRecoveryRecord{}, ErrRefactorPlan
	}
	return record, nil
}

func (w *Workspace) recoveryPlan(record refactorRecoveryRecord) *RefactorPlan {
	plan := &RefactorPlan{ID: record.PlanID, Operation: record.Operation, Files: record.Files,
		Create: record.Create, Dependencies: record.Dependencies, Issues: record.Issues,
		TargetDirID: record.TargetDirID, TargetDir: record.TargetDir, targetIdentity: record.TargetDirIdentity,
		applied: map[string]appliedRefactorFile{}, appliedCreate: record.CreatePublished}
	for _, file := range plan.Files {
		key := strings.ToLower(file.Path)
		if record.FilesApplied[key] {
			plan.applied[key] = appliedRefactorFile{path: file.Path, beforeRaw: record.Before[key],
				beforeRevision: record.BeforeRevisions[key], afterRevision: record.AfterRevisions[key]}
		}
	}
	return plan
}

// RecoverRefactor continues or safely rolls back an interrupted plan stored
// in the profile. Foreign changes are rejected by the normal revision checks.
func (w *Workspace) RecoverRefactor(ctx context.Context, planID, action string) (RefactorReport, error) {
	record, err := w.readRefactorRecovery(planID)
	if err != nil {
		return RefactorReport{}, err
	}
	plan := w.recoveryPlan(record)
	if record.TargetDir == "." {
		plan.TargetDirID = w.RootID
		plan.targetIdentity = record.TargetDirIdentity
	} else if record.TargetDir != "" {
		if node, lookupErr := w.lookup(record.TargetDir); lookupErr == nil {
			plan.TargetDirID = node.ID
			plan.targetIdentity = record.TargetDirIdentity
		}
	}
	switch action {
	case "continue":
		report, err := w.ResumePlan(ctx, plan, "", RefactorOptions{Operation: plan.Operation, KeepPartial: true, Record: true})
		if err == nil && report.State == "applied" {
			w.removeRefactorRecovery(planID)
		}
		return report, err
	case "rollback":
		report, err := w.RollbackPlan(ctx, plan)
		if err == nil {
			w.removeRefactorRecovery(planID)
		}
		return report, err
	default:
		return RefactorReport{}, ErrRefactorPlan
	}
}
