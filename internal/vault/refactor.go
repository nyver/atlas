package vault

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

var (
	ErrPattern        = errors.New("invalid pattern")
	ErrProperty       = errors.New("invalid property")
	ErrLinkTarget     = errors.New("invalid link target")
	ErrRefactorBusy   = errors.New("refactor busy")
	ErrRefactorPlan   = errors.New("refactor plan unavailable")
	ErrRefactorFailed = errors.New("refactor failed")
)

const (
	RefactorReady       = "ready"
	RefactorUnavailable = "unavailable"

	ReasonBusy         = "busy"
	ReasonReadOnly     = "read_only"
	ReasonMissing      = "missing"
	ReasonConflict     = "conflict"
	ReasonAmbiguous    = "ambiguous"
	ReasonUnsupported  = "unsupported"
	ReasonOversized    = "oversized"
	ReasonNormalize    = "normalize"
	ReasonUnavailable  = "unavailable"
	ReasonExcluded     = "excluded"
	ReasonUnchanged    = "unchanged"
	ReasonBeforeResume = "before_resume"
)

// RefactorEdit replaces one normalized-text range. Old must match the bytes
// at Start:End when the plan revision is applied; New is the replacement.
type RefactorEdit struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

type RefactorFile struct {
	Path      string         `json:"path"`
	Revision  string         `json:"revision"`
	State     string         `json:"state"`
	Reason    string         `json:"reason,omitempty"`
	EditCount int            `json:"editCount"`
	Edits     []RefactorEdit `json:"edits,omitempty"`
}

type RefactorPlan struct {
	ID        string         `json:"id"`
	Operation string         `json:"operation"`
	Files     []RefactorFile `json:"files"`

	replan       func(path string, raw []byte, doc Document) ([]RefactorEdit, error)
	applied      map[string]appliedRefactorFile
	completed    bool
	recorded     bool
	keepPartial  bool
	failedReason string
}

type appliedRefactorFile struct {
	path           string
	beforeRaw      []byte
	beforeRevision string
	afterRevision  string
}

type RefactorOptions struct {
	Operation   string
	Exclude     []string
	KeepPartial bool
	Record      bool
}

type RefactorReport struct {
	PlanID     string          `json:"planId,omitempty"`
	Operation  string          `json:"operation"`
	State      string          `json:"state"`
	Applied    []string        `json:"applied"`
	Skipped    []SkippedSource `json:"skipped"`
	Failed     *SkippedSource  `json:"failed,omitempty"`
	RolledBack []string        `json:"rolledBack"`
}

type RefactorDiffPage struct {
	Path       string `json:"path"`
	Diff       string `json:"diff"`
	Offset     int    `json:"offset"`
	Limit      int    `json:"limit"`
	TotalLines int    `json:"totalLines"`
	NextOffset int    `json:"nextOffset"`
	More       bool   `json:"more"`
}

type refactorCandidate struct {
	path      string
	expected  string
	ambiguous bool
}

type refactorRead struct {
	node Node
	doc  Document
	raw  []byte
	meta platform.Info
}

func reasonForReadError(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, platform.ErrBoundary), errors.Is(err, ErrStaleNode):
		return ReasonMissing
	case errors.Is(err, fs.ErrPermission), errors.Is(err, ErrReadOnly):
		return ReasonReadOnly
	case errors.Is(err, ErrExceeded):
		return ReasonOversized
	case errors.Is(err, ErrConflict):
		return ReasonConflict
	case errors.Is(err, ErrBusy):
		return ReasonBusy
	case errors.Is(err, ErrUnsupported):
		return ReasonUnsupported
	case errors.Is(err, ErrNormalize):
		return ReasonNormalize
	default:
		return ReasonMissing
	}
}

