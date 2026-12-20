package exporter

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"

	"atlas/internal/render"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

const (
	defaultPlanTTL     = 30 * time.Minute
	defaultMaxPages    = 5000
	defaultMaxOutput   = int64(512 << 20)
	defaultMaxAsset    = int64(256 << 20)
	defaultMaxSiteText = 64 << 20
	maxRetainedTasks   = 512
)

type planRecord struct {
	planID           string
	kind             string // note, site
	format           string
	createdAt        time.Time
	expiresAt        time.Time
	snapshot         *snapshot
	rendererIdentity string
	resources        map[string]string
	notePath         string
	dirty            bool
	selection        SiteSelection
	destinationID    string
	destRecord       destinationRecord
	destView         DestinationView
	assets           map[string]*builtAsset
	exclusions       []Exclusion
	issues           []Issue
	summary          Summary
	htmlBytes        []byte
	siteFiles        map[string][]byte // relative path -> bytes for site output
	busy             bool
	confirmTaskID    string
}

type taskRecord struct {
	snap   TaskSnapshot
	cancel context.CancelFunc
}

type Service struct {
	opts         Options
	ctx          context.Context
	cancel       context.CancelFunc
	mu           sync.Mutex
	confirmMu    sync.Mutex
	wg           sync.WaitGroup
	plans        map[string]*planRecord
	tasks        map[string]*taskRecord
	taskOrder    []string
	destinations map[string]destinationRecord
	closed       bool
	now          func() time.Time
	ttl          time.Duration
	maxPages     int
	maxOutput    int64
	maxAsset     int64
	maxSiteText  int
}

func NewService(parent context.Context, opts Options) *Service {
	if opts.Renderer == nil {
		opts.Renderer = NewDefaultRenderer(opts.Root, opts.ProfileDir)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	ttl := opts.PlanTTL
	if ttl <= 0 {
		ttl = defaultPlanTTL
	}
	maxPages := opts.MaxPages
	if maxPages <= 0 {
		maxPages = defaultMaxPages
	}
	maxOutput := opts.MaxOutputBytes
	if maxOutput <= 0 {
		maxOutput = defaultMaxOutput
	}
	maxAsset := opts.MaxAssetBytes
	if maxAsset <= 0 {
		maxAsset = defaultMaxAsset
	}
	maxSiteText := opts.MaxSiteText
	if maxSiteText <= 0 {
		maxSiteText = defaultMaxSiteText
	}
	ctx, cancel := context.WithCancel(parent)
	return &Service{opts: opts, ctx: ctx, cancel: cancel, plans: map[string]*planRecord{},
		tasks: map[string]*taskRecord{}, destinations: map[string]destinationRecord{},
		now: now, ttl: ttl, maxPages: maxPages, maxOutput: maxOutput, maxAsset: maxAsset, maxSiteText: maxSiteText}
}

func cancellationError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %w", ErrCancelled, err)
	}
	return nil
}

func (s *Service) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		s.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
	s.mu.Lock()
	s.plans = map[string]*planRecord{}
	s.tasks = map[string]*taskRecord{}
	s.destinations = map[string]destinationRecord{}
	s.mu.Unlock()
}

func (s *Service) setProgress(taskID, phase string, done, total int, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if task := s.tasks[taskID]; task != nil && task.snap.State == StateRunning {
		task.snap.Phase = phase
		task.snap.Done = done
		task.snap.Total = total
		task.snap.Message = message
	}
}

