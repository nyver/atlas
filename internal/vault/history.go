package vault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

const journalLimit = 100

type CopyInput struct {
	NodeID      string `json:"nodeId"`
	TargetDirID string `json:"targetDirId"`
	OperationID string `json:"operationId"`
}

type DuplicateInput struct {
	NodeID      string `json:"nodeId"`
	OperationID string `json:"operationId"`
}

type CopyResult struct {
	Node Node `json:"node"`
}

type MovePreviewInput struct {
	NodeID      string `json:"nodeId"`
	TargetDirID string `json:"targetDirId"`
}

type MovePreview struct {
	NodeID      string `json:"nodeId"`
	TargetDirID string `json:"targetDirId"`
	LinkCount   int    `json:"linkCount"`
}

type JournalEntry struct {
	ID              string            `json:"id"`
	Kind            string            `json:"kind"`
	Object          string            `json:"object"`
	OldPath         string            `json:"oldPath"`
	NewPath         string            `json:"newPath"`
	At              time.Time         `json:"at"`
	Operation       string            `json:"operation,omitempty"`
	OperationID     string            `json:"operationId,omitempty"`
	FileCount       int               `json:"fileCount,omitempty"`
	Files           []string          `json:"files,omitempty"`
	CreatedPath     string            `json:"createdPath,omitempty"`
	CreatedRevision string            `json:"createdRevision,omitempty"`
	Reverted        []string          `json:"reverted,omitempty"`
	BeforeRevisions map[string]string `json:"beforeRevisions,omitempty"`

	nodeKind       string
	deletedAt      time.Time
	identity       string
	revision       string
	expected       map[string]string
	before         map[string][]byte
	afterRevisions map[string]string
	linkSnapshots  map[string]appliedRefactorFile
}

type UndoInput struct {
	EntryID            string           `json:"entryId,omitempty"`
	AcceptAlternative  bool             `json:"acceptAlternative,omitempty"`
	ConfirmChangedCopy bool             `json:"confirmChangedCopy,omitempty"`
	PlanID             string           `json:"planId,omitempty"`
	AcceptRisk         bool             `json:"acceptRisk,omitempty"`
	Buffers            []OpenNoteBuffer `json:"buffers,omitempty"`
}

type UndoConflict struct {
	Kind         string `json:"kind"`
	Path         string `json:"path,omitempty"`
	ProposedName string `json:"proposedName,omitempty"`
	ProposedPath string `json:"proposedPath,omitempty"`
	Message      string `json:"message"`
}

type UndoReport struct {
	EntryID       string         `json:"entryId"`
	Kind          string         `json:"kind"`
	PreviousPath  string         `json:"previousPath,omitempty"`
	Path          string         `json:"path,omitempty"`
	Node          *Node          `json:"node,omitempty"`
	Links         LinkReport     `json:"links"`
	Conflict      *UndoConflict  `json:"conflict,omitempty"`
	Conflicts     []UndoConflict `json:"conflicts,omitempty"`
	Files         []string       `json:"files,omitempty"`
	Removed       []string       `json:"removed,omitempty"`
	DeletePreview *DeletePreview `json:"deletePreview,omitempty"`
}

func (w *Workspace) addJournal(entry JournalEntry) {
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.At.IsZero() {
		entry.At = time.Now()
	}
	w.journal = append(w.journal, entry)
	if len(w.journal) > journalLimit {
		w.journal = append([]JournalEntry(nil), w.journal[len(w.journal)-journalLimit:]...)
	}
}

// Journal returns the session's reversible operations newest first.
func (w *Workspace) Journal() []JournalEntry {
	result := make([]JournalEntry, 0, len(w.journal))
	for i := len(w.journal) - 1; i >= 0; i-- {
		result = append(result, w.journal[i])
	}
	return result
}

func (w *Workspace) journalEntry(id string) (JournalEntry, bool) {
	for i := len(w.journal) - 1; i >= 0; i-- {
		if w.journal[i].ID == id {
			return w.journal[i], true
		}
	}
	return JournalEntry{}, false
}

func (w *Workspace) removeJournalEntry(id string) {
	for i := range w.journal {
		if w.journal[i].ID == id {
			w.journal = append(w.journal[:i], w.journal[i+1:]...)
			return
		}
	}
}

func (w *Workspace) replaceJournalEntry(id string, entry JournalEntry) {
	for i := range w.journal {
		if w.journal[i].ID == id {
			w.journal[i] = entry
			return
		}
	}
}

func newJournalEntry(kind, object, oldPath, newPath, nodeKind string) JournalEntry {
	return JournalEntry{
		ID: uuid.NewString(), Kind: kind, Object: object, OldPath: oldPath, NewPath: newPath,
		At: time.Now(), nodeKind: nodeKind,
	}
}

