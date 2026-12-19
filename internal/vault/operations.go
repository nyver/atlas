package vault

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	documents "atlas/internal/document"
	"atlas/internal/platform"
	"github.com/google/uuid"
)

var (
	ErrBusy        = errors.New("node busy")
	ErrTarget      = errors.New("target conflict")
	ErrTargetLimit = fmt.Errorf("%w: target limit", ErrExceeded)
)

const (
	deleteWalkLimit = 10000
)

type DeleteInput struct {
	NodeID      string `json:"nodeId"`
	OperationID string `json:"operationId"`
	Permanent   bool   `json:"permanent,omitempty"`
}

type BusyFile struct {
	Path    string `json:"path"`
	DraftID string `json:"draftId,omitempty"`
	Blocked bool   `json:"blocked,omitempty"`
}

type DeletePreview struct {
	NodeID string         `json:"nodeId"`
	Path   string         `json:"path"`
	Kind   string         `json:"kind"`
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
	Busy   []BusyFile     `json:"busy"`
}

type DeleteReport struct {
	Removed   []string `json:"removed"`
	Remaining []string `json:"remaining"`
}

type RenameInput struct {
	NodeID      string `json:"nodeId"`
	Name        string `json:"name"`
	OperationID string `json:"operationId"`
}

type MoveInput struct {
	NodeID      string `json:"nodeId"`
	TargetDirID string `json:"targetDirId"`
	OperationID string `json:"operationId"`
}

type SkippedSource struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type LinkReport struct {
	Updated []string        `json:"updated"`
	Skipped []SkippedSource `json:"skipped"`
}

type MoveResult struct {
	Node  Node       `json:"node"`
	Links LinkReport `json:"links"`
}

// IncomingLink describes one indexed backlink of a moved path.
type IncomingLink struct {
	SourcePath string `json:"sourcePath"`
	Revision   string `json:"revision"`
	Raw        string `json:"raw"`
	Wiki       bool   `json:"wiki"`
	Relation   string `json:"relation"`
	Line       int    `json:"line"`
	Ambiguous  bool   `json:"ambiguous,omitempty"`
}

type pathPair struct{ old, new string }

func (w *Workspace) busyReason(relative string) (string, bool) {
	blocked := w.blocked(relative)
	id := w.currentDraftID(relative)
	var draft Draft
	draftID := ""
	if err := ReadJSON(filepath.Join(w.DataDir, "drafts", id+".json"), &draft); err == nil && w.validDraft(draft, id) {
		draftID = id
	}
	return draftID, blocked
}

// operationRoot re-verifies the node identity against the pinned parent chain.
func (w *Workspace) operationRoot(nodeID string) (Node, *platform.Directory, platform.Info, error) {
	node, err := w.node(nodeID)
	if err != nil {
		return Node{}, nil, platform.Info{}, err
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return Node{}, nil, platform.Info{}, err
	}
	info, err := dir.Stat(path.Base(node.Path))
	if err != nil {
		dir.Close()
		return Node{}, nil, platform.Info{}, err
	}
	if info.ID != node.identity {
		dir.Close()
		return Node{}, nil, platform.Info{}, ErrStaleNode
	}
	return node, dir, info, nil
}

type walkStats struct {
	counts    map[string]int
	total     int
	paths     []string
	files     []string
	busy      []BusyFile
	readOnly  bool
	oversized bool
}

// walkNode walks the contents of a directory node from its pinned parent.
func (w *Workspace) walkNode(dir *platform.Directory, node Node, stats *walkStats) error {
	child, err := dir.OpenChild(path.Base(node.Path), node.identity)
	if err != nil {
		return err
	}
	defer child.Close()
	return w.walkTree(child, node.Path, stats)
}