func (s *Service) startTask(kind string, run func(ctx context.Context, taskID string) (*Plan, *WriteResult, error)) (TaskSnapshot, error) {
	s.mu.Lock()
	if s.closed || s.ctx.Err() != nil {
		s.mu.Unlock()
		return TaskSnapshot{}, ErrCancelled
	}
	id := uuid.NewString()
	ctx, cancel := context.WithCancel(s.ctx)
	phase := "queued"
	switch kind {
	case TaskPrepareNote, TaskPrepareSite:
		phase = "scan"
	case TaskRetry:
		phase = "scan"
	case TaskWrite:
		phase = "write"
	case TaskPrint:
		phase = "print"
	}
	record := &taskRecord{snap: TaskSnapshot{ID: id, Kind: kind, State: StateRunning, Phase: phase}, cancel: cancel}
	s.tasks[id] = record
	s.taskOrder = append(s.taskOrder, id)
	s.pruneTasksLocked()
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		defer cancel()
		var plan *Plan
		var result *WriteResult
		var err error
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					err = fmt.Errorf("export task failed: %v", recovered)
				}
			}()
			plan, result, err = run(ctx, id)
		}()
		s.mu.Lock()
		task := s.tasks[id]
		if task != nil {
			snap := task.snap
			snap.Plan = plan
			snap.Result = result
			snap.Err = err
			if err != nil {
				if errors.Is(err, ErrUncertainPublish) {
					snap.State = StateUncertain
				} else if errors.Is(err, ErrCancelled) || errors.Is(err, context.Canceled) {
					snap.State = StateCancelled
				} else {
					snap.State = StateFailed
				}
			} else if result != nil && result.Status == StateUncertain {
				snap.State = StateUncertain
			} else {
				snap.State = StateCompleted
			}
			snap.Phase = "done"
			task.snap = snap
		}
		s.mu.Unlock()
	}()
	s.mu.Lock()
	snapshot := record.snap
	s.mu.Unlock()
	return snapshot, nil
}

func (s *Service) pruneTasksLocked() {
	if len(s.taskOrder) <= maxRetainedTasks {
		return
	}
	remove := map[string]bool{}
	for _, id := range s.taskOrder {
		if len(s.taskOrder)-len(remove) <= maxRetainedTasks {
			break
		}
		task := s.tasks[id]
		if task == nil || task.snap.State == StateRunning || task.snap.Kind == TaskWrite || task.snap.Kind == TaskPrint {
			continue
		}
		remove[id] = true
	}
	if len(remove) == 0 {
		return
	}
	kept := s.taskOrder[:0]
	for _, id := range s.taskOrder {
		if remove[id] {
			delete(s.tasks, id)
			continue
		}
		kept = append(kept, id)
	}
	s.taskOrder = kept
}

func clonePlan(plan *Plan) *Plan {
	if plan == nil {
		return nil
	}
	out := *plan
	out.Summary.Documents = append([]DocumentSummary(nil), plan.Summary.Documents...)
	out.Summary.Assets = append([]AssetSummary(nil), plan.Summary.Assets...)
	for index := range out.Summary.Assets {
		out.Summary.Assets[index].UsedBy = append([]string(nil), plan.Summary.Assets[index].UsedBy...)
	}
	if plan.Summary.Assets == nil {
		out.Summary.Assets = []AssetSummary{}
	}
	if plan.Summary.Documents == nil {
		out.Summary.Documents = []DocumentSummary{}
	}
	out.Summary.Exclusions = append([]Exclusion(nil), plan.Summary.Exclusions...)
	if out.Summary.Exclusions == nil {
		out.Summary.Exclusions = []Exclusion{}
	}
	out.Summary.Warnings = append([]Warning(nil), plan.Summary.Warnings...)
	if out.Summary.Warnings == nil {
		out.Summary.Warnings = []Warning{}
	}
	out.Issues = append([]Issue(nil), plan.Issues...)
	if out.Issues == nil {
		out.Issues = []Issue{}
	}
	if plan.Destination != nil {
		dest := *plan.Destination
		out.Destination = &dest
	}
	return &out
}

func cloneSnapshotResult(snapshot TaskSnapshot) TaskSnapshot {
	out := snapshot
	out.Plan = clonePlan(snapshot.Plan)
	if snapshot.Result != nil {
		result := *snapshot.Result
		out.Result = &result
	}
	return out
}

func (s *Service) Task(id string) (TaskSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task := s.tasks[id]
	if task == nil {
		return TaskSnapshot{}, false
	}
	return cloneSnapshotResult(task.snap), true
}

func (s *Service) CancelTask(id string) bool {
	s.mu.Lock()
	task := s.tasks[id]
	s.mu.Unlock()
	if task == nil {
		return false
	}
	task.cancel()
	return true
}

func (s *Service) hasPending(issues []Issue) bool {
	for _, issue := range issues {
		if issue.Status == "pending" {
			return true
		}
	}
	return false
}

func cloneIssues(issues []Issue) []Issue {
	out := append([]Issue(nil), issues...)
	if out == nil {
		out = []Issue{}
	}
	return out
}