func copyLimit(relative string) int64 {
	ext := strings.ToLower(path.Ext(relative))
	switch ext {
	case ".md", ".markdown", ".mmd", ".mermaid", ".puml", ".plantuml", ".base", ".svg":
		return MaxText
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return MaxImage
	}
	// Ordinary attachments (PDF, archives, office files and other binary
	// documents) share the import limit instead of the text budget.
	return MaxImage
}

func isSameOrUnder(child, parent string) bool {
	child = strings.TrimRight(strings.ToLower(path.Clean(child)), "/")
	parent = strings.TrimRight(strings.ToLower(path.Clean(parent)), "/")
	return child == parent || strings.HasPrefix(child, parent+"/")
}

func sortEntries(entries []os.DirEntry) {
	sort.Slice(entries, func(i, j int) bool {
		a, b := strings.ToLower(entries[i].Name()), strings.ToLower(entries[j].Name())
		if a != b {
			return a < b
		}
		return entries[i].Name() < entries[j].Name()
	})
}

func nextFreeName(dir *platform.Directory, name string, directory bool) (string, error) {
	stem, ext := name, ""
	if !directory {
		ext = path.Ext(name)
		if ext == name {
			ext = ""
		}
		stem = strings.TrimSuffix(name, ext)
	}
	for attempt := 1; attempt <= deleteWalkLimit; attempt++ {
		suffix := " (копия)"
		if attempt > 1 {
			suffix = fmt.Sprintf(" (копия %d)", attempt)
		}
		candidate := stem + suffix + ext
		if !validName(candidate) || !allowedName(candidate) {
			return "", ErrName
		}
		_, err := dir.Stat(candidate)
		if errors.Is(err, fs.ErrNotExist) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", ErrTargetLimit
}

func (w *Workspace) Copy(ctx context.Context, input CopyInput) (CopyResult, error) {
	var result CopyResult
	receipt, err := w.runOperation(input.OperationID, fingerprint(input.NodeID, input.TargetDirID), func() (Receipt, error) {
		node, err := w.copyInternal(ctx, input.NodeID, input.TargetDirID, false)
		if err != nil {
			return Receipt{}, err
		}
		result.Node = node
		return Receipt{FileID: node.ID}, nil
	})
	if err != nil {
		return CopyResult{}, err
	}
	if result.Node.ID == "" {
		node, err := w.node(receipt.FileID)
		if err != nil {
			return CopyResult{}, err
		}
		result.Node = node
	}
	return result, nil
}

func (w *Workspace) Duplicate(ctx context.Context, input DuplicateInput) (CopyResult, error) {
	var result CopyResult
	receipt, err := w.runOperation(input.OperationID, fingerprint(input.NodeID, "duplicate"), func() (Receipt, error) {
		node, err := w.copyInternal(ctx, input.NodeID, "", true)
		if err != nil {
			return Receipt{}, err
		}
		result.Node = node
		return Receipt{FileID: node.ID}, nil
	})
	if err != nil {
		return CopyResult{}, err
	}
	if result.Node.ID == "" {
		node, err := w.node(receipt.FileID)
		if err != nil {
			return CopyResult{}, err
		}
		result.Node = node
	}
	return result, nil
}

func (w *Workspace) copyInternal(ctx context.Context, nodeID, targetDirID string, duplicate bool) (Node, error) {
	if err := ctx.Err(); err != nil {
		return Node{}, err
	}
	node, sourceDir, info, err := w.operationRoot(nodeID)
	if err != nil {
		return Node{}, err
	}
	defer sourceDir.Close()
	if info.ReadOnly || (!info.Directory && info.Links != 1) {
		return Node{}, ErrReadOnly
	}
	if info.Directory {
		stats := walkStats{counts: map[string]int{}}
		if err := w.walkNode(sourceDir, node, &stats); err != nil {
			return Node{}, err
		}
		if len(stats.busy) != 0 {
			return Node{}, ErrBusy
		}
		if stats.readOnly || stats.oversized {
			if stats.oversized {
				return Node{}, ErrExceeded
			}
			return Node{}, ErrReadOnly
		}
	} else {
		if draftID, blocked := w.busyReason(node.Path); draftID != "" || blocked {
			return Node{}, ErrBusy
		}
		if info.Size > copyLimit(node.Path) {
			return Node{}, ErrExceeded
		}
	}

	var targetDir *platform.Directory
	var targetRelDir string
	if duplicate {
		targetDir = sourceDir
		targetRelDir = path.Dir(node.Path)
	} else {
		target, err := w.node(targetDirID)
		if err != nil || target.Kind != "directory" {
			return Node{}, ErrStaleNode
		}
		if info.Directory && isSameOrUnder(target.Path, node.Path) {
			return Node{}, ErrTarget
		}
		targetRelDir = target.Path
		dir, err := w.directory(targetRelDir)
		if err != nil {
			return Node{}, err
		}
		defer dir.Close()
		targetDir = dir
	}

	sourceName := path.Base(node.Path)
	newName := sourceName
	if duplicate {
		newName, err = nextFreeName(targetDir, sourceName, info.Directory)
		if err != nil {
			return Node{}, err
		}
	} else {
		if _, err := targetDir.Stat(newName); !errors.Is(err, fs.ErrNotExist) {
			if err == nil {
				return Node{}, ErrTarget
			}
			return Node{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Node{}, err
	}
	counter := 0
	rev, err := w.copyEntry(ctx, sourceDir, sourceName, targetDir, newName, info, &counter)
	if err != nil {
		return Node{}, err
	}
	copied, err := targetDir.Stat(newName)
	if err != nil {
		if info.Directory {
			if child, openErr := targetDir.OpenChild(newName, ""); openErr == nil {
				createdID := child.Info.ID
				child.Close()
				_ = targetDir.RemoveTree(context.WithoutCancel(ctx), newName, createdID)
			}
		} else {
			_ = targetDir.Remove(newName)
		}
		return Node{}, ErrUncertain
	}
	newRel := path.Join(targetRelDir, newName)
	fresh := w.register(newRel, copied)
	if !fresh.ReadOnly {
		entry := newJournalEntry("copy", newName, node.Path, newRel, fresh.Kind)
		entry.identity = fresh.identity
		entry.revision = rev
		w.addJournal(entry)
	}
	return fresh, nil
}

// copyEntry copies one object through pinned parent directories and removes the
// partially created destination on any failure.
func (w *Workspace) copyEntry(ctx context.Context, srcDir *platform.Directory, srcName string, dstDir *platform.Directory, dstName string, info platform.Info, counter *int) (rev string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if info.Directory {
		entries, err := func() ([]os.DirEntry, error) {
			child, err := srcDir.OpenChild(srcName, info.ID)
			if err != nil {
				return nil, err
			}
			defer child.Close()
			entries, err := child.Entries()
			if err != nil {
				return nil, err
			}
			sortEntries(entries)
			return entries, nil
		}()
		if err != nil {
			return "", err
		}
		if err := dstDir.CreateDir(dstName); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return "", ErrTarget
			}
			return "", err
		}
		createdChild, err := dstDir.OpenChild(dstName, "")
		if err != nil {
			return "", err
		}
		dstInfo := createdChild.Info
		defer func() {
			if err != nil {
				createdChild.Close()
				err = errors.Join(err, dstDir.RemoveTree(context.WithoutCancel(ctx), dstName, dstInfo.ID))
			}
		}()
		srcChild, err := srcDir.OpenChild(srcName, info.ID)
		if err != nil {
			return "", err
		}
		defer srcChild.Close()
		hasher := sha256.New()
		for _, entry := range entries {
			if *counter >= deleteWalkLimit {
				return "", ErrTargetLimit
			}
			*counter++
			childInfo, err := srcChild.Stat(entry.Name())
			if err != nil {
				return "", err
			}
			childRev, err := w.copyEntry(ctx, srcChild, entry.Name(), createdChild, entry.Name(), childInfo, counter)
			if err != nil {
				return "", err
			}
			if childInfo.Directory {
				fmt.Fprintf(hasher, "D\x00%s\x00%s\x00", entry.Name(), childRev)
			} else {
				fmt.Fprintf(hasher, "F\x00%s\x00%s\x00", entry.Name(), childRev)
			}
		}
		createdChild.Close()
		return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
	}
	limit := copyLimit(srcName)
	source, meta, err := srcDir.OpenFile(srcName)
	if err != nil {
		return "", err
	}
	if meta.ID != info.ID {
		_ = source.Close()
		return "", ErrStaleNode
	}
	if meta.ReadOnly || meta.Links != 1 {
		_ = source.Close()
		return "", ErrReadOnly
	}
	if meta.Size > limit {
		_ = source.Close()
		return "", ErrExceeded
	}
	destination, err := dstDir.CreateFile(dstName)
	if err != nil {
		_ = source.Close()
		if errors.Is(err, fs.ErrExist) {
			return "", ErrTarget
		}
		return "", err
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(destination, hasher), io.LimitReader(source, limit+1))
	sourceErr := source.Close()
	if copyErr == nil && written > limit {
		copyErr = ErrExceeded
	}
	if copyErr == nil {
		copyErr = destination.Sync()
	}
	destinationErr := destination.Close()
	if err := errors.Join(copyErr, sourceErr, destinationErr); err != nil {
		_ = dstDir.Remove(dstName)
		return "", err
	}
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
}

func (w *Workspace) MovePreview(input MovePreviewInput) (MovePreview, error) {
	node, sourceDir, info, err := w.operationRoot(input.NodeID)
	if err != nil {
		return MovePreview{}, err
	}
	defer sourceDir.Close()
	if info.ReadOnly || (!info.Directory && info.Links != 1) {
		return MovePreview{}, ErrReadOnly
	}
	files := []string{node.Path}
	if info.Directory {
		stats := walkStats{counts: map[string]int{}}
		if err := w.walkNode(sourceDir, node, &stats); err != nil {
			return MovePreview{}, err
		}
		if len(stats.busy) != 0 {
			return MovePreview{}, ErrBusy
		}
		if stats.readOnly {
			return MovePreview{}, ErrReadOnly
		}
		files = stats.files
	} else if draftID, blocked := w.busyReason(node.Path); draftID != "" || blocked {
		return MovePreview{}, ErrBusy
	}
	target, err := w.node(input.TargetDirID)
	if err != nil || target.Kind != "directory" {
		return MovePreview{}, ErrStaleNode
	}
	if info.Directory && isSameOrUnder(target.Path, node.Path) {
		return MovePreview{}, ErrTarget
	}
	newPath := path.Join(target.Path, path.Base(node.Path))
	if strings.EqualFold(newPath, node.Path) {
		return MovePreview{}, ErrTarget
	}
	targetDir, err := w.directory(target.Path)
	if err != nil {
		return MovePreview{}, err
	}
	defer targetDir.Close()
	if _, err := targetDir.Stat(path.Base(node.Path)); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return MovePreview{}, ErrTarget
		}
		return MovePreview{}, err
	}
	count := 0
	if w.Incoming != nil {
		for _, file := range files {
			links, err := w.Incoming(file)
			if err == nil {
				count += len(links)
			}
		}
	}
	return MovePreview{NodeID: node.ID, TargetDirID: target.ID, LinkCount: count}, nil
}