func (w *Workspace) readRefactorFile(relative string) (refactorRead, string) {
	if !IndexPathAllowed(relative) {
		return refactorRead{}, ReasonMissing
	}
	node, err := w.lookup(relative)
	if err != nil {
		return refactorRead{}, reasonForReadError(err)
	}
	if !editable(node) {
		return refactorRead{}, ReasonUnsupported
	}
	if draftID, blocked := w.busyReason(relative); draftID != "" || blocked {
		return refactorRead{}, ReasonBusy
	}
	if node.ReadOnly {
		return refactorRead{}, ReasonReadOnly
	}
	dir, err := w.directory(path.Dir(relative))
	if err != nil {
		return refactorRead{}, reasonForReadError(err)
	}
	defer dir.Close()
	raw, meta, err := boundedRead(dir, path.Base(relative), MaxText)
	if err != nil {
		return refactorRead{}, reasonForReadError(err)
	}
	if meta.ReadOnly || meta.Links != 1 {
		return refactorRead{}, ReasonReadOnly
	}
	doc := document(node, raw)
	if doc.ReadOnly {
		if strings.Contains(doc.ReadOnlyReason, "UTF-8") {
			return refactorRead{}, ReasonUnsupported
		}
		return refactorRead{}, ReasonReadOnly
	}
	return refactorRead{node: node, doc: doc, raw: raw, meta: meta}, ""
}

func (w *Workspace) buildRefactorPlan(operation string, candidates []refactorCandidate,
	replan func(path string, raw []byte, doc Document) ([]RefactorEdit, error)) *RefactorPlan {
	plan := &RefactorPlan{ID: uuid.NewString(), Operation: operation, replan: replan,
		applied: make(map[string]appliedRefactorFile)}
	seen := make(map[string]int, len(candidates))
	ordered := make([]refactorCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		candidate.path = path.Clean(strings.ReplaceAll(candidate.path, "\\", "/"))
		key := strings.ToLower(candidate.path)
		if index, ok := seen[key]; ok {
			if candidate.ambiguous {
				ordered[index].ambiguous = true
			}
			if ordered[index].expected == "" {
				ordered[index].expected = candidate.expected
			}
			continue
		}
		seen[key] = len(ordered)
		ordered = append(ordered, candidate)
	}
	slices.SortFunc(ordered, func(a, b refactorCandidate) int {
		left, right := strings.ToLower(a.path), strings.ToLower(b.path)
		if left != right {
			return strings.Compare(left, right)
		}
		return strings.Compare(a.path, b.path)
	})
	plan.Files = make([]RefactorFile, 0, len(ordered))
	for _, candidate := range ordered {
		file := RefactorFile{Path: candidate.path, Revision: candidate.expected, State: RefactorUnavailable}
		if candidate.ambiguous {
			file.Reason = ReasonAmbiguous
			if read, reason := w.readRefactorFile(candidate.path); reason == "" {
				file.Revision = read.doc.Revision
			}
			plan.Files = append(plan.Files, file)
			continue
		}
		read, reason := w.readRefactorFile(candidate.path)
		if reason != "" {
			file.Reason = reason
			plan.Files = append(plan.Files, file)
			continue
		}
		file.Revision = read.doc.Revision
		if candidate.expected != "" && read.doc.Revision != candidate.expected {
			file.Reason = ReasonConflict
			plan.Files = append(plan.Files, file)
			continue
		}
		if read.doc.EOL == "MIXED" {
			file.Reason = ReasonNormalize
			plan.Files = append(plan.Files, file)
			continue
		}
		edits, err := replan(candidate.path, read.raw, read.doc)
		if err != nil {
			file.Reason = reasonForReadError(err)
			plan.Files = append(plan.Files, file)
			continue
		}
		edits = normalizeEdits(edits)
		if len(edits) == 0 {
			continue
		}
		if err := validateEdits(read.doc.Text, edits); err != nil {
			file.Reason = ReasonConflict
			plan.Files = append(plan.Files, file)
			continue
		}
		file.State = RefactorReady
		file.Edits = edits
		file.EditCount = len(edits)
		plan.Files = append(plan.Files, file)
	}
	return plan
}

