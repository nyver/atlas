package vault

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	documents "atlas/internal/document"
	"atlas/internal/platform"
	"github.com/google/uuid"
)

type ReplaceInput struct {
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`
}

type RenameTagInput struct {
	OldTag string `json:"oldTag"`
	NewTag string `json:"newTag"`
}

type RenameHeadingInput struct {
	Path        string `json:"path"`
	HeadingLine int    `json:"headingLine,omitempty"`
	OldHeading  string `json:"oldHeading,omitempty"`
	NewHeading  string `json:"newHeading"`
}

type PropertyInput struct {
	Paths    []string `json:"paths"`
	Property string   `json:"property"`
	Value    string   `json:"value,omitempty"`
	Remove   bool     `json:"remove,omitempty"`
}

type BrokenLinkFix struct {
	SourcePath string `json:"sourcePath"`
	Line       int    `json:"line"`
	Raw        string `json:"raw"`
	Wiki       bool   `json:"wiki,omitempty"`
	Relation   string `json:"relation,omitempty"`
	NewTarget  string `json:"newTarget"`
}

// RefactorRequest is the typed operation envelope used by the bridge.
type RefactorRequest struct {
	Operation   string          `json:"operation"`
	PlanID      string          `json:"planId,omitempty"`
	Pattern     string          `json:"pattern,omitempty"`
	Replacement string          `json:"replacement,omitempty"`
	OldTag      string          `json:"oldTag,omitempty"`
	NewTag      string          `json:"newTag,omitempty"`
	Path        string          `json:"path,omitempty"`
	HeadingLine int             `json:"headingLine,omitempty"`
	OldHeading  string          `json:"oldHeading,omitempty"`
	NewHeading  string          `json:"newHeading,omitempty"`
	Paths       []string        `json:"paths,omitempty"`
	Property    string          `json:"property,omitempty"`
	Value       string          `json:"value,omitempty"`
	Remove      bool            `json:"remove,omitempty"`
	Fixes       []BrokenLinkFix `json:"fixes,omitempty"`
	NodeID      string          `json:"nodeId,omitempty"`
	TargetDirID string          `json:"targetDirId,omitempty"`
	Name        string          `json:"name,omitempty"`
	Start       int             `json:"start,omitempty"`
	End         int             `json:"end,omitempty"`
	Sources     []MergeSource   `json:"sources,omitempty"`
}

func (w *Workspace) PreviewRefactor(ctx context.Context, request RefactorRequest) (*RefactorPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	assignID := func(plan *RefactorPlan, err error) (*RefactorPlan, error) {
		if plan != nil && request.PlanID != "" && validID(request.PlanID) {
			plan.ID = request.PlanID
		}
		return plan, err
	}
	switch request.Operation {
	case "replace":
		return assignID(w.PreviewReplace(ctx, ReplaceInput{Pattern: request.Pattern, Replacement: request.Replacement}))
	case "rename_tag":
		return assignID(w.PreviewRenameTag(ctx, RenameTagInput{OldTag: request.OldTag, NewTag: request.NewTag}))
	case "rename_heading":
		return assignID(w.PreviewRenameHeading(ctx, RenameHeadingInput{Path: request.Path, HeadingLine: request.HeadingLine,
			OldHeading: request.OldHeading, NewHeading: request.NewHeading}))
	case "set_property", "remove_property":
		return assignID(w.PreviewProperty(ctx, PropertyInput{Paths: request.Paths, Property: request.Property,
			Value: request.Value, Remove: request.Remove || request.Operation == "remove_property"}))
	case "fix_links":
		return assignID(w.PreviewFixBrokenLinks(ctx, request.Fixes))
	case "rename":
		return assignID(w.PreviewRenameLinks(ctx, RenameInput{NodeID: request.NodeID, Name: request.Name, OperationID: uuid.NewString()}))
	case "move":
		return assignID(w.PreviewMoveLinks(ctx, MoveInput{NodeID: request.NodeID, TargetDirID: request.TargetDirID, OperationID: uuid.NewString()}))
	case "extract":
		return assignID(w.PreviewExtract(ctx, ExtractInput{SourceNodeID: request.NodeID, SourcePath: request.Path,
			Start: request.Start, End: request.End, TargetDirID: request.TargetDirID, Name: request.Name}))
	case "merge":
		return assignID(w.PreviewMerge(ctx, MergeInput{Sources: request.Sources, TargetDirID: request.TargetDirID, Name: request.Name}))
	default:
		return nil, fmt.Errorf("%w: unknown operation", ErrRefactorPlan)
	}
}

func (w *Workspace) previewSourceFiles(node Node, sourceDir *platform.Directory, info platform.Info) ([]string, error) {
	if !info.Directory {
		if draftID, blocked := w.busyReason(node.Path); draftID != "" || blocked {
			return nil, ErrBusy
		}
		return []string{node.Path}, nil
	}
	stats := walkStats{counts: map[string]int{}}
	if err := w.walkNode(sourceDir, node, &stats); err != nil {
		return nil, err
	}
	if len(stats.busy) != 0 {
		return nil, ErrBusy
	}
	if stats.readOnly {
		return nil, ErrReadOnly
	}
	return stats.files, nil
}

// PreviewRenameLinks builds the engine plan for link rewriting before any disk
// change so the rename dialog can show a preview.
func (w *Workspace) PreviewRenameLinks(ctx context.Context, input RenameInput) (*RefactorPlan, error) {
	if !validName(input.Name) || !allowedName(input.Name) {
		return nil, ErrName
	}
	node, sourceDir, info, err := w.operationRoot(input.NodeID)
	if err != nil {
		return nil, err
	}
	defer sourceDir.Close()
	if info.ReadOnly || (!info.Directory && info.Links != 1) {
		return nil, ErrReadOnly
	}
	files, err := w.previewSourceFiles(node, sourceDir, info)
	if err != nil {
		return nil, err
	}
	newPath := path.Join(path.Dir(node.Path), input.Name)
	if strings.EqualFold(newPath, node.Path) {
		return nil, ErrTarget
	}
	if _, err := sourceDir.Stat(input.Name); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return nil, ErrTarget
		}
		return nil, err
	}
	pairs := movedPairs(node, newPath, files)
	return w.buildLinkRewritePlan(ctx, pairs, nil, uuid.NewString(), false), nil
}

func (w *Workspace) PreviewMoveLinks(ctx context.Context, input MoveInput) (*RefactorPlan, error) {
	node, sourceDir, info, err := w.operationRoot(input.NodeID)
	if err != nil {
		return nil, err
	}
	defer sourceDir.Close()
	if info.ReadOnly || (!info.Directory && info.Links != 1) {
		return nil, ErrReadOnly
	}
	files, err := w.previewSourceFiles(node, sourceDir, info)
	if err != nil {
		return nil, err
	}
	target, err := w.node(input.TargetDirID)
	if err != nil || target.Kind != "directory" {
		return nil, ErrStaleNode
	}
	if info.Directory && isSameOrUnder(target.Path, node.Path) {
		return nil, ErrTarget
	}
	newPath := path.Join(target.Path, path.Base(node.Path))
	if strings.EqualFold(newPath, node.Path) {
		return nil, ErrTarget
	}
	targetDir, err := w.directory(target.Path)
	if err != nil {
		return nil, err
	}
	defer targetDir.Close()
	if _, err := targetDir.Stat(path.Base(node.Path)); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return nil, ErrTarget
		}
		return nil, err
	}
	pairs := movedPairs(node, newPath, files)
	return w.buildLinkRewritePlan(ctx, pairs, nil, uuid.NewString(), false), nil
}

func (w *Workspace) PreviewReplace(ctx context.Context, input ReplaceInput) (*RefactorPlan, error) {
	expression, err := regexp.Compile(input.Pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPattern, err)
	}
	candidates := []refactorCandidate{}
	paths, err := w.replaceCandidates(ctx, input.Pattern)
	if err != nil {
		return nil, err
	}
	for _, relative := range paths {
		candidates = append(candidates, refactorCandidate{path: relative})
	}
	replan := func(relative string, raw []byte, doc Document) ([]RefactorEdit, error) {
		if documents.Kind(relative) != "md" {
			return nil, ErrUnsupported
		}
		matches := expression.FindAllStringSubmatchIndex(doc.Text, -1)
		if len(matches) == 0 {
			return nil, nil
		}
		edits := make([]RefactorEdit, 0, len(matches))
		for _, match := range matches {
			start, end := match[0], match[1]
			if start == end {
				continue
			}
			expanded := expression.ExpandString(nil, input.Replacement, doc.Text, match)
			old := doc.Text[start:end]
			if string(expanded) == old {
				continue
			}
			edits = append(edits, RefactorEdit{Start: start, End: end, Old: old, New: string(expanded)})
		}
		return edits, nil
	}
	return w.buildRefactorPlan("replace", candidates, replan), nil
}

func (w *Workspace) replaceCandidates(ctx context.Context, pattern string) ([]string, error) {
	if w.RefactorIndex != nil {
		paths, err := w.RefactorIndex.TextCandidates(ctx, pattern)
		if err == nil {
			return paths, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return w.walkRefactorMarkdown(ctx)
}

func (w *Workspace) walkRefactorMarkdown(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	source := w.IndexSource()
	dirs := []string{"."}
	paths := []string{}
	for len(dirs) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		relative := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		var entries []IndexEntry
		err := source.Enumerate(ctx, relative, func(string) {}, func(entry IndexEntry) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			entries = append(entries, entry)
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if relative == "." {
				return nil, err
			}
			continue
		}
		for _, entry := range entries {
			if entry.Directory {
				if entry.Err == nil {
					dirs = append(dirs, entry.Path)
				}
				continue
			}
			if entry.Err == nil && documents.Kind(entry.Path) == "md" {
				paths = append(paths, entry.Path)
			}
		}
	}
	return paths, nil
}

func (w *Workspace) PreviewRenameTag(ctx context.Context, input RenameTagInput) (*RefactorPlan, error) {
	oldKey := normalizeTagKey(input.OldTag)
	newValue := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(input.NewTag), "#"))
	newKey := normalizeTagKey(input.NewTag)
	if oldKey == "" || newKey == "" || !validTagValue(newValue) {
		return nil, ErrProperty
	}
	candidates := []refactorCandidate{}
	if w.RefactorIndex != nil {
		items, err := w.RefactorIndex.FilesWithTag(ctx, oldKey)
		if err == nil {
			for _, item := range items {
				candidates = append(candidates, refactorCandidate{path: item.Path, expected: item.Revision})
			}
		} else {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			paths, walkErr := w.walkRefactorMarkdown(ctx)
			if walkErr != nil {
				return nil, walkErr
			}
			for _, relative := range paths {
				candidates = append(candidates, refactorCandidate{path: relative})
			}
		}
	} else {
		paths, err := w.walkRefactorMarkdown(ctx)
		if err != nil {
			return nil, err
		}
		for _, relative := range paths {
			candidates = append(candidates, refactorCandidate{path: relative})
		}
	}
	replan := func(relative string, raw []byte, doc Document) ([]RefactorEdit, error) {
		if documents.Kind(relative) != "md" {
			return nil, ErrUnsupported
		}
		return renameTagEdits(doc.Text, input.OldTag, newValue)
	}
	return w.buildRefactorPlan("rename_tag", candidates, replan), nil
}

func validTagValue(value string) bool {
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n\x00") {
		return false
	}
	return true
}

func (w *Workspace) PreviewRenameHeading(ctx context.Context, input RenameHeadingInput) (*RefactorPlan, error) {
	relative := path.Clean(strings.ReplaceAll(strings.TrimSpace(input.Path), "\\", "/"))
	newTitle := strings.TrimSpace(input.NewHeading)
	if relative == "" || relative == "." || newTitle == "" || strings.ContainsAny(newTitle, "\r\n") {
		return nil, ErrName
	}
	read, reason := w.readRefactorFile(relative)
	if reason != "" {
		return &RefactorPlan{ID: newPlanID(), Operation: "rename_heading",
			Files:   []RefactorFile{{Path: relative, State: RefactorUnavailable, Reason: reason}},
			applied: make(map[string]appliedRefactorFile)}, nil
	}
	snapshot := documents.Parse(relative, "md", read.raw)
	heading, ok := selectHeading(snapshot.Headings, input.HeadingLine, input.OldHeading)
	if !ok {
		return nil, fmt.Errorf("%w: heading not found", ErrRefactorPlan)
	}
	oldTitle := heading.Title
	oldAnchor := documents.Anchor(oldTitle)
	if oldTitle == newTitle {
		return w.buildRefactorPlan("rename_heading", []refactorCandidate{{path: relative, expected: read.doc.Revision}}, func(string, []byte, Document) ([]RefactorEdit, error) {
			return nil, nil
		}), nil
	}
	anchorLinks := []AnchorLink{}
	if w.RefactorIndex != nil {
		items, err := w.RefactorIndex.AnchorLinks(ctx, relative)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		} else {
			for _, item := range items {
				if documents.Anchor(item.Anchor) == oldAnchor {
					anchorLinks = append(anchorLinks, item)
				}
			}
		}
	}
	if w.RefactorIndex == nil || len(anchorLinks) == 0 {
		// Fallback full scan also covers vaults without an index.
		scanned, err := w.scanAnchorLinks(ctx, relative, oldAnchor)
		if err != nil {
			return nil, err
		}
		if w.RefactorIndex == nil {
			anchorLinks = scanned
		} else {
			known := map[string]struct{}{}
			for _, item := range anchorLinks {
				known[strings.ToLower(item.SourcePath)+"\x00"+strings.ToLower(item.Raw)+fmt.Sprint(item.Line)] = struct{}{}
			}
			for _, item := range scanned {
				key := strings.ToLower(item.SourcePath) + "\x00" + strings.ToLower(item.Raw) + fmt.Sprint(item.Line)
				if _, ok := known[key]; !ok {
					anchorLinks = append(anchorLinks, item)
				}
			}
		}
	}
	candidates := []refactorCandidate{{path: relative, expected: read.doc.Revision}}
	seen := map[string]struct{}{strings.ToLower(relative): {}}
	for _, link := range anchorLinks {
		key := strings.ToLower(link.SourcePath)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		candidates = append(candidates, refactorCandidate{path: link.SourcePath, expected: link.Revision})
	}
	replan := func(source string, raw []byte, doc Document) ([]RefactorEdit, error) {
		if documents.Kind(source) != "md" {
			return nil, ErrUnsupported
		}
		oldLines := strings.Split(doc.Text, "\n")
		lines := append([]string(nil), oldLines...)
		changed := false
		if strings.EqualFold(source, relative) {
			snapshot := documents.Parse(source, "md", raw)
			if heading, ok := selectHeading(snapshot.Headings, heading.Line, oldTitle); ok && heading.Title == oldTitle {
				index := heading.Line - 1
				if index >= 0 && index < len(lines) {
					replaced, ok := replaceHeadingTitle(lines[index], oldTitle, newTitle)
					if ok && replaced != lines[index] {
						lines[index] = replaced
						changed = true
					}
				}
			}
		}
		snapshot := documents.Parse(source, "md", raw)
		for _, link := range snapshot.Links {
			if link.Relation == "property" {
				continue
			}
			newRaw, ok := replacementForAnchor(source, link, relative, oldAnchor, documents.Anchor(newTitle))
			if !ok || newRaw == link.Raw {
				continue
			}
			index := link.Line - 1
			if index < 0 || index >= len(lines) {
				continue
			}
			replaced, ok := replaceInLine(lines[index], link, newRaw)
			if !ok {
				return nil, ErrConflict
			}
			if replaced != lines[index] {
				lines[index] = replaced
				changed = true
			}
		}
		if !changed {
			return nil, nil
		}
		return changedLineEdits(doc.Text, oldLines, lines), nil
	}
	plan := w.buildRefactorPlan("rename_heading", candidates, replan)
	return plan, nil
}

func newPlanID() string {
	return uuid.NewString()
}

func selectHeading(headings []documents.Heading, line int, oldTitle string) (documents.Heading, bool) {
	if line > 0 {
		for _, heading := range headings {
			if heading.Line == line {
				return heading, true
			}
		}
	}
	trimmed := strings.TrimSpace(oldTitle)
	for _, heading := range headings {
		if trimmed != "" && heading.Title == trimmed {
			return heading, true
		}
	}
	if line == 0 && trimmed == "" && len(headings) > 0 {
		return headings[0], true
	}
	return documents.Heading{}, false
}

func replaceHeadingTitle(line, oldTitle, newTitle string) (string, bool) {
	if index := strings.Index(line, oldTitle); index >= 0 {
		return line[:index] + newTitle + line[index+len(oldTitle):], true
	}
	trimmed := strings.TrimLeft(line, " \t")
	level := 0
	for level < len(trimmed) && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level > 6 {
		return line, false
	}
	prefixLen := len(line) - len(trimmed) + level
	for prefixLen < len(line) && (line[prefixLen] == ' ' || line[prefixLen] == '\t') {
		prefixLen++
	}
	return line[:prefixLen] + newTitle, true
}

func (w *Workspace) scanAnchorLinks(ctx context.Context, target, oldAnchor string) ([]AnchorLink, error) {
	paths, err := w.walkRefactorMarkdown(ctx)
	if err != nil {
		return nil, err
	}
	items := []AnchorLink{}
	for _, relative := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		read, reason := w.readRefactorFile(relative)
		if reason != "" {
			continue
		}
		snapshot := documents.Parse(relative, "md", read.raw)
		for _, link := range snapshot.Links {
			if link.Relation == "property" {
				continue
			}
			_, ok := replacementForAnchor(relative, link, target, oldAnchor, oldAnchor)
			if !ok {
				continue
			}
			_, rawAnchor, _ := strings.Cut(link.Raw, "#")
			decoded, _ := url.PathUnescape(rawAnchor)
			items = append(items, AnchorLink{SourcePath: relative, Revision: read.doc.Revision, Raw: link.Raw,
				Anchor: decoded, Relation: link.Relation, Wiki: link.Wiki, Line: link.Line})
		}
	}
	return items, nil
}

func replacementForAnchor(source string, link documents.Link, target, oldAnchor, newAnchor string) (string, bool) {
	targetPart, rawAnchor, hasAnchor := strings.Cut(strings.TrimSpace(link.Raw), "#")
	if !hasAnchor || rawAnchor == "" {
		return "", false
	}
	if !linkPointsAt(source, targetPart, link.Wiki, target) {
		return "", false
	}
	decoded, err := url.PathUnescape(rawAnchor)
	if err != nil || documents.Anchor(decoded) != oldAnchor {
		return "", false
	}
	encoded := newAnchor
	if strings.Contains(rawAnchor, "%") {
		encoded = url.PathEscape(newAnchor)
	}
	return targetPart + "#" + encoded, true
}

func changedLineEdits(text string, oldLines, newLines []string) []RefactorEdit {
	spans := textLineSpans(text)
	edits := []RefactorEdit{}
	for index := 0; index < len(oldLines) && index < len(newLines) && index < len(spans); index++ {
		if oldLines[index] == newLines[index] {
			continue
		}
		span := spans[index]
		edits = append(edits, RefactorEdit{Start: span.start, End: span.end, Old: span.text, New: newLines[index]})
	}
	return edits
}

func (w *Workspace) PreviewProperty(ctx context.Context, input PropertyInput) (*RefactorPlan, error) {
	if !validPropertyName(input.Property) {
		return nil, ErrProperty
	}
	encoded := ""
	if !input.Remove {
		var err error
		encoded, err = encodeYAMLValue(input.Value)
		if err != nil {
			return nil, err
		}
	}
	candidates := make([]refactorCandidate, 0, len(input.Paths))
	for _, relative := range input.Paths {
		candidates = append(candidates, refactorCandidate{path: relative})
	}
	operation := "set_property"
	if input.Remove {
		operation = "remove_property"
	}
	replan := func(relative string, raw []byte, doc Document) ([]RefactorEdit, error) {
		if documents.Kind(relative) != "md" {
			return nil, ErrUnsupported
		}
		if input.Remove {
			return removePropertyEdit(doc.Text, input.Property, relative)
		}
		return setPropertyEdit(doc.Text, input.Property, encoded)
	}
	return w.buildRefactorPlan(operation, candidates, replan), nil
}

func (w *Workspace) PreviewFixBrokenLinks(ctx context.Context, fixes []BrokenLinkFix) (*RefactorPlan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bySource := map[string][]BrokenLinkFix{}
	order := []string{}
	seen := map[string]struct{}{}
	for _, fix := range fixes {
		relative := path.Clean(strings.ReplaceAll(strings.TrimSpace(fix.SourcePath), "\\", "/"))
		if relative == "" || relative == "." || fix.Line < 1 || strings.TrimSpace(fix.Raw) == "" {
			return nil, ErrLinkTarget
		}
		newTarget := strings.TrimSpace(fix.NewTarget)
		if newTarget == "" || strings.ContainsAny(newTarget, "\r\n\x00") ||
			(fix.Wiki && strings.ContainsAny(newTarget, "[]")) {
			return nil, ErrLinkTarget
		}
		if !fix.Wiki && strings.ContainsAny(newTarget, " ()") {
			newTarget = encodeMarkdownTarget(newTarget, newTarget)
		}
		fix.SourcePath = relative
		fix.NewTarget = newTarget
		key := strings.ToLower(relative)
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			order = append(order, relative)
		}
		bySource[key] = append(bySource[key], fix)
	}
	candidates := make([]refactorCandidate, 0, len(order))
	for _, relative := range order {
		candidates = append(candidates, refactorCandidate{path: relative})
	}
	replan := func(relative string, raw []byte, doc Document) ([]RefactorEdit, error) {
		if documents.Kind(relative) != "md" {
			return nil, ErrUnsupported
		}
		fixes := bySource[strings.ToLower(relative)]
		snapshot := documents.Parse(relative, "md", raw)
		oldLines := strings.Split(doc.Text, "\n")
		lines := append([]string(nil), oldLines...)
		used := make([]bool, len(snapshot.Links))
		changed := false
		for _, fix := range fixes {
			matched := -1
			for index, link := range snapshot.Links {
				if used[index] || link.Relation == "property" {
					continue
				}
				if link.Line != fix.Line || link.Raw != fix.Raw || link.Wiki != fix.Wiki {
					continue
				}
				matched = index
				break
			}
			if matched < 0 {
				continue
			}
			used[matched] = true
			link := snapshot.Links[matched]
			lineIndex := link.Line - 1
			if lineIndex < 0 || lineIndex >= len(lines) {
				continue
			}
			replaced, ok := replaceInLine(lines[lineIndex], link, fix.NewTarget)
			if !ok {
				return nil, ErrConflict
			}
			if replaced != lines[lineIndex] {
				lines[lineIndex] = replaced
				changed = true
			}
		}
		if !changed {
			return nil, nil
		}
		return changedLineEdits(doc.Text, oldLines, lines), nil
	}
	return w.buildRefactorPlan("fix_links", candidates, replan), nil
}

func (w *Workspace) ListBrokenLinks(ctx context.Context) ([]BrokenLink, error) {
	if w.RefactorIndex != nil {
		return w.RefactorIndex.BrokenLinks(ctx)
	}
	paths, err := w.walkRefactorMarkdown(ctx)
	if err != nil {
		return nil, err
	}
	items := []BrokenLink{}
	for _, relative := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		read, reason := w.readRefactorFile(relative)
		if reason != "" {
			continue
		}
		snapshot := documents.Parse(relative, "md", read.raw)
		for _, link := range snapshot.Links {
			if link.Relation == "property" {
				continue
			}
			targetPart, rawAnchor, _ := strings.Cut(strings.TrimSpace(link.Raw), "#")
			decodedTarget, err := url.PathUnescape(targetPart)
			if err != nil || decodedTarget == "" || strings.HasPrefix(decodedTarget, "/") {
				items = append(items, BrokenLink{SourcePath: relative, Revision: read.doc.Revision, Line: link.Line,
					Raw: link.Raw, Anchor: rawAnchor, Relation: link.Relation, Wiki: link.Wiki, State: "blocked"})
				continue
			}
			adjacent := path.Join(path.Dir(relative), decodedTarget)
			if _, err := w.lookup(adjacent); err != nil && path.Ext(decodedTarget) == "" {
				if _, mdErr := w.lookup(adjacent + ".md"); mdErr != nil {
					items = append(items, BrokenLink{SourcePath: relative, Revision: read.doc.Revision, Line: link.Line,
						Raw: link.Raw, Anchor: rawAnchor, Relation: link.Relation, Wiki: link.Wiki, State: "missing"})
					continue
				}
			} else if err != nil {
				items = append(items, BrokenLink{SourcePath: relative, Revision: read.doc.Revision, Line: link.Line,
					Raw: link.Raw, Anchor: rawAnchor, Relation: link.Relation, Wiki: link.Wiki, State: "missing"})
				continue
			}
			if rawAnchor == "" {
				continue
			}
			targetRead, reason := w.readRefactorFile(adjacent)
			if reason != "" && path.Ext(adjacent) == "" {
				targetRead, reason = w.readRefactorFile(adjacent + ".md")
			}
			if reason != "" {
				continue
			}
			targetSnapshot := documents.Parse(targetRead.doc.Path, "md", targetRead.raw)
			anchorKey := documents.Anchor(rawAnchor)
			found := false
			for _, heading := range targetSnapshot.Headings {
				if documents.Anchor(heading.Title) == anchorKey {
					found = true
					break
				}
			}
			if !found {
				items = append(items, BrokenLink{SourcePath: relative, Revision: read.doc.Revision, Line: link.Line,
					Raw: link.Raw, Anchor: rawAnchor, Relation: link.Relation, Wiki: link.Wiki, State: "missing_anchor"})
			}
		}
	}
	slices.SortStableFunc(items, func(a, b BrokenLink) int {
		if a.SourcePath != b.SourcePath {
			return strings.Compare(a.SourcePath, b.SourcePath)
		}
		return a.Line - b.Line
	})
	return items, nil
}

func (w *Workspace) ApplyRefactorRequest(ctx context.Context, request RefactorRequest, opts RefactorOptions) (RefactorReport, error) {
	plan, err := w.PreviewRefactor(ctx, request)
	if err != nil {
		return RefactorReport{}, err
	}
	if opts.Operation == "" {
		opts.Operation = request.Operation
		if request.Operation == "set_property" || request.Operation == "remove_property" {
			opts.Operation = request.Operation
		}
	}
	opts.Record = true
	return w.ApplyPlan(ctx, plan, opts)
}

func (w *Workspace) ReplaceText(ctx context.Context, input ReplaceInput) (RefactorReport, error) {
	plan, err := w.PreviewReplace(ctx, input)
	if err != nil {
		return RefactorReport{}, err
	}
	return w.ApplyPlan(ctx, plan, RefactorOptions{Operation: "replace", Record: true})
}

func (w *Workspace) RenameTag(ctx context.Context, input RenameTagInput) (RefactorReport, error) {
	plan, err := w.PreviewRenameTag(ctx, input)
	if err != nil {
		return RefactorReport{}, err
	}
	return w.ApplyPlan(ctx, plan, RefactorOptions{Operation: "rename_tag", Record: true})
}

func (w *Workspace) RenameHeading(ctx context.Context, input RenameHeadingInput) (RefactorReport, error) {
	plan, err := w.PreviewRenameHeading(ctx, input)
	if err != nil {
		return RefactorReport{}, err
	}
	return w.ApplyPlan(ctx, plan, RefactorOptions{Operation: "rename_heading", Record: true})
}

func (w *Workspace) SetProperty(ctx context.Context, input PropertyInput) (RefactorReport, error) {
	plan, err := w.PreviewProperty(ctx, input)
	if err != nil {
		return RefactorReport{}, err
	}
	operation := "set_property"
	if input.Remove {
		operation = "remove_property"
	}
	return w.ApplyPlan(ctx, plan, RefactorOptions{Operation: operation, Record: true})
}

func (w *Workspace) FixBrokenLinks(ctx context.Context, fixes []BrokenLinkFix) (RefactorReport, error) {
	plan, err := w.PreviewFixBrokenLinks(ctx, fixes)
	if err != nil {
		return RefactorReport{}, err
	}
	return w.ApplyPlan(ctx, plan, RefactorOptions{Operation: "fix_links", Record: true})
}
