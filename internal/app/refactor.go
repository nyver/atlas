package app

import (
	"context"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

type refactorPlanEntry struct {
	plan      *vault.RefactorPlan
	ctx       context.Context
	cancel    context.CancelFunc
	sessionID string
}

type RefactorFileView struct {
	Path      string `json:"path"`
	Revision  string `json:"revision"`
	State     string `json:"state"`
	Reason    string `json:"reason,omitempty"`
	EditCount int    `json:"editCount"`
}

type RefactorCreateView struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Revision string `json:"revision,omitempty"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
}

type RefactorPlanView struct {
	PlanID           string                `json:"planId"`
	Operation        string                `json:"operation"`
	Files            []RefactorFileView    `json:"files"`
	Create           *RefactorCreateView   `json:"create,omitempty"`
	Issues           []vault.RefactorIssue `json:"issues,omitempty"`
	TargetDir        string                `json:"targetDir,omitempty"`
	FileCount        int                   `json:"fileCount"`
	ReadyCount       int                   `json:"readyCount"`
	UnavailableCount int                   `json:"unavailableCount"`
	EditCount        int                   `json:"editCount"`
}

type RefactorFix struct {
	SourcePath string `json:"sourcePath"`
	Line       int    `json:"line"`
	Raw        string `json:"raw"`
	Wiki       bool   `json:"wiki,omitempty"`
	Relation   string `json:"relation,omitempty"`
	NewTarget  string `json:"newTarget"`
}

type RefactorPreviewRequest struct {
	SessionRef
	Operation   string              `json:"operation"`
	Pattern     string              `json:"pattern,omitempty"`
	Replacement string              `json:"replacement,omitempty"`
	OldTag      string              `json:"oldTag,omitempty"`
	NewTag      string              `json:"newTag,omitempty"`
	Path        string              `json:"path,omitempty"`
	HeadingLine int                 `json:"headingLine,omitempty"`
	OldHeading  string              `json:"oldHeading,omitempty"`
	NewHeading  string              `json:"newHeading,omitempty"`
	Paths       []string            `json:"paths,omitempty"`
	Property    string              `json:"property,omitempty"`
	Value       string              `json:"value,omitempty"`
	Remove      bool                `json:"remove,omitempty"`
	Fixes       []RefactorFix       `json:"fixes,omitempty"`
	NodeID      string              `json:"nodeId,omitempty"`
	TargetDirID string              `json:"targetDirId,omitempty"`
	Name        string              `json:"name,omitempty"`
	Start       int                 `json:"start,omitempty"`
	End         int                 `json:"end,omitempty"`
	Sources     []vault.MergeSource `json:"sources,omitempty"`
}

type RefactorDiffRequest struct {
	SessionRef
	PlanID string `json:"planId"`
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

type RefactorPlanRequest struct {
	SessionRef
	PlanID string `json:"planId"`
}

type RefactorApplyRequest struct {
	SessionRef
	PlanID  string   `json:"planId"`
	Exclude []string `json:"exclude,omitempty"`
}

type RefactorResumeRequest struct {
	SessionRef
	PlanID   string   `json:"planId"`
	FromPath string   `json:"fromPath,omitempty"`
	Exclude  []string `json:"exclude,omitempty"`
}

func (a *App) ensureRefactorPlans(s *active) map[string]*refactorPlanEntry {
	if s.refactorPlans == nil {
		s.refactorPlans = make(map[string]*refactorPlanEntry)
	}
	return s.refactorPlans
}

func refactorPlanView(planID string, plan *vault.RefactorPlan) RefactorPlanView {
	view := RefactorPlanView{PlanID: planID, Operation: plan.Operation, Files: make([]RefactorFileView, 0, len(plan.Files)),
		Issues: plan.Issues, TargetDir: plan.TargetDir}
	if view.Issues == nil {
		view.Issues = []vault.RefactorIssue{}
	}
	for _, file := range plan.Files {
		view.Files = append(view.Files, RefactorFileView{Path: file.Path, Revision: file.Revision,
			State: file.State, Reason: file.Reason, EditCount: file.EditCount})
		view.FileCount++
		view.EditCount += file.EditCount
		if file.State == vault.RefactorReady {
			view.ReadyCount++
		} else {
			view.UnavailableCount++
		}
	}
	if plan.Create != nil {
		view.Create = &RefactorCreateView{Path: plan.Create.Path, Content: plan.Create.Content,
			Revision: plan.Create.Revision, State: plan.Create.State, Reason: plan.Create.Reason}
		view.FileCount++
		view.EditCount++
		if plan.Create.State == vault.RefactorReady {
			view.ReadyCount++
		} else {
			view.UnavailableCount++
		}
	}
	return view
}

func (a *App) RefactorPreview(req RefactorPreviewRequest) Result[RefactorPlanView] {
	return within(a, req.SessionRef, func(s *active) (RefactorPlanView, error) {
		plans := a.ensureRefactorPlans(s)
		if len(plans) >= 64 {
			return RefactorPlanView{}, vault.ErrRefactorPlan
		}
		// The long-running plan identifier exists before any filesystem scan.
		planID := uuid.NewString()
		planCtx, cancel := context.WithCancel(s.ctx)
		fixes := make([]vault.BrokenLinkFix, 0, len(req.Fixes))
		for _, fix := range req.Fixes {
			fixes = append(fixes, vault.BrokenLinkFix{SourcePath: fix.SourcePath, Line: fix.Line, Raw: fix.Raw,
				Wiki: fix.Wiki, Relation: fix.Relation, NewTarget: fix.NewTarget})
		}
		plan, err := s.vault.PreviewRefactor(planCtx, vault.RefactorRequest{
			Operation: req.Operation, PlanID: planID, Pattern: req.Pattern, Replacement: req.Replacement,
			OldTag: req.OldTag, NewTag: req.NewTag, Path: req.Path, HeadingLine: req.HeadingLine,
			OldHeading: req.OldHeading, NewHeading: req.NewHeading, Paths: req.Paths,
			Property: req.Property, Value: req.Value, Remove: req.Remove, Fixes: fixes,
			NodeID: req.NodeID, TargetDirID: req.TargetDirID, Name: req.Name,
			Start: req.Start, End: req.End, Sources: req.Sources,
		})
		if err != nil {
			cancel()
			return RefactorPlanView{}, err
		}
		plan.ID = planID
		plans[planID] = &refactorPlanEntry{plan: plan, ctx: planCtx, cancel: cancel, sessionID: s.id}
		return refactorPlanView(planID, plan), nil
	})
}

func (a *App) RefactorDiff(req RefactorDiffRequest) Result[vault.RefactorDiffPage] {
	return within(a, req.SessionRef, func(s *active) (vault.RefactorDiffPage, error) {
		entry := s.refactorPlans[req.PlanID]
		if entry == nil || entry.sessionID != s.id {
			return vault.RefactorDiffPage{}, vault.ErrRefactorPlan
		}
		return s.vault.PlanDiffPage(entry.plan, req.Path, req.Offset, req.Limit)
	})
}

func (a *App) RefactorCancel(req RefactorPlanRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		entry := s.refactorPlans[req.PlanID]
		if entry == nil || entry.sessionID != s.id {
			return Done{}, vault.ErrRefactorPlan
		}
		delete(s.refactorPlans, req.PlanID)
		entry.cancel()
		return Done{}, nil
	})
}

func (a *App) RefactorApply(req RefactorApplyRequest) Result[vault.RefactorReport] {
	return within(a, req.SessionRef, func(s *active) (vault.RefactorReport, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.RefactorReport{}, err
		}
		entry := s.refactorPlans[req.PlanID]
		if entry == nil || entry.sessionID != s.id {
			return vault.RefactorReport{}, vault.ErrRefactorPlan
		}
		report, err := s.vault.ApplyPlan(entry.ctx, entry.plan, vault.RefactorOptions{
			Operation: entry.plan.Operation, Exclude: req.Exclude, KeepPartial: true, Record: true,
		})
		a.afterRefactorRun(s, entry, req.PlanID, report, err)
		return report, err
	})
}

func (a *App) RefactorResume(req RefactorResumeRequest) Result[vault.RefactorReport] {
	return within(a, req.SessionRef, func(s *active) (vault.RefactorReport, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.RefactorReport{}, err
		}
		entry := s.refactorPlans[req.PlanID]
		if entry == nil || entry.sessionID != s.id {
			return vault.RefactorReport{}, vault.ErrRefactorPlan
		}
		report, err := s.vault.ResumePlan(entry.ctx, entry.plan, req.FromPath, vault.RefactorOptions{
			Operation: entry.plan.Operation, Exclude: req.Exclude, KeepPartial: true, Record: true,
		})
		a.afterRefactorRun(s, entry, req.PlanID, report, err)
		return report, err
	})
}

func (a *App) RefactorRollback(req RefactorPlanRequest) Result[vault.RefactorReport] {
	return within(a, req.SessionRef, func(s *active) (vault.RefactorReport, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.RefactorReport{}, err
		}
		entry := s.refactorPlans[req.PlanID]
		if entry == nil || entry.sessionID != s.id {
			return vault.RefactorReport{}, vault.ErrRefactorPlan
		}
		report, err := s.vault.RollbackPlan(entry.ctx, entry.plan)
		if err == nil {
			delete(s.refactorPlans, req.PlanID)
			entry.cancel()
		}
		for _, changed := range report.RolledBack {
			if s.index != nil {
				s.index.Notify(changed)
			}
		}
		return report, err
	})
}

func (a *App) ListBrokenLinks(ref SessionRef) Result[[]vault.BrokenLink] {
	return within(a, ref, func(s *active) ([]vault.BrokenLink, error) {
		return s.vault.ListBrokenLinks(s.ctx)
	})
}

func (a *App) afterRefactorRun(s *active, entry *refactorPlanEntry, planID string, report vault.RefactorReport, err error) {
	s.invalidateAttachmentScanLocked()
	for _, changed := range report.Applied {
		if s.index != nil {
			s.index.Notify(changed)
		}
	}
	for _, changed := range report.RolledBack {
		if s.index != nil {
			s.index.Notify(changed)
		}
	}
	if err != nil || report.State != "applied" {
		return
	}
	if len(report.Applied) > 0 {
		roots := append([]string(nil), report.Applied...)
		a.scheduleVaultAutoCommit(s, report.Applied[0], roots...)
	}
	delete(s.refactorPlans, planID)
	entry.cancel()
}