func (w *Workspace) UndoLast(ctx context.Context, input UndoInput) (UndoReport, error) {
	if len(w.journal) == 0 {
		return UndoReport{}, ErrUndoEmpty
	}
	input.EntryID = w.journal[len(w.journal)-1].ID
	return w.undoEntry(ctx, input)
}

func (w *Workspace) UndoEntry(ctx context.Context, input UndoInput) (UndoReport, error) {
	if input.EntryID == "" {
		return UndoReport{}, fmt.Errorf("%w: missing entry id", ErrUndoUnavailable)
	}
	return w.undoEntry(ctx, input)
}

func (w *Workspace) undoEntry(ctx context.Context, input UndoInput) (UndoReport, error) {
	if err := ctx.Err(); err != nil {
		return UndoReport{}, err
	}
	entry, ok := w.journalEntry(input.EntryID)
	if !ok {
		return UndoReport{}, fmt.Errorf("%w: journal entry is no longer available", ErrUndoUnavailable)
	}
	switch entry.Kind {
	case "delete":
		return w.undoDelete(ctx, entry, input)
	case "rename", "move":
		return w.undoMove(ctx, entry, input)
	case "copy":
		return w.undoCopy(ctx, entry, input)
	case "refactor":
		return w.undoRefactor(ctx, entry, input)
	default:
		return UndoReport{}, fmt.Errorf("%w: unsupported journal entry", ErrUndoUnavailable)
	}
}