func normalizeEdits(edits []RefactorEdit) []RefactorEdit {
	if len(edits) <= 1 {
		return edits
	}
	result := append([]RefactorEdit(nil), edits...)
	slices.SortStableFunc(result, func(a, b RefactorEdit) int {
		if a.Start != b.Start {
			return a.Start - b.Start
		}
		return a.End - b.End
	})
	return result
}

func validateEdits(text string, edits []RefactorEdit) error {
	previousEnd := 0
	for _, edit := range edits {
		if edit.Start < 0 || edit.End < edit.Start || edit.End > len(text) || edit.Start < previousEnd {
			return ErrConflict
		}
		if text[edit.Start:edit.End] != edit.Old {
			return ErrConflict
		}
		previousEnd = edit.End
	}
	return nil
}

func applyEdits(text string, edits []RefactorEdit) (string, error) {
	if len(edits) == 0 {
		return text, nil
	}
	var builder strings.Builder
	builder.Grow(len(text))
	cursor := 0
	previousEnd := 0
	for _, edit := range edits {
		if edit.Start < previousEnd || edit.Start < cursor || edit.End < edit.Start || edit.End > len(text) {
			return "", ErrConflict
		}
		if text[edit.Start:edit.End] != edit.Old {
			return "", ErrConflict
		}
		builder.WriteString(text[cursor:edit.Start])
		builder.WriteString(edit.New)
		cursor = edit.End
		previousEnd = edit.End
	}
	builder.WriteString(text[cursor:])
	return builder.String(), nil
}

func findPlanFile(plan *RefactorPlan, relative string) *RefactorFile {
	for i := range plan.Files {
		if strings.EqualFold(plan.Files[i].Path, relative) {
			return &plan.Files[i]
		}
	}
	return nil
}

func excludedSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[strings.ToLower(path.Clean(strings.ReplaceAll(value, "\\", "/")))] = struct{}{}
	}
	return result
}

func (w *Workspace) ApplyPlan(ctx context.Context, plan *RefactorPlan, opts RefactorOptions) (RefactorReport, error) {
	if plan == nil {
		return RefactorReport{}, ErrRefactorPlan
	}
	if !w.refactorMu.TryLock() {
		return RefactorReport{}, ErrRefactorBusy
	}
	defer w.refactorMu.Unlock()
	report := RefactorReport{PlanID: plan.ID, Operation: plan.Operation, State: "applied",
		Applied: []string{}, Skipped: []SkippedSource{}, RolledBack: []string{}}
	if plan.applied == nil {
		plan.applied = make(map[string]appliedRefactorFile)
	}
	if plan.completed {
		return report, nil
	}
	excluded := excludedSet(opts.Exclude)
	previous := make(map[string]struct{}, len(plan.applied))
	for key := range plan.applied {
		previous[key] = struct{}{}
	}
	var failure *SkippedSource
	var failureErr error
	for index := range plan.Files {
		file := &plan.Files[index]
		key := strings.ToLower(file.Path)
		if _, ok := excluded[key]; ok && file.State == RefactorReady {
			report.Skipped = append(report.Skipped, SkippedSource{Path: file.Path, Reason: ReasonExcluded})
			continue
		}
		if file.State != RefactorReady {
			reason := file.Reason
			if reason == "" {
				reason = ReasonUnavailable
			}
			report.Skipped = append(report.Skipped, SkippedSource{Path: file.Path, Reason: reason})
			continue
		}
		if _, ok := previous[key]; ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			failure = &SkippedSource{Path: file.Path, Reason: "cancelled"}
			failureErr = err
			break
		}
		applied, reason, err := w.applyRefactorFileWithPlan(plan, file, false)
		if reason != "" || err != nil {
			if reason == "" {
				reason = reasonForReadError(err)
			}
			if reason == ReasonUnchanged {
				report.Skipped = append(report.Skipped, SkippedSource{Path: file.Path, Reason: reason})
				continue
			}
			failure = &SkippedSource{Path: file.Path, Reason: reason}
			failureErr = err
			if failureErr == nil {
				failureErr = ErrRefactorFailed
			}
			break
		}
		if applied != nil {
			plan.applied[key] = *applied
			report.Applied = append(report.Applied, file.Path)
		} else {
			report.Skipped = append(report.Skipped, SkippedSource{Path: file.Path, Reason: ReasonUnchanged})
		}
	}
	if failure != nil {
		report.Failed = failure
		if opts.KeepPartial {
			report.State = "partial"
			plan.failedReason = failure.Reason
			return report, nil
		}
		rolled, rollbackErr := w.rollbackPlanFiles(ctx, plan, &report)
		report.RolledBack = append(report.RolledBack, rolled...)
		report.State = "rolled_back"
		if rollbackErr != nil {
			return report, errors.Join(fmt.Errorf("%w: %s: %w", ErrRefactorFailed, failure.Path, failureErr), rollbackErr)
		}
		return report, fmt.Errorf("%w: %s: %w", ErrRefactorFailed, failure.Path, failureErr)
	}
	if err := w.finishRefactorPlan(plan, opts, &report); err != nil {
		return report, err
	}
	return report, nil
}