func (w *Workspace) walkTree(dir *platform.Directory, rel string, stats *walkStats) error {
	entries, err := dir.Entries()
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if stats.total >= deleteWalkLimit {
			return ErrTargetLimit
		}
		info, err := dir.Stat(entry.Name())
		if err != nil {
			return err
		}
		child := path.Join(rel, entry.Name())
		stats.total++
		stats.paths = append(stats.paths, child)
		stats.counts[objectKind(child, info)]++
		if info.ReadOnly || (!info.Directory && info.Links != 1) {
			stats.readOnly = true
		}
		if !info.Directory {
			if info.Size > copyLimit(child) {
				stats.oversized = true
			}
			stats.files = append(stats.files, child)
			if draftID, blocked := w.busyReason(child); draftID != "" || blocked {
				stats.busy = append(stats.busy, BusyFile{Path: child, DraftID: draftID, Blocked: blocked})
			}
			continue
		}
		childDir, err := dir.OpenChild(entry.Name(), info.ID)
		if err != nil {
			return err
		}
		err = w.walkTree(childDir, child, stats)
		childDir.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *Workspace) DeletePreview(nodeID string) (DeletePreview, error) {
	node, dir, info, err := w.operationRoot(nodeID)
	if err != nil {
		return DeletePreview{}, err
	}
	defer dir.Close()
	preview := DeletePreview{NodeID: node.ID, Path: node.Path, Kind: node.Kind, Counts: map[string]int{}, Busy: []BusyFile{}}
	if !info.Directory {
		if draftID, blocked := w.busyReason(node.Path); draftID != "" || blocked {
			return DeletePreview{}, ErrBusy
		}
		preview.Total = 1
		preview.Counts[node.Kind] = 1
		return preview, nil
	}
	stats := walkStats{counts: map[string]int{}}
	if err := w.walkNode(dir, node, &stats); err != nil {
		return DeletePreview{}, err
	}
	preview.Total = stats.total + 1
	preview.Counts = stats.counts
	preview.Counts["directory"]++
	preview.Busy = stats.busy
	return preview, nil
}

func (w *Workspace) Delete(ctx context.Context, input DeleteInput) (DeleteReport, error) {
	var report DeleteReport
	_, err := w.runOperation(input.OperationID, fingerprint(input.NodeID, input.Permanent), func() (Receipt, error) {
		r, err := w.deleteInternal(ctx, input.NodeID, input.Permanent, true)
		report = r
		return Receipt{FileID: input.NodeID}, err
	})
	if err != nil && len(report.Removed) == 0 && len(report.Remaining) == 0 {
		if node, nodeErr := w.node(input.NodeID); nodeErr == nil {
			report.Remaining, _ = w.remainder(node)
		}
	}
	return report, err
}

func (w *Workspace) deleteInternal(ctx context.Context, nodeID string, permanent, record bool) (DeleteReport, error) {
	node, dir, info, err := w.operationRoot(nodeID)
	if err != nil {
		return DeleteReport{}, err
	}
	defer dir.Close()
	if info.ReadOnly || (!info.Directory && info.Links != 1) {
		return DeleteReport{}, ErrReadOnly
	}
	paths := []string{node.Path}
	if info.Directory {
		stats := walkStats{counts: map[string]int{}}
		if err := w.walkNode(dir, node, &stats); err != nil {
			return DeleteReport{}, err
		}
		if len(stats.busy) != 0 {
			return DeleteReport{}, ErrBusy
		}
		if stats.readOnly {
			return DeleteReport{}, ErrReadOnly
		}
		paths = append(paths, stats.paths...)
	} else if draftID, blocked := w.busyReason(node.Path); draftID != "" || blocked {
		return DeleteReport{}, ErrBusy
	}
	if err := ctx.Err(); err != nil {
		return DeleteReport{}, err
	}
	if !permanent {
		deletedAt := time.Now()
		dir.Close()
		absolute := filepath.Join(w.RootPath, filepath.FromSlash(node.Path))
		if err := platform.SendToRecycleBin(absolute); err != nil {
			remaining, _ := w.remainder(node)
			return DeleteReport{Remaining: remaining}, errors.Join(ErrRecycle, err)
		}
		w.forgetSubtree(node)
		if record {
			entry := newJournalEntry("delete", path.Base(node.Path), node.Path, "", node.Kind)
			entry.deletedAt = deletedAt
			entry.identity = node.identity
			w.addJournal(entry)
		}
		return DeleteReport{Removed: paths}, nil
	}
	if info.Directory {
		err = dir.RemoveTree(ctx, path.Base(node.Path), node.identity)
	} else {
		err = dir.Remove(path.Base(node.Path))
	}
	if err != nil {
		remaining, _ := w.remainder(node)
		return DeleteReport{Remaining: remaining}, err
	}
	w.forgetSubtree(node)
	return DeleteReport{Removed: paths}, nil
}