func cloneSummary(summary Summary) Summary {
	out := summary
	out.Documents = append([]DocumentSummary(nil), summary.Documents...)
	if out.Documents == nil {
		out.Documents = []DocumentSummary{}
	}
	out.Assets = append([]AssetSummary(nil), summary.Assets...)
	if out.Assets == nil {
		out.Assets = []AssetSummary{}
	}
	for index := range out.Assets {
		out.Assets[index].UsedBy = append([]string(nil), summary.Assets[index].UsedBy...)
	}
	out.Exclusions = append([]Exclusion(nil), summary.Exclusions...)
	if out.Exclusions == nil {
		out.Exclusions = []Exclusion{}
	}
	out.Warnings = append([]Warning(nil), summary.Warnings...)
	if out.Warnings == nil {
		out.Warnings = []Warning{}
	}
	return out
}

func (s *Service) planView(rec *planRecord) Plan {
	plan := Plan{ID: rec.planID, Kind: rec.kind, Format: rec.format, CreatedAt: rec.createdAt, ExpiresAt: rec.expiresAt,
		Summary: cloneSummary(rec.summary), Issues: cloneIssues(rec.issues)}
	if rec.destView.Kind != "" {
		dest := rec.destView
		plan.Destination = &dest
	}
	pending := s.hasPending(rec.issues)
	if pending {
		plan.State = PlanNeedsReview
	} else {
		plan.State = PlanReady
	}
	plan.Expired = s.now().After(rec.expiresAt)
	plan.CanConfirm = !pending && !plan.Expired
	return plan
}

func (s *Service) validateRecord(ctx context.Context, rec *planRecord) (*snapshot, error) {
	if s.now().After(rec.expiresAt) {
		return nil, ErrPlanUnavailable
	}
	fresh, err := scanVault(ctx, s.opts)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %w", ErrCancelled, err)
		}
		return nil, err
	}
	if err := fresh.checkIncomplete(); err != nil {
		return nil, err
	}
	if err := vault.PrivacyBlockingError(fresh.priv); err != nil {
		return nil, err
	}
	if fresh.priv.Fingerprint() != rec.snapshot.priv.Fingerprint() {
		return nil, ErrPlanStale
	}
	if fresh.fingerprint != rec.snapshot.fingerprint {
		return nil, ErrPlanStale
	}
	identity, err := s.opts.Renderer.Identity(ctx)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %w", ErrCancelled, err)
		}
		return nil, err
	}
	if identity != rec.rendererIdentity {
		return nil, ErrPlanStale
	}
	for relative, expected := range rec.resources {
		_, actual, err := fresh.readFile(ctx, relative, vault.MaxImage)
		if err != nil || actual != expected {
			return nil, ErrPlanStale
		}
	}
	if rec.destinationID != "" {
		parent, err := validateParent(ctx, s.opts.Root, s.opts.ProfileDir, rec.destRecord)
		if err != nil {
			return nil, err
		}
		parent.Close()
	}
	return fresh, nil
}

func (s *Service) validateNoteDestination(destinationID string) (destinationRecord, DestinationView, error) {
	record, ok := s.destinationFor(destinationID)
	if !ok || record.Kind != "file" {
		return destinationRecord{}, DestinationView{}, ErrDestinationChanged
	}
	return record, DestinationView{Kind: "file", Path: record.FilePath, Name: record.TargetName, Directory: record.ParentPath}, nil
}

func (s *Service) BeginNoteExport(filePath string, req NoteRequest) (TaskSnapshot, error) {
	if filePath == "" {
		return TaskSnapshot{}, vault.ErrStaleNode
	}
	switch req.Format {
	case FormatHTML, FormatPDF:
		if req.Destination == "" {
			return TaskSnapshot{}, ErrDestinationChanged
		}
	case FormatPrint:
		if req.Destination != "" {
			return TaskSnapshot{}, vault.ErrOperation
		}
	default:
		return TaskSnapshot{}, vault.ErrOperation
	}
	var destRecord destinationRecord
	var destView DestinationView
	if req.Format != FormatPrint {
		var err error
		destRecord, destView, err = s.validateNoteDestination(req.Destination)
		if err != nil {
			return TaskSnapshot{}, err
		}
	}
	dirty := req.Dirty || req.Unsaved
	return s.startTask(TaskPrepareNote, func(ctx context.Context, taskID string) (*Plan, *WriteResult, error) {
		s.setProgress(taskID, "scan", 0, 0, "Проверка состава и приватности")
		snap, err := scanVault(ctx, s.opts)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, nil, fmt.Errorf("%w: %w", ErrCancelled, err)
			}
			return nil, nil, err
		}
		if err := snap.checkIncomplete(); err != nil {
			return nil, nil, err
		}
		if err := vault.PrivacyBlockingError(snap.priv); err != nil {
			return nil, nil, err
		}
		identity, err := s.opts.Renderer.Identity(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, nil, fmt.Errorf("%w: %w", ErrCancelled, err)
			}
			return nil, nil, err
		}
		input := noteInput{path: filePath, format: req.Format, destinationID: req.Destination, dirty: dirty,
			destRecord: destRecord, destView: destView}
		s.setProgress(taskID, "build", 0, 1, "Подготовка заметки и иллюстраций")
		rec, err := s.prepareNoteRecord(ctx, taskID, input, snap, identity, nil)
		if err != nil {
			return nil, nil, err
		}
		s.mu.Lock()
		s.plans[rec.planID] = rec
		s.mu.Unlock()
		view := s.planView(rec)
		return &view, nil, nil
	})
}