func (w *Workspace) undoRefactor(ctx context.Context, entry JournalEntry, input UndoInput) (UndoReport, error) {
	if err := ctx.Err(); err != nil {
		return UndoReport{}, err
	}
	validBuffers, err := validateOpenBuffers(w, input.Buffers)
	if err != nil {
		return UndoReport{}, err
	}
	files := append([]string(nil), entry.Files...)
	if len(files) == 0 && entry.CreatedPath == "" {
		for key := range entry.before {
			files = append(files, key)
		}
		sort.Strings(files)
	}
	keptFiles := files[:0]
	for _, relative := range files {
		if entry.CreatedPath != "" && strings.EqualFold(relative, entry.CreatedPath) {
			continue
		}
		keptFiles = append(keptFiles, relative)
	}
	files = keptFiles
	report := UndoReport{EntryID: entry.ID, Kind: entry.Kind, Links: LinkReport{Updated: []string{}, Skipped: []SkippedSource{}},
		Files: []string{}, Removed: []string{}, Conflicts: []UndoConflict{}}
	var createdNode *Node
	createdAbsent := false
	if entry.CreatedPath != "" {
		createdPath := entry.CreatedPath
		read, reason := w.readRefactorFile(createdPath)
		if reason == ReasonMissing {
			createdAbsent = true
		} else if reason != "" {
			report.Conflict = &UndoConflict{Kind: "changed_file", Path: createdPath,
				Message: "Созданная заметка изменилась или недоступна. Удаление остановлено, файлы не изменены."}
			report.Conflicts = append(report.Conflicts, *report.Conflict)
			return report, nil
		} else if entry.CreatedRevision != "" && read.doc.Revision != entry.CreatedRevision {
			report.Conflict = &UndoConflict{Kind: "changed_file", Path: createdPath,
				Message: "Созданная заметка изменилась на диске. Удаление остановлено, файлы не изменены."}
			report.Conflicts = append(report.Conflicts, *report.Conflict)
			return report, nil
		} else if buffer, open := validBuffers[strings.ToLower(createdPath)]; open &&
			((buffer.buffer.BaseRevision != "" && buffer.buffer.BaseRevision != read.doc.Revision) || buffer.buffer.Text != read.doc.Text) {
			report.Conflict = &UndoConflict{Kind: "changed_file", Path: createdPath,
				Message: "Созданная заметка открыта с несохранёнными правками. Сохраните или отмените их и повторите."}
			report.Conflicts = append(report.Conflicts, *report.Conflict)
			return report, nil
		} else {
			node := read.node
			createdNode = &node
			links, incomplete := w.createdNoteIncoming(ctx, entry, createdPath)
			if len(links) > 0 || incomplete {
				if !input.AcceptRisk {
					preview := DeletePreview{Path: createdPath, LinkCount: len(links), Links: links, Partial: incomplete}
					message := "На созданную заметку появились новые ссылки. Удалить её в корзину и отменить изменение?"
					if incomplete {
						message = "Проверка ссылок на созданную заметку неполная. Подтвердите удаление в корзину и отмену изменения."
					}
					report.Conflict = &UndoConflict{Kind: "delete_risk", Path: createdPath, Message: message}
					report.DeletePreview = &preview
					return report, nil
				}
			}
		}
	}
	remainingBefore := make(map[string][]byte)
	remainingAfter := make(map[string]string)
	remainingBeforeRev := make(map[string]string)
	remainingFiles := []string{}
	for _, relative := range files {
		if err := ctx.Err(); err != nil {
			return UndoReport{}, err
		}
		key := strings.ToLower(relative)
		read, reason := w.readRefactorFile(relative)
		if reason == "" {
			if buffer, open := validBuffers[strings.ToLower(relative)]; open &&
				((buffer.buffer.BaseRevision != "" && buffer.buffer.BaseRevision != read.doc.Revision) || buffer.buffer.Text != read.doc.Text) {
				reason = ReasonBusy
			}
		}
		if reason != "" {
			report.Conflicts = append(report.Conflicts, undoRefactorConflict(relative, reason))
			remainingBefore[key] = entry.before[key]
			remainingAfter[key] = entry.afterRevisions[key]
			remainingBeforeRev[key] = entry.BeforeRevisions[key]
			remainingFiles = append(remainingFiles, relative)
			continue
		}
		if want := entry.afterRevisions[key]; want != "" && read.doc.Revision != want {
			report.Conflicts = append(report.Conflicts, undoRefactorConflict(relative, "conflict"))
			remainingBefore[key] = entry.before[key]
			remainingAfter[key] = want
			remainingBeforeRev[key] = entry.BeforeRevisions[key]
			remainingFiles = append(remainingFiles, relative)
			continue
		}
		beforeRaw, ok := entry.before[key]
		if !ok {
			return UndoReport{}, fmt.Errorf("%w: missing refactor snapshot", ErrUndoUnavailable)
		}
		dir, err := w.directory(path.Dir(relative))
		if err != nil {
			report.Conflicts = append(report.Conflicts, undoRefactorConflict(relative, reasonForReadError(err)))
			remainingBefore[key] = beforeRaw
			remainingAfter[key] = entry.afterRevisions[key]
			remainingBeforeRev[key] = entry.BeforeRevisions[key]
			remainingFiles = append(remainingFiles, relative)
			continue
		}
		err = w.replaceVerified(dir, read.node, path.Base(relative), read.doc.Revision, beforeRaw, read.meta.ID)
		dir.Close()
		if err != nil {
			report.Conflicts = append(report.Conflicts, undoRefactorConflict(relative, reasonForReadError(err)))
			remainingBefore[key] = beforeRaw
			remainingAfter[key] = entry.afterRevisions[key]
			remainingBeforeRev[key] = entry.BeforeRevisions[key]
			remainingFiles = append(remainingFiles, relative)
			continue
		}
		report.Files = append(report.Files, relative)
	}
	if len(report.Conflicts) > 0 {
		report.Conflict = &report.Conflicts[0]
		updated := entry
		updated.Files = remainingFiles
		updated.FileCount = len(remainingFiles)
		if entry.CreatedPath != "" && !createdAbsent {
			updated.FileCount++
		}
		updated.Object = fmt.Sprintf("%d файлов", updated.FileCount)
		updated.before = remainingBefore
		updated.afterRevisions = remainingAfter
		updated.BeforeRevisions = remainingBeforeRev
		w.replaceJournalEntry(entry.ID, updated)
		return report, nil
	}
	if createdNode != nil {
		if _, err := w.deleteInternal(ctx, createdNode.ID, false, false); err != nil {
			// The source files are already restored; keep only the created-note
			// deletion step so a retry never overwrites newer edits.
			updated := entry
			updated.Files = []string{}
			updated.FileCount = 1
			updated.Object = "1 файлов"
			updated.Reverted = append(append([]string(nil), entry.Reverted...), report.Files...)
			updated.before = map[string][]byte{}
			updated.afterRevisions = map[string]string{}
			updated.BeforeRevisions = map[string]string{}
			w.replaceJournalEntry(entry.ID, updated)
			report.Conflict = &UndoConflict{Kind: "trash_failed", Path: entry.CreatedPath,
				Message: "Не удалось переместить созданную заметку в корзину. Исходные файлы восстановлены; повторите отмену после устранения причины."}
			return report, nil
		}
		report.Removed = append(report.Removed, entry.CreatedPath)
	}
	w.removeJournalEntry(entry.ID)
	return report, nil
}