// remainder lists what is still on disk after a partial removal.
func (w *Workspace) remainder(node Node) ([]string, error) {
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Stat(path.Base(node.Path))
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Directory {
		return []string{node.Path}, nil
	}
	stats := walkStats{counts: map[string]int{}}
	_ = w.walkNode(dir, node, &stats)
	return append([]string{node.Path}, stats.paths...), nil
}

func (w *Workspace) forgetSubtree(root Node) {
	for id, node := range w.nodes {
		if id != root.ID && !Overlaps(root.Path, node.Path) {
			continue
		}
		delete(w.nodes, id)
		key := strings.ToLower(node.Path)
		if w.byPath[key] == id {
			delete(w.byPath, key)
		}
		if textNode(node) {
			if len(w.retired) >= 1000 {
				clear(w.retired)
			}
			w.retired[id] = node.Path
		}
	}
}

func (w *Workspace) Rename(ctx context.Context, input RenameInput) (MoveResult, error) {
	if !validName(input.Name) || !allowedName(input.Name) {
		return MoveResult{}, ErrName
	}
	return w.moveNode(ctx, "rename", input.NodeID, input.OperationID, fingerprint(input.NodeID, input.Name),
		func(node Node, sourceDir *platform.Directory) (*platform.Directory, string, string, error) {
			return sourceDir, path.Dir(node.Path), input.Name, nil
		})
}

func (w *Workspace) Move(ctx context.Context, input MoveInput) (MoveResult, error) {
	return w.moveNode(ctx, "move", input.NodeID, input.OperationID, fingerprint(input.NodeID, input.TargetDirID),
		func(node Node, sourceDir *platform.Directory) (*platform.Directory, string, string, error) {
			target, err := w.node(input.TargetDirID)
			if err != nil || target.Kind != "directory" {
				return nil, "", "", ErrStaleNode
			}
			if node.Kind == "directory" && isSameOrUnder(target.Path, node.Path) {
				return nil, "", "", ErrTarget
			}
			targetDir, err := w.directory(target.Path)
			if err != nil {
				return nil, "", "", err
			}
			return targetDir, target.Path, path.Base(node.Path), nil
		})
}

func (w *Workspace) moveNode(ctx context.Context, kind, nodeID, operationID, fp string,
	target func(Node, *platform.Directory) (*platform.Directory, string, string, error)) (MoveResult, error) {
	return w.moveNodeWith(ctx, nodeID, operationID, fp, kind, true, nil, false, target)
}

func (w *Workspace) moveNodeWith(ctx context.Context, nodeID, operationID, fp, kind string, record bool,
	expected map[string]string, skipLinks bool,
	target func(Node, *platform.Directory) (*platform.Directory, string, string, error)) (MoveResult, error) {
	var result MoveResult
	receipt, err := w.runOperation(operationID, fp, func() (Receipt, error) {
		node, sourceDir, info, err := w.operationRoot(nodeID)
		if err != nil {
			return Receipt{}, err
		}
		defer sourceDir.Close()
		if info.ReadOnly || (!info.Directory && info.Links != 1) {
			return Receipt{}, ErrReadOnly
		}
		var files []string
		if info.Directory {
			stats := walkStats{counts: map[string]int{}}
			if err := w.walkNode(sourceDir, node, &stats); err != nil {
				return Receipt{}, err
			}
			if len(stats.busy) != 0 {
				return Receipt{}, ErrBusy
			}
			files = stats.files
		} else if draftID, blocked := w.busyReason(node.Path); draftID != "" || blocked {
			return Receipt{}, ErrBusy
		}
		targetDir, targetRel, newName, err := target(node, sourceDir)
		if err != nil {
			return Receipt{}, err
		}
		if targetDir != sourceDir {
			defer targetDir.Close()
		}
		newPath := path.Join(targetRel, newName)
		if strings.EqualFold(newPath, node.Path) {
			return Receipt{}, ErrTarget
		}
		if _, err := targetDir.Stat(newName); !errors.Is(err, fs.ErrNotExist) {
			if err == nil {
				return Receipt{}, ErrTarget
			}
			return Receipt{}, err
		}
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		if err := sourceDir.MoveTo(path.Base(node.Path), targetDir, newName); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return Receipt{}, ErrTarget
			}
			return Receipt{}, err
		}
		moved, err := targetDir.Stat(newName)
		if err != nil {
			return Receipt{}, ErrUncertain
		}
		w.rebaseSubtree(node, newPath)
		fresh := w.register(newPath, moved)
		pairs := movedPairs(node, newPath, files)
		linkOperationID := uuid.NewString()
		var linkSnapshots map[string]appliedRefactorFile
		if skipLinks {
			result.Links = LinkReport{Updated: []string{}, Skipped: []SkippedSource{}}
		} else {
			result.Links, linkSnapshots = w.rewriteLinksWith(ctx, pairs, expected, linkOperationID)
		}
		if record {
			entry := newJournalEntry(kind, path.Base(newPath), node.Path, newPath, node.Kind)
			entry.ID = linkOperationID
			entry.OperationID = linkOperationID
			entry.identity = moved.ID
			entry.expected = w.captureLinkSources(result.Links.Updated, pairs)
			entry.linkSnapshots = linkSnapshots
			w.addJournal(entry)
		}
		return Receipt{FileID: fresh.ID}, nil
	})
	if err != nil {
		return MoveResult{}, err
	}
	node, err := w.node(receipt.FileID)
	if err != nil {
		return MoveResult{}, err
	}
	result.Node = node
	return result, nil
}