type noteInput struct {
	path          string
	format        string
	destinationID string
	dirty         bool
	destRecord    destinationRecord
	destView      DestinationView
}

func (s *Service) prepareNoteRecord(ctx context.Context, taskID string, input noteInput, snap *snapshot, rendererIdentity string, reuse map[string]*builtAsset) (*planRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCancelled, err)
	}
	file := snap.files[lowerPath(input.path)]
	if file == nil || file.Kind != "note" {
		return nil, vault.ErrStaleNode
	}
	if file.Private || snap.priv.Covers(file.Path) {
		return nil, ErrPrivateTarget
	}
	if !file.Readable {
		return nil, vault.ErrStaleNode
	}
	raw, _, err := snap.readFile(ctx, file.Path, vault.MaxText)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %w", ErrCancelled, err)
		}
		return nil, err
	}
	annotator := newAnnotator(ctx, snap, s.opts.Renderer, s.opts, "note", reuse)
	doc, err := annotator.annotateDocument(file, raw, input.dirty)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%w: %w", ErrCancelled, err)
		}
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCancelled, err)
	}
	assets := annotator.assets
	var totalAsset int64
	for _, asset := range assets {
		totalAsset += int64(len(asset.Data))
	}
	if totalAsset > s.maxAsset {
		return nil, ErrLimit
	}
	issues := annotator.sortedIssues()
	exclusions := annotator.sortedExclusions()
	summary := Summary{Documents: []DocumentSummary{{Path: file.Path, Title: doc.Title, Revision: file.Revision, Unsaved: input.dirty}},
		Assets: annotator.assetSummaries(), Exclusions: exclusions, Warnings: []Warning{}, Unsaved: input.dirty}
	if input.dirty {
		summary.Warnings = append(summary.Warnings, Warning{Code: "unsaved", Path: file.Path,
			Message: "В заметке есть несохранённые правки: подготовлена сохранённая версия файла."})
	}
	htmlBytes := standaloneHTML(doc.Title, doc, assets)
	if int64(len(htmlBytes)) > s.maxOutput {
		return nil, ErrLimit
	}
	resources := make(map[string]string, len(annotator.resources))
	for key, value := range annotator.resources {
		resources[key] = value
	}
	now := s.now()
	rec := &planRecord{planID: uuid.NewString(), kind: "note", format: input.format, createdAt: now,
		expiresAt: now.Add(s.ttl), snapshot: snap, rendererIdentity: rendererIdentity, resources: resources,
		notePath: file.Path, dirty: input.dirty, destinationID: input.destinationID, destRecord: input.destRecord,
		destView: input.destView, assets: assets, exclusions: exclusions, issues: issues, summary: summary,
		htmlBytes: htmlBytes}
	return rec, nil
}