func (w *Workspace) createdNoteIncoming(ctx context.Context, entry JournalEntry, createdPath string) ([]AttachmentUsage, bool) {
	var incoming []IncomingLink
	var err error
	switch {
	case w.Incoming != nil:
		incoming, err = w.Incoming(createdPath)
	case w.RefactorIndex != nil:
		incoming, err = w.RefactorIndex.IncomingForRewrite(ctx, createdPath)
	default:
		return nil, true
	}
	if err != nil {
		return nil, true
	}
	reverted := map[string]bool{strings.ToLower(createdPath): true}
	for _, relative := range entry.Files {
		reverted[strings.ToLower(relative)] = true
	}
	for _, relative := range entry.Reverted {
		reverted[strings.ToLower(relative)] = true
	}
	usages := []AttachmentUsage{}
	for _, link := range incoming {
		if reverted[strings.ToLower(link.SourcePath)] {
			continue
		}
		usages = append(usages, AttachmentUsage{Target: createdPath, ExpectedPath: createdPath,
			SourcePath: link.SourcePath, SourceRevision: link.Revision, SourceKind: "note",
			Line: link.Line, Raw: link.Raw, Wiki: link.Wiki, Relation: link.Relation, State: "linked"})
	}
	return usages, false
}

func undoRefactorConflict(relative, reason string) UndoConflict {
	message := "Файл изменился после операции. Текущие правки не перезаписаны."
	switch reason {
	case ReasonBusy:
		message = "Файл имеет несохранённый буфер. Сохраните или отмените правки и повторите отмену."
	case ReasonReadOnly:
		message = "Файл доступен только для чтения. Текущие правки не перезаписаны."
	case ReasonMissing:
		message = "Файл больше недоступен. Текущие правки не перезаписаны."
	}
	return UndoConflict{Kind: "changed_file", Path: relative, Message: message}
}