// rebaseSubtree moves registered descendants to the new root path keeping
// their session IDs and retires the old root ID.
func (w *Workspace) rebaseSubtree(root Node, newPath string) {
	prefix := strings.ToLower(root.Path)
	for id, node := range w.nodes {
		if id == root.ID {
			continue
		}
		key := strings.ToLower(node.Path)
		if key != prefix && !strings.HasPrefix(key, prefix+"/") {
			continue
		}
		updated := node
		updated.Path = newPath + node.Path[len(root.Path):]
		delete(w.byPath, key)
		w.byPath[strings.ToLower(updated.Path)] = id
		w.nodes[id] = updated
	}
	delete(w.nodes, root.ID)
	delete(w.byPath, prefix)
	if textNode(root) {
		if len(w.retired) >= 1000 {
			clear(w.retired)
		}
		w.retired[root.ID] = root.Path
	}
}

func movedPairs(root Node, newPath string, files []string) []pathPair {
	if root.Kind != "directory" {
		return []pathPair{{root.Path, newPath}}
	}
	pairs := make([]pathPair, 0, len(files))
	for _, file := range files {
		pairs = append(pairs, pathPair{file, newPath + file[len(root.Path):]})
	}
	slices.SortFunc(pairs, func(a, b pathPair) int { return strings.Compare(a.old, b.old) })
	return pairs
}

func (w *Workspace) incomingForRewrite(ctx context.Context, old string) ([]IncomingLink, error) {
	if w.Incoming != nil {
		return w.Incoming(old)
	}
	if w.RefactorIndex != nil {
		return w.RefactorIndex.IncomingForRewrite(ctx, old)
	}
	return nil, nil
}