func (s *Service) BeginSiteExport(selection SiteSelection, destinationID string) (TaskSnapshot, error) {
	if destinationID == "" {
		return TaskSnapshot{}, ErrDestinationChanged
	}
	record, ok := s.destinationFor(destinationID)
	if !ok || record.Kind != "folder" {
		return TaskSnapshot{}, ErrDestinationChanged
	}
	return s.startTask(TaskPrepareSite, func(ctx context.Context, taskID string) (*Plan, *WriteResult, error) {
		s.setProgress(taskID, "scan", 0, 0, "Проверка состава и приватности")
		snap, err := scanVault(ctx, s.opts)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, nil, fmt.Errorf("%w: %w", ErrCancelled, err)
			}
			return nil, nil, err
		}
		if err := snap.checkIncomplete(); err != nil {
			return nil, nil, err
		}
		if err := vault.PrivacyBlockingError(snap.priv); err != nil {
			return nil, nil, err
		}
		identity, err := s.opts.Renderer.Identity(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, nil, fmt.Errorf("%w: %w", ErrCancelled, err)
			}
			return nil, nil, err
		}
		s.setProgress(taskID, "build", 0, 1, "Сборка страниц и ресурсов")
		rec, err := s.prepareSiteRecord(ctx, taskID, selection, destinationID, record, identity, snap, nil)
		if err != nil {
			return nil, nil, err
		}
		s.mu.Lock()
		s.plans[rec.planID] = rec
		s.mu.Unlock()
		view := s.planView(rec)
		return &view, nil, nil
	})
}

func (s *Service) clearBusy(rec *planRecord) {
	s.mu.Lock()
	if rec.busy {
		rec.busy = false
	}
	s.mu.Unlock()
}

func (s *Service) RetryPlan(planID string) (TaskSnapshot, error) {
	s.mu.Lock()
	rec := s.plans[planID]
	if rec == nil {
		s.mu.Unlock()
		return TaskSnapshot{}, ErrPlanUnavailable
	}
	if s.now().After(rec.expiresAt) {
		s.mu.Unlock()
		return TaskSnapshot{}, ErrPlanUnavailable
	}
	if rec.busy || rec.confirmTaskID != "" {
		s.mu.Unlock()
		return TaskSnapshot{}, ErrBusy
	}
	if !s.hasPending(rec.issues) {
		s.mu.Unlock()
		return TaskSnapshot{}, vault.ErrOperation
	}
	rec.busy = true
	kind := rec.kind
	s.mu.Unlock()
	task, err := s.startTask(TaskRetry, func(ctx context.Context, taskID string) (*Plan, *WriteResult, error) {
		s.setProgress(taskID, "scan", 0, 0, "Сверка плана")
		fresh, err := s.validateRecord(ctx, rec)
		if err != nil {
			s.clearBusy(rec)
			return nil, nil, err
		}
		var next *planRecord
		switch kind {
		case "note":
			input := noteInput{path: rec.notePath, format: rec.format, destinationID: rec.destinationID, dirty: rec.dirty,
				destRecord: rec.destRecord, destView: rec.destView}
			s.setProgress(taskID, "build", 0, 1, "Повторная подготовка иллюстраций")
			next, err = s.prepareNoteRecord(ctx, taskID, input, fresh, rec.rendererIdentity, rec.assets)
		case "site":
			s.setProgress(taskID, "build", 0, 1, "Повторная сборка сайта")
			next, err = s.prepareSiteRecord(ctx, taskID, rec.selection, rec.destinationID, rec.destRecord, rec.rendererIdentity, fresh, rec.assets)
		default:
			err = vault.ErrOperation
		}
		if err != nil {
			s.clearBusy(rec)
			return nil, nil, err
		}
		s.mu.Lock()
		if s.plans[planID] == rec {
			delete(s.plans, planID)
		}
		s.plans[next.planID] = next
		s.mu.Unlock()
		view := s.planView(next)
		return &view, nil, nil
	})
	if err != nil {
		s.clearBusy(rec)
		return TaskSnapshot{}, err
	}
	return task, nil
}