func (w *Workspace) undoDelete(ctx context.Context, entry JournalEntry, input UndoInput) (UndoReport, error) {
	targetRel := entry.OldPath
	originalAbs := filepath.Join(w.RootPath, filepath.FromSlash(entry.OldPath))
	deletedAt := entry.deletedAt
	if deletedAt.IsZero() {
		deletedAt = entry.At
	}
	available, err := platform.HasRecycleItem(originalAbs, deletedAt)
	if err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	if !available {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, platform.ErrRecycleItemNotFound)
	}
	occupied, err := w.pathOccupied(entry.OldPath)
	if err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	if occupied {
		proposed, err := w.freePath(entry.OldPath, entry.nodeKind == "directory")
		if err != nil {
			return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
		}
		if !input.AcceptAlternative {
			return UndoReport{EntryID: entry.ID, Kind: entry.Kind, PreviousPath: entry.OldPath,
				Conflict: &UndoConflict{Kind: "name", Path: entry.OldPath, ProposedName: path.Base(proposed),
					ProposedPath: proposed, Message: "Исходный путь занят. Восстановить под свободным именем?"}}, nil
		}
		targetRel = proposed
	}
	targetAbs := filepath.Join(w.RootPath, filepath.FromSlash(targetRel))
	if err := platform.RestoreFromRecycleBinTo(originalAbs, targetAbs, deletedAt); err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	w.removeJournalEntry(entry.ID)
	report := UndoReport{EntryID: entry.ID, Kind: entry.Kind, PreviousPath: entry.OldPath, Path: targetRel,
		Links: LinkReport{Updated: []string{}, Skipped: []SkippedSource{}}}
	if restored, lookupErr := w.lookup(targetRel); lookupErr == nil {
		report.Node = &restored
	}
	return report, nil
}