func (w *Workspace) rollbackPlanFiles(ctx context.Context, plan *RefactorPlan, report *RefactorReport) ([]string, error) {
	order := make([]string, 0, len(plan.applied))
	for key := range plan.applied {
		order = append(order, key)
	}
	// Roll back in reverse plan order first, then any leftovers.
	slices.SortStableFunc(order, func(a, b string) int {
		return planIndex(plan, b) - planIndex(plan, a)
	})
	rolled := make([]string, 0, len(order))
	var firstErr error
	for _, key := range order {
		applied := plan.applied[key]
		if err := w.rollbackOne(applied); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		delete(plan.applied, key)
		rolled = append(rolled, applied.path)
	}
	if report != nil && len(rolled) > 0 {
		report.RolledBack = append(report.RolledBack, rolled...)
	}
	return rolled, firstErr
}

func planIndex(plan *RefactorPlan, key string) int {
	if plan == nil {
		return -1
	}
	for index, file := range plan.Files {
		if strings.EqualFold(file.Path, key) {
			return index
		}
	}
	return -1
}

func (w *Workspace) rollbackOne(applied appliedRefactorFile) error {
	read, reason := w.readRefactorFile(applied.path)
	if reason != "" {
		return fmt.Errorf("rollback %s: %s", applied.path, reason)
	}
	if read.doc.Revision != applied.afterRevision {
		return fmt.Errorf("rollback %s: %w", applied.path, ErrConflict)
	}
	dir, err := w.directory(path.Dir(applied.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := w.replaceVerified(dir, read.node, path.Base(applied.path), read.doc.Revision, applied.beforeRaw, read.meta.ID); err != nil {
		return err
	}
	return nil
}

func (w *Workspace) finishRefactorPlan(plan *RefactorPlan, opts RefactorOptions, report *RefactorReport) error {
	if opts.Record && !plan.recorded && len(plan.applied) > 0 {
		files := make([]string, 0, len(plan.applied))
		for _, file := range plan.Files {
			if _, ok := plan.applied[strings.ToLower(file.Path)]; ok {
				files = append(files, file.Path)
			}
		}
		if len(files) == 0 {
			for key := range plan.applied {
				files = append(files, plan.applied[key].path)
			}
		}
		slices.Sort(files)
		operation := plan.Operation
		if opts.Operation != "" {
			operation = opts.Operation
		}
		entry := newJournalEntry("refactor", fmt.Sprintf("%d файлов", len(files)), "", "", "note")
		entry.Operation = operation
		entry.FileCount = len(files)
		entry.Files = files
		entry.BeforeRevisions = make(map[string]string, len(files))
		entry.before = make(map[string][]byte, len(files))
		entry.afterRevisions = make(map[string]string, len(files))
		for _, relative := range files {
			applied := plan.applied[strings.ToLower(relative)]
			entry.BeforeRevisions[strings.ToLower(relative)] = applied.beforeRevision
			entry.before[strings.ToLower(relative)] = append([]byte(nil), applied.beforeRaw...)
			entry.afterRevisions[strings.ToLower(relative)] = applied.afterRevision
		}
		entry.OperationID = plan.ID
		w.addJournal(entry)
		plan.recorded = true
	}
	plan.completed = true
	report.State = "applied"
	return nil
}

func (w *Workspace) ResumePlan(ctx context.Context, plan *RefactorPlan, fromPath string, opts RefactorOptions) (RefactorReport, error) {
	if plan == nil {
		return RefactorReport{}, ErrRefactorPlan
	}
	if !w.refactorMu.TryLock() {
		return RefactorReport{}, ErrRefactorBusy
	}
	defer w.refactorMu.Unlock()
	if plan.completed {
		return RefactorReport{PlanID: plan.ID, Operation: plan.Operation, State: "applied",
			Applied: []string{}, Skipped: []SkippedSource{}, RolledBack: []string{}}, nil
	}
	if plan.applied == nil {
		plan.applied = make(map[string]appliedRefactorFile)
	}
	fromIndex := 0
	if fromPath != "" {
		fromIndex = -1
		for index, file := range plan.Files {
			if strings.EqualFold(file.Path, fromPath) {
				fromIndex = index
				break
			}
		}
		if fromIndex < 0 {
			return RefactorReport{}, fmt.Errorf("%w: unknown resume path", ErrRefactorPlan)
		}
	}
	report := RefactorReport{PlanID: plan.ID, Operation: plan.Operation, State: "applied",
		Applied: []string{}, Skipped: []SkippedSource{}, RolledBack: []string{}}
	for _, applied := range plan.applied {
		report.Applied = append(report.Applied, applied.path)
	}
	slices.Sort(report.Applied)
	excluded := excludedSet(opts.Exclude)
	previous := make(map[string]struct{}, len(plan.applied))
	for key := range plan.applied {
		previous[key] = struct{}{}
	}
	for index := range plan.Files {
		file := &plan.Files[index]
		key := strings.ToLower(file.Path)
		if index < fromIndex {
			if _, ok := previous[key]; !ok {
				report.Skipped = append(report.Skipped, SkippedSource{Path: file.Path, Reason: ReasonBeforeResume})
			}
			continue
		}
		if _, ok := previous[key]; ok {
			continue
		}
		if _, ok := excluded[key]; ok {
			report.Skipped = append(report.Skipped, SkippedSource{Path: file.Path, Reason: ReasonExcluded})
			continue
		}
		if err := ctx.Err(); err != nil {
			return report, err
		}
		applied, reason, err := w.applyRefactorFileWithPlan(plan, file, true)
		if err != nil {
			if reason == "" {
				reason = reasonForReadError(err)
			}
			report.Failed = &SkippedSource{Path: file.Path, Reason: reason}
			if opts.KeepPartial {
				report.State = "partial"
				return report, nil
			}
			rolled, rollbackErr := w.rollbackPlanFiles(ctx, plan, &report)
			report.RolledBack = append(report.RolledBack, rolled...)
			report.State = "rolled_back"
			if rollbackErr != nil {
				return report, errors.Join(err, rollbackErr)
			}
			return report, err
		}
		if reason != "" {
			report.Skipped = append(report.Skipped, SkippedSource{Path: file.Path, Reason: reason})
			continue
		}
		if applied != nil {
			plan.applied[key] = *applied
			report.Applied = append(report.Applied, file.Path)
		}
	}
	slices.Sort(report.Applied)
	if err := w.finishRefactorPlan(plan, opts, &report); err != nil {
		return report, err
	}
	return report, nil
}

func (w *Workspace) applyRefactorFileWithPlan(plan *RefactorPlan, file *RefactorFile, allowReplan bool) (*appliedRefactorFile, string, error) {
	read, reason := w.readRefactorFile(file.Path)
	if reason != "" {
		if allowReplan {
			return nil, reason, nil
		}
		return nil, reason, ErrRefactorFailed
	}
	if read.doc.EOL == "MIXED" {
		return nil, ReasonNormalize, nil
	}
	edits := file.Edits
	if read.doc.Revision != file.Revision || file.State != RefactorReady {
		if !allowReplan || plan.replan == nil {
			return nil, ReasonConflict, nil
		}
		replanned, err := plan.replan(file.Path, read.raw, read.doc)
		if err != nil {
			return nil, reasonForReadError(err), nil
		}
		edits = normalizeEdits(replanned)
		if len(edits) == 0 {
			return nil, ReasonUnchanged, nil
		}
		if err := validateEdits(read.doc.Text, edits); err != nil {
			return nil, ReasonConflict, nil
		}
	} else if err := validateEdits(read.doc.Text, edits); err != nil {
		return nil, ReasonConflict, nil
	}
	nextText, err := applyEdits(read.doc.Text, edits)
	if err != nil {
		return nil, ReasonConflict, nil
	}
	next, err := encode(read.doc, nextText, "", read.raw)
	if err != nil {
		return nil, reasonForReadError(err), nil
	}
	if revision(next) == read.doc.Revision {
		return nil, ReasonUnchanged, nil
	}
	dir, err := w.directory(path.Dir(file.Path))
	if err != nil {
		return nil, reasonForReadError(err), nil
	}
	defer dir.Close()
	if err := w.replaceVerified(dir, read.node, path.Base(file.Path), read.doc.Revision, next, read.meta.ID); err != nil {
		reason := "write_error"
		if errors.Is(err, ErrConflict) {
			reason = ReasonConflict
		}
		return nil, reason, err
	}
	return &appliedRefactorFile{path: file.Path, beforeRaw: append([]byte(nil), read.raw...),
		beforeRevision: read.doc.Revision, afterRevision: revision(next)}, "", nil
}

func (w *Workspace) RollbackPlan(ctx context.Context, plan *RefactorPlan) (RefactorReport, error) {
	if plan == nil {
		return RefactorReport{}, ErrRefactorPlan
	}
	if !w.refactorMu.TryLock() {
		return RefactorReport{}, ErrRefactorBusy
	}
	defer w.refactorMu.Unlock()
	report := RefactorReport{PlanID: plan.ID, Operation: plan.Operation, State: "rolled_back",
		Applied: []string{}, Skipped: []SkippedSource{}, RolledBack: []string{}}
	rolled, err := w.rollbackPlanFiles(ctx, plan, &report)
	report.RolledBack = rolled
	return report, err
}

// WaitRefactorIdle is a test helper; production calls remain serialized by
// the session bridge.
func (w *Workspace) WaitRefactorIdle(_ *RefactorPlan) {
	w.refactorMu.Lock()
	w.refactorMu.Unlock()
}

// PlanDiff renders the unified diff of one ready plan file from its compact
// edits, re-reading the file only when the current revision still matches.
func (w *Workspace) PlanFileDiff(plan *RefactorPlan, relative string) (string, error) {
	if plan == nil {
		return "", ErrRefactorPlan
	}
	file := findPlanFile(plan, relative)
	if file == nil {
		return "", ErrRefactorPlan
	}
	if file.State != RefactorReady {
		return "", nil
	}
	read, reason := w.readRefactorFile(file.Path)
	if reason != "" {
		return "", fmt.Errorf("%w: %s", ErrConflict, reason)
	}
	if read.doc.Revision != file.Revision {
		return "", ErrConflict
	}
	nextText, err := applyEdits(read.doc.Text, file.Edits)
	if err != nil {
		return "", err
	}
	if nextText == read.doc.Text {
		return "", nil
	}
	return unifiedDiff(file.Path, read.doc.Text, nextText), nil
}

func (w *Workspace) PlanDiffPage(plan *RefactorPlan, relative string, offset, limit int) (RefactorDiffPage, error) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 200
	}
	if limit > 2000 {
		limit = 2000
	}
	full, err := w.PlanFileDiff(plan, relative)
	if err != nil {
		return RefactorDiffPage{}, err
	}
	lines := []string{}
	if full != "" {
		lines = strings.Split(full, "\n")
	}
	page := RefactorDiffPage{Path: relative, Offset: offset, Limit: limit, TotalLines: len(lines)}
	if offset >= len(lines) {
		return page, nil
	}
	end := min(len(lines), offset+limit)
	page.Diff = strings.Join(lines[offset:end], "\n")
	page.NextOffset = end
	page.More = end < len(lines)
	return page, nil
}