// buildLinkRewritePlan collects every incoming link source and computes compact
// edits. afterMove selects whether paths are read from the post-move tree or
// describe a preview before the file operation runs.
func (w *Workspace) buildLinkRewritePlan(ctx context.Context, pairs []pathPair, expected map[string]string, operationID string, afterMove bool) *RefactorPlan {
	if len(pairs) == 0 {
		return &RefactorPlan{ID: operationID, Operation: "rename_links", applied: make(map[string]appliedRefactorFile)}
	}
	byPhysical := map[string]int{}
	candidates := []refactorCandidate{}
	for _, pair := range pairs {
		incoming, err := w.incomingForRewrite(ctx, pair.old)
		if err != nil {
			continue
		}
		for _, link := range incoming {
			physical := link.SourcePath
			if afterMove {
				for _, candidatePair := range pairs {
					if strings.EqualFold(candidatePair.old, physical) {
						physical = candidatePair.new
						break
					}
				}
			}
			want := expected[strings.ToLower(link.SourcePath)]
			if want == "" {
				want = expected[strings.ToLower(physical)]
			}
			if want == "" {
				want = link.Revision
			}
			key := strings.ToLower(physical)
			if index, ok := byPhysical[key]; ok {
				if link.Ambiguous {
					candidates[index].ambiguous = true
				}
				continue
			}
			byPhysical[key] = len(candidates)
			candidates = append(candidates, refactorCandidate{path: physical, expected: want, ambiguous: link.Ambiguous})
		}
	}
	replan := func(physical string, raw []byte, doc Document) ([]RefactorEdit, error) {
		if documents.Kind(physical) != "md" {
			return nil, ErrUnsupported
		}
		sourceOld, sourceNew := physical, physical
		if afterMove {
			for _, pair := range pairs {
				if strings.EqualFold(pair.new, physical) {
					sourceOld = pair.old
					break
				}
			}
		} else {
			for _, pair := range pairs {
				if strings.EqualFold(pair.old, physical) {
					sourceNew = pair.new
					break
				}
			}
		}
		if expected != nil {
			want := expected[strings.ToLower(sourceOld)]
			if want == "" {
				want = expected[strings.ToLower(physical)]
			}
			if want != "" && doc.Revision != want {
				return nil, ErrConflict
			}
		}
		snapshot := documents.Parse(sourceOld, "md", raw)
		oldLines := strings.Split(doc.Text, "\n")
		lines := append([]string(nil), oldLines...)
		changed := false
		for _, link := range snapshot.Links {
			pair, ok := matchedPair(sourceOld, link, pairs)
			if !ok {
				continue
			}
			newRaw := newRawFor(link, sourceNew, pair)
			if newRaw == "" || newRaw == link.Raw {
				continue
			}
			index := link.Line - 1
			if index < 0 || index >= len(lines) {
				return nil, ErrConflict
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
	plan := w.buildRefactorPlan("rename_links", candidates, replan)
	plan.ID = operationID
	return plan
}

// rewriteLinksWith builds an engine plan for every incoming link after a move
// and applies it. Unavailable sources are reported with reasons instead of
// being silently skipped or capped.
func (w *Workspace) rewriteLinksWith(ctx context.Context, pairs []pathPair, expected map[string]string, operationID string) (LinkReport, map[string]appliedRefactorFile) {
	report := LinkReport{Updated: []string{}, Skipped: []SkippedSource{}}
	if len(pairs) == 0 {
		return report, nil
	}
	plan := w.buildLinkRewritePlan(ctx, pairs, expected, operationID, true)
	if len(plan.Files) == 0 {
		return report, nil
	}
	result, err := w.ApplyPlan(ctx, plan, RefactorOptions{Operation: "rename_links"})
	if err == nil || result.State == "applied" {
		report.Updated = append(report.Updated, result.Applied...)
	}
	for _, skipped := range result.Skipped {
		report.Skipped = append(report.Skipped, skipped)
	}
	if result.Failed != nil && (len(report.Skipped) == 0 || report.Skipped[len(report.Skipped)-1].Path != result.Failed.Path ||
		report.Skipped[len(report.Skipped)-1].Reason != result.Failed.Reason) {
		report.Skipped = append(report.Skipped, *result.Failed)
	}
	slices.Sort(report.Updated)
	slices.SortFunc(report.Skipped, func(a, b SkippedSource) int {
		if a.Path != b.Path {
			return strings.Compare(a.Path, b.Path)
		}
		return strings.Compare(a.Reason, b.Reason)
	})
	var snapshots map[string]appliedRefactorFile
	if len(plan.applied) > 0 {
		snapshots = make(map[string]appliedRefactorFile, len(plan.applied))
		for key, applied := range plan.applied {
			copied := applied
			copied.beforeRaw = append([]byte(nil), applied.beforeRaw...)
			snapshots[key] = copied
		}
	}
	return report, snapshots
}

func (w *Workspace) restoreMoveLinks(entry JournalEntry, newPath, targetPath string) LinkReport {
	report := LinkReport{Updated: []string{}, Skipped: []SkippedSource{}}
	keys := make([]string, 0, len(entry.linkSnapshots))
	for key := range entry.linkSnapshots {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	newPrefix := strings.ToLower(strings.TrimRight(newPath, "/"))
	for _, key := range keys {
		applied := entry.linkSnapshots[key]
		source := applied.path
		lower := strings.ToLower(source)
		if lower == newPrefix || strings.HasPrefix(lower, newPrefix+"/") {
			source = targetPath + source[len(newPath):]
		}
		read, reason := w.readRefactorFile(source)
		if reason != "" {
			if reason == ReasonUnchanged {
				reason = ReasonConflict
			}
			report.Skipped = append(report.Skipped, SkippedSource{Path: source, Reason: reason})
			continue
		}
		if read.doc.Revision != applied.afterRevision {
			report.Skipped = append(report.Skipped, SkippedSource{Path: source, Reason: ReasonConflict})
			continue
		}
		dir, err := w.directory(path.Dir(source))
		if err != nil {
			report.Skipped = append(report.Skipped, SkippedSource{Path: source, Reason: reasonForReadError(err)})
			continue
		}
		err = w.replaceVerified(dir, read.node, path.Base(source), read.doc.Revision, applied.beforeRaw, read.meta.ID)
		dir.Close()
		if err != nil {
			report.Skipped = append(report.Skipped, SkippedSource{Path: source, Reason: ReasonConflict})
			continue
		}
		report.Updated = append(report.Updated, source)
	}
	slices.Sort(report.Updated)
	slices.SortFunc(report.Skipped, func(a, b SkippedSource) int {
		if a.Path != b.Path {
			return strings.Compare(a.Path, b.Path)
		}
		return strings.Compare(a.Reason, b.Reason)
	})
	return report
}

// replaceVerified runs the save pipeline without a draft: stage, re-check the
// revision, replace atomically and confirm the outcome.
func (w *Workspace) replaceVerified(dir *platform.Directory, node Node, name, before string, next []byte, identity string) error {
	stem := tempPrefix + uuid.NewString()
	record := Recovery{ID: uuid.NewString(), Path: node.Path, ParentID: dir.Info.ID,
		Before: before, After: revision(next), Stage: stem + ".tmp", Backup: stem + ".bak"}
	if err := w.writeRecovery(record); err != nil {
		return err
	}
	if err := stageFile(dir, record.Stage, next); err != nil {
		w.finishRecovery(dir, record)
		return err
	}
	current, now, err := boundedRead(dir, name, MaxText)
	if err != nil || now.ID != identity || revision(current) != before || now.Links != 1 {
		w.finishRecovery(dir, record)
		return ErrConflict
	}
	replaceErr := w.replace(dir, name, record.Stage, record.Backup)
	final, actual, readErr := boundedRead(dir, name, MaxText)
	prior, _, backupErr := boundedRead(dir, record.Backup, MaxText)
	switch {
	case readErr == nil && backupErr == nil && revision(final) == record.After && revision(prior) == record.Before:
		// Keep the session ID so open tabs of the source survive the rewrite.
		node.identity = actual.ID
		node.ReadOnly = actual.ReadOnly || actual.Links != 1
		w.nodes[node.ID] = node
		w.finishRecovery(dir, record)
		return nil
	case replaceErr != nil && readErr == nil && revision(final) == before && errors.Is(backupErr, fs.ErrNotExist):
		w.finishRecovery(dir, record)
		return replaceErr
	default:
		return ErrUncertain
	}
}

func matchedPair(sourceOld string, link documents.Link, pairs []pathPair) (pathPair, bool) {
	for _, pair := range pairs {
		if linkPointsAt(sourceOld, link.Raw, link.Wiki, pair.old) {
			return pair, true
		}
	}
	return pathPair{}, false
}

// linkPointsAt mirrors index.targetFor resolution against a known old path.
func linkPointsAt(source, raw string, wiki bool, oldTarget string) bool {
	target, _, _ := strings.Cut(strings.TrimSpace(raw), "#")
	decoded, err := url.PathUnescape(target)
	if err != nil || decoded == "" || strings.HasPrefix(decoded, "/") || strings.ContainsAny(decoded, "\\:\x00?") {
		return false
	}
	for _, part := range strings.Split(decoded, "/") {
		if part != ".." && part != "." && !allowedName(part) {
			return false
		}
	}
	adjacent := path.Join(path.Dir(source), decoded)
	if pathMatches(adjacent, oldTarget) {
		return true
	}
	if wiki {
		fromRoot := path.Clean(decoded)
		if fromRoot != adjacent && pathMatches(fromRoot, oldTarget) {
			return true
		}
		if !strings.Contains(decoded, "/") && path.Ext(decoded) == "" &&
			documents.Kind(oldTarget) == "md" && baseNameKey(oldTarget) == documents.Key(decoded) {
			return true
		}
	}
	return false
}

func pathMatches(candidate, oldTarget string) bool {
	if strings.EqualFold(candidate, oldTarget) {
		return true
	}
	if path.Ext(candidate) == "" {
		return strings.EqualFold(candidate+".md", oldTarget) || strings.EqualFold(candidate+".markdown", oldTarget)
	}
	return false
}

func baseNameKey(relative string) string {
	base := path.Base(relative)
	if ext := path.Ext(base); documents.Kind(base) != "" {
		base = strings.TrimSuffix(base, ext)
	}
	return documents.Key(base)
}

// newRawFor computes the replacement target keeping the link style and anchor.
func newRawFor(link documents.Link, sourceNew string, pair pathPair) string {
	target, anchor, hasAnchor := strings.Cut(link.Raw, "#")
	decoded, err := url.PathUnescape(target)
	if err != nil {
		return ""
	}
	rel := relativeTarget(path.Dir(sourceNew), pair.new)
	switch {
	case link.Wiki && !strings.Contains(decoded, "/") && path.Ext(decoded) == "":
		if baseNameKey(pair.old) == baseNameKey(pair.new) {
			return ""
		}
		base := path.Base(pair.new)
		if ext := path.Ext(base); documents.Kind(base) != "" {
			base = strings.TrimSuffix(base, ext)
		}
		rel = base
	case path.Ext(decoded) == "" && (strings.EqualFold(path.Ext(pair.new), ".md") || strings.EqualFold(path.Ext(pair.new), ".markdown")):
		rel = strings.TrimSuffix(rel, path.Ext(rel))
		if !link.Wiki {
			rel = encodeMarkdownTarget(rel, target)
		}
	case !link.Wiki:
		rel = encodeMarkdownTarget(rel, target)
	}
	if hasAnchor {
		rel += "#" + anchor
	}
	return rel
}

func relativeTarget(fromDir, to string) string {
	var fromParts []string
	if fromDir != "." {
		fromParts = strings.Split(fromDir, "/")
	}
	toParts := strings.Split(to, "/")
	common := 0
	for common < len(fromParts) && common < len(toParts)-1 && strings.EqualFold(fromParts[common], toParts[common]) {
		common++
	}
	return strings.Repeat("../", len(fromParts)-common) + strings.Join(toParts[common:], "/")
}

// encodeMarkdownTarget keeps the escaping style of the original target: fully
// percent-encoded targets stay fully encoded, mixed or raw targets only escape
// characters that would break the Markdown destination.
func encodeMarkdownTarget(rel, original string) string {
	fullyEncoded := strings.Contains(original, "%") && !containsNonASCII(original)
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if fullyEncoded {
			parts[i] = url.PathEscape(part)
			continue
		}
		var escaped strings.Builder
		for _, character := range part {
			switch character {
			case ' ':
				escaped.WriteString("%20")
			case '(':
				escaped.WriteString("%28")
			case ')':
				escaped.WriteString("%29")
			default:
				escaped.WriteRune(character)
			}
		}
		parts[i] = escaped.String()
	}
	return strings.Join(parts, "/")
}

func containsNonASCII(value string) bool {
	for _, character := range value {
		if character > 127 {
			return true
		}
	}
	return false
}

func replaceInLine(line string, link documents.Link, newRaw string) (string, bool) {
	prefix := "]("
	if link.Wiki {
		prefix = "[["
	}
	for _, candidate := range []string{prefix + link.Raw, prefix + "<" + link.Raw + ">"} {
		at := strings.Index(line, candidate)
		if at < 0 {
			continue
		}
		end := at + len(candidate)
		replacement := newRaw
		if link.Wiki {
			if !strings.HasPrefix(line[end:], "]]") && !strings.HasPrefix(line[end:], "|") {
				return "", false
			}
		} else {
			if end >= len(line) || !strings.ContainsRune(") \t\"'", rune(line[end])) {
				return "", false
			}
			if strings.HasPrefix(candidate, prefix+"<") && strings.ContainsAny(newRaw, " ()") {
				replacement = "<" + newRaw + ">"
			}
		}
		return line[:at+len(prefix)] + replacement + line[end:], true
	}
	return "", false
}