func (w *Workspace) undoMove(ctx context.Context, entry JournalEntry, input UndoInput) (UndoReport, error) {
	current, err := w.lookup(entry.NewPath)
	if err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	if entry.identity != "" && current.identity != entry.identity {
		return UndoReport{}, fmt.Errorf("%w: object at %s was replaced", ErrUndoUnavailable, entry.NewPath)
	}
	targetRel := entry.OldPath
	occupied, err := w.pathOccupied(entry.OldPath)
	if err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	if occupied {
		proposed, err := w.freePath(entry.OldPath, entry.nodeKind == "directory")
		if err != nil {
			return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
		}
		if !input.AcceptAlternative {
			return UndoReport{EntryID: entry.ID, Kind: entry.Kind, PreviousPath: entry.NewPath,
				Conflict: &UndoConflict{Kind: "name", Path: entry.OldPath, ProposedName: path.Base(proposed),
					ProposedPath: proposed, Message: "Исходный путь занят. Вернуть объект под свободным именем?"}}, nil
		}
		targetRel = proposed
	}
	targetDirRel := path.Dir(targetRel)
	targetName := path.Base(targetRel)
	useSnapshots := len(entry.linkSnapshots) > 0
	result, err := w.moveNodeWith(ctx, current.ID, uuid.NewString(), fingerprint(current.ID, targetRel),
		entry.Kind, false, entry.expected, useSnapshots,
		func(node Node, sourceDir *platform.Directory) (*platform.Directory, string, string, error) {
			if strings.EqualFold(path.Dir(node.Path), targetDirRel) {
				return sourceDir, targetDirRel, targetName, nil
			}
			dir, err := w.directory(targetDirRel)
			if err != nil {
				return nil, "", "", err
			}
			return dir, targetDirRel, targetName, nil
		})
	if err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	links := result.Links
	if useSnapshots {
		links = w.restoreMoveLinks(entry, entry.NewPath, targetRel)
	}
	w.removeJournalEntry(entry.ID)
	node := result.Node
	return UndoReport{EntryID: entry.ID, Kind: entry.Kind, PreviousPath: entry.NewPath, Path: node.Path,
		Node: &node, Links: links}, nil
}