func (s *Service) SkipIssues(planID string, issueIDs []string) (*Plan, error) {
	if len(issueIDs) == 0 {
		return nil, vault.ErrOperation
	}
	wanted := map[string]bool{}
	for _, id := range issueIDs {
		if id == "" {
			return nil, vault.ErrOperation
		}
		wanted[id] = true
	}
	s.mu.Lock()
	rec := s.plans[planID]
	if rec == nil {
		s.mu.Unlock()
		return nil, ErrPlanUnavailable
	}
	if s.now().After(rec.expiresAt) {
		s.mu.Unlock()
		return nil, ErrPlanUnavailable
	}
	if rec.busy || rec.confirmTaskID != "" {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	found := map[string]bool{}
	for _, issue := range rec.issues {
		if issue.Status == "pending" && wanted[issue.ID] {
			found[issue.ID] = true
		}
	}
	if len(found) != len(wanted) {
		s.mu.Unlock()
		return nil, vault.ErrOperation
	}
	rec.busy = true
	s.mu.Unlock()
	cleanup := func() { s.clearBusy(rec) }
	if err := s.ctx.Err(); err != nil {
		cleanup()
		return nil, fmt.Errorf("%w: %w", ErrCancelled, err)
	}
	if _, err := s.validateRecord(s.ctx, rec); err != nil {
		cleanup()
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec.busy {
		rec.busy = false
	}
	clone := *rec
	clone.planID = uuid.NewString()
	clone.createdAt = s.now()
	clone.expiresAt = clone.createdAt.Add(s.ttl)
	clone.busy = false
	clone.confirmTaskID = ""
	clone.issues = cloneIssues(rec.issues)
	for index := range clone.issues {
		if clone.issues[index].Status == "pending" && wanted[clone.issues[index].ID] {
			clone.issues[index].Status = "skipped"
		}
	}
	clone.summary = cloneSummary(rec.summary)
	clone.assets = rec.assets
	clone.resources = rec.resources
	if s.plans[planID] == rec {
		delete(s.plans, planID)
	}
	s.plans[clone.planID] = &clone
	view := s.planView(&clone)
	return &view, nil
}

func copyTaskSnapshotLocked(s *Service, id string) (TaskSnapshot, bool) {
	task := s.tasks[id]
	if task == nil {
		return TaskSnapshot{}, false
	}
	return cloneSnapshotResult(task.snap), true
}

// Confirm is idempotent per plan: a repeated call returns the state of the
// original operation without writing or printing again.
func (s *Service) Confirm(planID string) (TaskSnapshot, error) {
	s.confirmMu.Lock()
	defer s.confirmMu.Unlock()
	s.mu.Lock()
	rec := s.plans[planID]
	if rec == nil {
		s.mu.Unlock()
		return TaskSnapshot{}, ErrPlanUnavailable
	}
	if s.now().After(rec.expiresAt) {
		s.mu.Unlock()
		return TaskSnapshot{}, ErrPlanUnavailable
	}
	if rec.confirmTaskID != "" {
		snapshot, ok := copyTaskSnapshotLocked(s, rec.confirmTaskID)
		s.mu.Unlock()
		if !ok {
			return TaskSnapshot{}, ErrPlanUnavailable
		}
		return snapshot, nil
	}
	if rec.busy {
		s.mu.Unlock()
		return TaskSnapshot{}, ErrBusy
	}
	if s.hasPending(rec.issues) {
		s.mu.Unlock()
		return TaskSnapshot{}, ErrIssuesPending
	}
	rec.busy = true
	kind := TaskWrite
	if rec.format == FormatPrint {
		kind = TaskPrint
	}
	s.mu.Unlock()
	cleanup := func() { s.clearBusy(rec) }
	if _, err := s.validateRecord(s.ctx, rec); err != nil {
		cleanup()
		return TaskSnapshot{}, err
	}
	task, err := s.startTask(kind, func(ctx context.Context, taskID string) (*Plan, *WriteResult, error) {
		return s.runConfirmTask(ctx, taskID, rec)
	})
	if err != nil {
		cleanup()
		return TaskSnapshot{}, err
	}
	s.mu.Lock()
	rec.confirmTaskID = task.ID
	rec.busy = false
	snapshot, ok := copyTaskSnapshotLocked(s, task.ID)
	s.mu.Unlock()
	if !ok {
		return task, nil
	}
	return snapshot, nil
}

func cancelledWriteResult(rec *planRecord) *WriteResult {
	kind := "file"
	if rec.format == FormatSite {
		kind = "folder"
	}
	if rec.format == FormatPrint {
		kind = "print"
	}
	return &WriteResult{Status: StateCancelled, Kind: kind, Message: "Операция отменена."}
}

func (s *Service) runConfirmTask(ctx context.Context, taskID string, rec *planRecord) (*Plan, *WriteResult, error) {
	fail := func(result *WriteResult, err error) (*Plan, *WriteResult, error) {
		if errors.Is(err, context.Canceled) || errors.Is(err, ErrCancelled) {
			if result == nil {
				result = cancelledWriteResult(rec)
			}
			return nil, result, err
		}
		return nil, result, err
	}

	if rec.format == FormatPrint {
		s.setProgress(taskID, "validate", 0, 1, "Сверка плана перед печатью")
		if _, err := s.validateRecord(ctx, rec); err != nil {
			return fail(nil, err)
		}
		if err := ctx.Err(); err != nil {
			return fail(nil, fmt.Errorf("%w: %w", ErrCancelled, err))
		}
		if s.opts.ShowPrint == nil {
			return fail(nil, ErrPrintUnavailable)
		}
		// The cancellation boundary for printing is hand-off to the system
		// dialog. Once the dialog is opened the command never re-sends a print
		// job and never claims that physical printing succeeded.
		state, err := s.opts.ShowPrint(ctx, rec.htmlBytes)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, ErrCancelled) {
				return fail(nil, fmt.Errorf("%w: %w", ErrCancelled, err))
			}
			if errors.Is(err, ErrPrintUnavailable) || errors.Is(err, render.ErrEngine) {
				return fail(nil, ErrPrintUnavailable)
			}
			return fail(nil, err)
		}
		if state == "" {
			state = "dialog_opened"
		}
		result := &WriteResult{Status: StateCompleted, Kind: "print", PrintState: state,
			Message: "Диалог печати открыт. Атлас не подтверждает физическую печать."}
		view := s.planView(rec)
		return &view, result, nil
	}

	data := rec.htmlBytes
	if rec.format == FormatPDF {
		s.setProgress(taskID, "pdf", 0, 1, "Создание PDF")
		if s.opts.ToPDF == nil {
			return fail(nil, ErrPDFUnavailable)
		}
		if err := ctx.Err(); err != nil {
			return fail(nil, fmt.Errorf("%w: %w", ErrCancelled, err))
		}
		pdf, err := s.opts.ToPDF(ctx, rec.htmlBytes)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, ErrCancelled) {
				return fail(nil, fmt.Errorf("%w: %w", ErrCancelled, err))
			}
			return fail(nil, err)
		}
		if len(pdf) < 5 || string(pdf[:5]) != "%PDF-" {
			return fail(nil, render.ErrFormat)
		}
		if int64(len(pdf)) > s.maxOutput {
			return fail(nil, ErrLimit)
		}
		data = pdf
	} else if rec.format != FormatHTML && rec.format != FormatSite {
		return fail(nil, vault.ErrOperation)
	}
	s.setProgress(taskID, "validate", 0, 1, "Сверка плана перед записью")
	if _, err := s.validateRecord(ctx, rec); err != nil {
		return fail(nil, err)
	}
	if err := ctx.Err(); err != nil {
		return fail(nil, fmt.Errorf("%w: %w", ErrCancelled, err))
	}
	s.setProgress(taskID, "write", 0, 1, "Запись результата")
	var result WriteResult
	var err error
	if rec.format == FormatSite {
		if err := validateSiteAddresses(rec.siteFiles); err != nil {
			return fail(nil, err)
		}
		result, err = publishTree(ctx, s.opts.Root, s.opts.ProfileDir, rec.destRecord, rec.siteFiles, s.maxOutput, s.opts.PublishHook)
	} else {
		result, err = publishFile(ctx, s.opts.Root, s.opts.ProfileDir, rec.destRecord, data, s.maxOutput, s.opts.PublishHook)
	}
	if err != nil {
		if errors.Is(err, ErrUncertainPublish) {
			copyResult := result
			return nil, &copyResult, err
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, ErrCancelled) {
			return fail(nil, fmt.Errorf("%w: %w", ErrCancelled, err))
		}
		if errors.Is(err, fs.ErrExist) {
			return fail(nil, fs.ErrExist)
		}
		return fail(nil, err)
	}
	copyResult := result
	view := s.planView(rec)
	return &view, &copyResult, nil
}

// SelectionNodes returns the directory/note catalogue for the site selection
// dialog. It is a bounded verified traversal without reading note bodies.
func (s *Service) SelectionNodes(ctx context.Context) ([]SelectionNode, error) {
	snap, err := scanVault(ctx, s.opts)
	if err != nil {
		return nil, err
	}
	nodes := snap.selectionNodes()
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].Path != nodes[j].Path {
			return strings.ToLower(nodes[i].Path) < strings.ToLower(nodes[j].Path)
		}
		return nodes[i].Kind < nodes[j].Kind
	})
	return nodes, nil
}