type diffOperation struct {
	kind byte
	text string
}

func unifiedDiff(relative, oldText, newText string) string {
	oldLines := splitDiffLines(oldText)
	newLines := splitDiffLines(newText)
	ops := lineDiffOps(oldLines, newLines)
	if len(ops) == 0 {
		return ""
	}
	changed := make([]int, 0, len(ops))
	for index, op := range ops {
		if op.kind != ' ' {
			changed = append(changed, index)
		}
	}
	if len(changed) == 0 {
		return ""
	}
	type interval struct{ start, end int }
	const contextLines = 3
	intervals := []interval{}
	for _, at := range changed {
		start, end := max(0, at-contextLines), min(len(ops), at+contextLines+1)
		if len(intervals) > 0 && start <= intervals[len(intervals)-1].end {
			if end > intervals[len(intervals)-1].end {
				intervals[len(intervals)-1].end = end
			}
			continue
		}
		intervals = append(intervals, interval{start, end})
	}
	var out []string
	out = append(out, "diff --git a/"+relative+" b/"+relative, "--- a/"+relative, "+++ b/"+relative)
	oldAt, newAt := make([]int, len(ops)+1), make([]int, len(ops)+1)
	oldLine, newLine := 1, 1
	for index, op := range ops {
		oldAt[index], newAt[index] = oldLine, newLine
		switch op.kind {
		case ' ':
			oldLine++
			newLine++
		case '-':
			oldLine++
		case '+':
			newLine++
		}
	}
	oldAt[len(ops)], newAt[len(ops)] = oldLine, newLine
	for _, span := range intervals {
		oldCount, newCount := 0, 0
		for _, op := range ops[span.start:span.end] {
			switch op.kind {
			case ' ':
				oldCount++
				newCount++
			case '-':
				oldCount++
			case '+':
				newCount++
			}
		}
		oldStart, newStart := oldAt[span.start], newAt[span.start]
		if oldCount == 0 {
			oldStart--
		}
		if newCount == 0 {
			newStart--
		}
		out = append(out, fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, oldCount, newStart, newCount))
		for _, op := range ops[span.start:span.end] {
			out = append(out, string(op.kind)+op.text)
		}
	}
	return strings.Join(out, "\n")
}

func splitDiffLines(text string) []string {
	if text == "" {
		return []string{}
	}
	lines := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func lineDiffOps(oldLines, newLines []string) []diffOperation {
	n, m := len(oldLines), len(newLines)
	if n*m > 1_000_000 {
		ops := make([]diffOperation, 0, n+m)
		for _, line := range oldLines {
			ops = append(ops, diffOperation{'-', line})
		}
		for _, line := range newLines {
			ops = append(ops, diffOperation{'+', line})
		}
		return ops
	}
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	ops := make([]diffOperation, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case oldLines[i] == newLines[j]:
			ops = append(ops, diffOperation{' ', oldLines[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, diffOperation{'-', oldLines[i]})
			i++
		default:
			ops = append(ops, diffOperation{'+', newLines[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOperation{'-', oldLines[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOperation{'+', newLines[j]})
	}
	return ops
}

// UniquePlanFiles captures the plan's current file list for callers that need
// stable ordering without exposing private state.
func UniquePlanFiles(plan *RefactorPlan) []string {
	if plan == nil {
		return []string{}
	}
	files := make([]string, 0, len(plan.Files))
	for _, file := range plan.Files {
		files = append(files, file.Path)
	}
	return files
}