func (w *Workspace) undoCopy(ctx context.Context, entry JournalEntry, input UndoInput) (UndoReport, error) {
	current, err := w.lookup(entry.NewPath)
	if err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	if entry.identity != "" && current.identity != entry.identity {
		return UndoReport{}, fmt.Errorf("%w: copy at %s was replaced", ErrUndoUnavailable, entry.NewPath)
	}
	rev, err := w.nodeRevision(current)
	if err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	changed := entry.revision != "" && rev != entry.revision
	if changed && !input.ConfirmChangedCopy {
		return UndoReport{EntryID: entry.ID, Kind: entry.Kind, PreviousPath: entry.NewPath,
			Conflict: &UndoConflict{Kind: "changed_copy", Path: entry.NewPath,
				Message: "Копия изменилась после создания. Удалить её в корзину?"}}, nil
	}
	if input.PlanID != "" {
		_, verifyErr := w.verifyDeletePlan(ctx, DeleteConfirmedInput{
			DeleteInput: DeleteInput{NodeID: current.ID, OperationID: uuid.NewString(), Permanent: false},
			PlanID:      input.PlanID, AcceptRisk: input.AcceptRisk, Buffers: input.Buffers,
		})
		if verifyErr != nil {
			if errors.Is(verifyErr, ErrDeletePlan) || errors.Is(verifyErr, ErrDeleteRisk) {
				return UndoReport{}, verifyErr
			}
			return UndoReport{}, errors.Join(ErrUndoUnavailable, verifyErr)
		}
		delete(w.deletePlans, input.PlanID)
	} else {
		preview, previewErr := w.DeletePreviewWith(ctx, DeletePreviewInput{
			NodeID: current.ID, Permanent: false, Buffers: input.Buffers,
		})
		if previewErr != nil {
			if errors.Is(previewErr, ErrOperation) || errors.Is(previewErr, ErrExceeded) {
				return UndoReport{}, previewErr
			}
			return UndoReport{}, errors.Join(ErrUndoUnavailable, previewErr)
		}
		if preview.LinkCount > 0 || preview.Partial {
			copied := preview
			return UndoReport{EntryID: entry.ID, Kind: entry.Kind, PreviousPath: entry.NewPath,
				Conflict: &UndoConflict{Kind: "delete_risk", Path: entry.NewPath,
					Message: "На копию есть ссылки или проверка неполная. Удалить её в корзину?"},
				DeletePreview: &copied}, nil
		}
		delete(w.deletePlans, preview.PlanID)
	}
	if _, err := w.deleteInternal(ctx, current.ID, false, false); err != nil {
		return UndoReport{}, errors.Join(ErrUndoUnavailable, err)
	}
	w.removeJournalEntry(entry.ID)
	return UndoReport{EntryID: entry.ID, Kind: entry.Kind, PreviousPath: entry.NewPath,
		Links: LinkReport{Updated: []string{}, Skipped: []SkippedSource{}}}, nil
}

func (w *Workspace) nodeRevision(node Node) (string, error) {
	_, dir, info, err := w.operationRoot(node.ID)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	counter := 0
	return w.revisionEntry(dir, path.Base(node.Path), info, &counter)
}

func (w *Workspace) revisionEntry(dir *platform.Directory, name string, info platform.Info, counter *int) (string, error) {
	if info.Directory {
		child, err := dir.OpenChild(name, info.ID)
		if err != nil {
			return "", err
		}
		defer child.Close()
		entries, err := child.Entries()
		if err != nil {
			return "", err
		}
		sortEntries(entries)
		hasher := sha256.New()
		for _, entry := range entries {
			if *counter >= deleteWalkLimit {
				return "", ErrTargetLimit
			}
			*counter++
			childInfo, err := child.Stat(entry.Name())
			if err != nil {
				return "", err
			}
			childRev, err := w.revisionEntry(child, entry.Name(), childInfo, counter)
			if err != nil {
				return "", err
			}
			if childInfo.Directory {
				fmt.Fprintf(hasher, "D\x00%s\x00%s\x00", entry.Name(), childRev)
			} else {
				fmt.Fprintf(hasher, "F\x00%s\x00%s\x00", entry.Name(), childRev)
			}
		}
		return "sha256:" + hex.EncodeToString(hasher.Sum(nil)), nil
	}
	file, meta, err := dir.OpenFile(name)
	if err != nil {
		return "", err
	}
	if meta.ID != info.ID {
		_ = file.Close()
		return "", ErrStaleNode
	}
	limit := copyLimit(name)
	data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return "", err
	}
	if int64(len(data)) > limit {
		return "", ErrExceeded
	}
	return revision(data), nil
}

func (w *Workspace) pathOccupied(relative string) (bool, error) {
	dir, err := w.directory(path.Dir(relative))
	if err != nil {
		return false, err
	}
	defer dir.Close()
	if _, err := dir.Stat(path.Base(relative)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (w *Workspace) freePath(relative string, directory bool) (string, error) {
	parentRel := path.Dir(relative)
	dir, err := w.directory(parentRel)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	name, err := nextFreeName(dir, path.Base(relative), directory)
	if err != nil {
		return "", err
	}
	return path.Join(parentRel, name), nil
}

func (w *Workspace) fileRevision(relative string) (string, error) {
	dir, err := w.directory(path.Dir(relative))
	if err != nil {
		return "", err
	}
	defer dir.Close()
	raw, _, err := boundedRead(dir, path.Base(relative), MaxText)
	if err != nil {
		return "", err
	}
	return revision(raw), nil
}

func (w *Workspace) captureLinkSources(updated []string, pairs []pathPair) map[string]string {
	if len(updated) == 0 {
		return nil
	}
	result := make(map[string]string, len(updated))
	for _, source := range updated {
		current := source
		for _, pair := range pairs {
			if strings.EqualFold(pair.old, source) {
				current = pair.new
				break
			}
		}
		if rev, err := w.fileRevision(current); err == nil {
			result[strings.ToLower(current)] = rev
		}
	}
	return result
}
