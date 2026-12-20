package app

import (
	"context"
	"errors"
	"path"
	"strings"

	export "atlas/internal/export"
	"atlas/internal/render"
	"atlas/internal/vault"
)

func defaultExportPDF(ctx context.Context, html []byte) ([]byte, error) {
	data, err := render.ExportPDF(ctx, html)
	if err != nil {
		if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return nil, ctx.Err()
		}
		return nil, export.ErrPDFUnavailable
	}
	return data, nil
}

func defaultExportPrint(ctx context.Context, html []byte) (string, error) {
	state, err := render.ShowPrintDialog(ctx, html)
	if err != nil {
		if ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return "", ctx.Err()
		}
		return "", export.ErrPrintUnavailable
	}
	return state, nil
}

type PrivacyView struct {
	Revision    string               `json:"revision"`
	Folders     []vault.PrivacyEntry `json:"folders"`
	NeedsReview bool                 `json:"needsReview"`
	Configured  bool                 `json:"configured"`
}

func privacyView(state vault.PrivacyState) PrivacyView {
	folders := append([]vault.PrivacyEntry(nil), state.Folders...)
	if folders == nil {
		folders = []vault.PrivacyEntry{}
	}
	return PrivacyView{Revision: state.Revision, Folders: folders, NeedsReview: state.NeedsReview, Configured: state.Configured}
}

type AddPrivateFolderRequest struct {
	SessionRef
	FolderID         string `json:"folderId"`
	ExpectedRevision string `json:"expectedRevision"`
}

type RemovePrivateFolderRequest struct {
	SessionRef
	Path             string `json:"path"`
	ExpectedRevision string `json:"expectedRevision"`
}

type RebindPrivateFolderRequest struct {
	SessionRef
	Path             string `json:"path"`
	ExpectedRevision string `json:"expectedRevision"`
}

type ResetPrivacyRequest struct {
	SessionRef
	Confirm bool `json:"confirm"`
}

func validPrivacyRevision(revision string) bool {
	return len(revision) <= 128
}

func (a *App) PrivacySettings(ref SessionRef) Result[PrivacyView] {
	return within(a, ref, func(s *active) (PrivacyView, error) {
		state, err := s.vault.ReadPrivacy()
		if err != nil {
			return PrivacyView{}, err
		}
		return privacyView(state), nil
	})
}

func (a *App) AddPrivateFolder(req AddPrivateFolderRequest) Result[PrivacyView] {
	if !validOpaqueID(req.FolderID) || !validPrivacyRevision(req.ExpectedRevision) {
		return result(PrivacyView{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (PrivacyView, error) {
		state, err := s.vault.AddPrivateFolder(req.FolderID, req.ExpectedRevision)
		if err != nil {
			return PrivacyView{}, err
		}
		return privacyView(state), nil
	})
}

func (a *App) RemovePrivateFolder(req RemovePrivateFolderRequest) Result[PrivacyView] {
	if req.Path == "" || len(req.Path) > 1024 || !validPrivacyRevision(req.ExpectedRevision) {
		return result(PrivacyView{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (PrivacyView, error) {
		state, err := s.vault.RemovePrivateFolder(req.Path, req.ExpectedRevision)
		if err != nil {
			return PrivacyView{}, err
		}
		return privacyView(state), nil
	})
}

func (a *App) RebindPrivateFolder(req RebindPrivateFolderRequest) Result[PrivacyView] {
	if req.Path == "" || len(req.Path) > 1024 || !validPrivacyRevision(req.ExpectedRevision) {
		return result(PrivacyView{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (PrivacyView, error) {
		state, err := s.vault.RebindPrivateFolder(req.Path, req.ExpectedRevision)
		if err != nil {
			return PrivacyView{}, err
		}
		return privacyView(state), nil
	})
}

func (a *App) ResetPrivacy(req ResetPrivacyRequest) Result[PrivacyView] {
	return within(a, req.SessionRef, func(s *active) (PrivacyView, error) {
		state, err := s.vault.ResetPrivacy(req.Confirm)
		if err != nil {
			return PrivacyView{}, err
		}
		return privacyView(state), nil
	})
}

type ExportDestinationChoice struct {
	Cancelled     bool   `json:"cancelled"`
	DestinationID string `json:"destinationId,omitempty"`
	Path          string `json:"path,omitempty"`
	Name          string `json:"name,omitempty"`
	Directory     string `json:"directory,omitempty"`
}

type NoteExportDestinationRequest struct {
	SessionRef
	FileID string `json:"fileId"`
	Format string `json:"format"`
}

func (a *App) ChooseNoteExportDestination(req NoteExportDestinationRequest) Result[ExportDestinationChoice] {
	if !validOpaqueID(req.FileID) || (req.Format != export.FormatHTML && req.Format != export.FormatPDF) {
		return result(ExportDestinationChoice{}, vault.ErrOperation)
	}
	var defaultName string
	check := within(a, req.SessionRef, func(s *active) (Done, error) {
		node, err := s.vault.Registered(req.FileID)
		if err != nil {
			return Done{}, err
		}
		if node.Kind != "note" {
			return Done{}, vault.ErrUnsupported
		}
		stem := strings.TrimSuffix(node.Name, path.Ext(node.Name))
		if stem == "" {
			stem = "note"
		}
		if len([]rune(stem)) > 120 {
			stem = string([]rune(stem)[:120])
		}
		extension := ".html"
		if req.Format == export.FormatPDF {
			extension = ".pdf"
		}
		defaultName = stem + extension
		return Done{}, nil
	})
	if !check.OK {
		return Result[ExportDestinationChoice]{Error: check.Error}
	}
	a.dialogMu.Lock()
	target, err := a.dialogs.SaveExportFile(req.Format, defaultName)
	a.dialogMu.Unlock()
	if err != nil {
		return result(ExportDestinationChoice{}, errDialog)
	}
	if target == "" {
		return result(ExportDestinationChoice{Cancelled: true}, nil)
	}
	return within(a, req.SessionRef, func(s *active) (ExportDestinationChoice, error) {
		if s.exports == nil {
			return ExportDestinationChoice{}, errClosed
		}
		id, view, err := s.exports.RegisterFileDestination(target)
		if err != nil {
			return ExportDestinationChoice{}, err
		}
		return ExportDestinationChoice{DestinationID: id, Path: view.Path, Name: view.Name, Directory: view.Directory}, nil
	})
}

func (a *App) ChooseSiteExportDestination(ref SessionRef) Result[ExportDestinationChoice] {
	if check := within(a, ref, func(*active) (Done, error) { return Done{}, nil }); !check.OK {
		return Result[ExportDestinationChoice]{Error: check.Error}
	}
	a.dialogMu.Lock()
	parent, err := a.dialogs.ChooseExportDirectory()
	a.dialogMu.Unlock()
	if err != nil {
		return result(ExportDestinationChoice{}, errDialog)
	}
	if parent == "" {
		return result(ExportDestinationChoice{Cancelled: true}, nil)
	}
	return within(a, ref, func(s *active) (ExportDestinationChoice, error) {
		if s.exports == nil {
			return ExportDestinationChoice{}, errClosed
		}
		id, view, err := s.exports.RegisterFolderDestination(parent)
		if err != nil {
			return ExportDestinationChoice{}, err
		}
		return ExportDestinationChoice{DestinationID: id, Path: view.Path, Name: view.Name, Directory: view.Directory}, nil
	})
}

type ExportTaskView struct {
	ID      string              `json:"id"`
	Kind    string              `json:"kind"`
	State   string              `json:"state"`
	Phase   string              `json:"phase"`
	Done    int                 `json:"done"`
	Total   int                 `json:"total"`
	Message string              `json:"message"`
	Plan    *export.Plan        `json:"plan,omitempty"`
	Result  *export.WriteResult `json:"result,omitempty"`
	Error   *Failure            `json:"error,omitempty"`
}

func exportTaskView(snapshot export.TaskSnapshot) ExportTaskView {
	view := ExportTaskView{ID: snapshot.ID, Kind: snapshot.Kind, State: snapshot.State, Phase: snapshot.Phase,
		Done: snapshot.Done, Total: snapshot.Total, Message: snapshot.Message, Plan: snapshot.Plan, Result: snapshot.Result}
	if snapshot.Err != nil {
		view.Error = failurePtr(failureFor(snapshot.Err))
	}
	return view
}

type ExportNoteRequest struct {
	SessionRef
	FileID        string `json:"fileId"`
	Format        string `json:"format"`
	DestinationID string `json:"destinationId,omitempty"`
	Dirty         bool   `json:"dirty"`
}

func (a *App) BeginNoteExport(req ExportNoteRequest) Result[ExportTaskView] {
	if !validOpaqueID(req.FileID) {
		return result(ExportTaskView{}, vault.ErrOperation)
	}
	switch req.Format {
	case export.FormatHTML, export.FormatPDF:
		if !validOpaqueID(req.DestinationID) {
			return result(ExportTaskView{}, vault.ErrOperation)
		}
	case export.FormatPrint:
		if req.DestinationID != "" {
			return result(ExportTaskView{}, vault.ErrOperation)
		}
	default:
		return result(ExportTaskView{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (ExportTaskView, error) {
		if s.exports == nil {
			return ExportTaskView{}, errClosed
		}
		node, err := s.vault.Registered(req.FileID)
		if err != nil {
			return ExportTaskView{}, err
		}
		if node.Kind != "note" {
			return ExportTaskView{}, vault.ErrUnsupported
		}
		snapshot, err := s.exports.BeginNoteExport(node.Path, export.NoteRequest{Format: req.Format,
			Destination: req.DestinationID, Dirty: req.Dirty})
		if err != nil {
			return ExportTaskView{}, err
		}
		return exportTaskView(snapshot), nil
	})
}

type ExportSiteRequest struct {
	SessionRef
	Root           bool     `json:"root"`
	IncludeDirIDs  []string `json:"includeDirIds"`
	ExcludeDirIDs  []string `json:"excludeDirIds"`
	IncludeNoteIDs []string `json:"includeNoteIds"`
	ExcludeNoteIDs []string `json:"excludeNoteIds"`
	DestinationID  string   `json:"destinationId"`
}

func (a *App) BeginSiteExport(req ExportSiteRequest) Result[ExportTaskView] {
	if !validOpaqueID(req.DestinationID) {
		return result(ExportTaskView{}, vault.ErrOperation)
	}
	lists := [][]string{req.IncludeDirIDs, req.ExcludeDirIDs, req.IncludeNoteIDs, req.ExcludeNoteIDs}
	for _, list := range lists {
		if len(list) > 5000 {
			return result(ExportTaskView{}, vault.ErrExceeded)
		}
		for _, id := range list {
			if !validOpaqueID(id) {
				return result(ExportTaskView{}, vault.ErrOperation)
			}
		}
	}
	return within(a, req.SessionRef, func(s *active) (ExportTaskView, error) {
		if s.exports == nil {
			return ExportTaskView{}, errClosed
		}
		selection := export.SiteSelection{Root: req.Root}
		resolveDir := func(ids []string, include bool) ([]string, error) {
			paths := make([]string, 0, len(ids))
			for _, id := range ids {
				node, err := s.vault.Registered(id)
				if err != nil {
					return nil, err
				}
				if node.Kind != "directory" {
					return nil, vault.ErrStaleNode
				}
				if node.Path == "." {
					if include {
						selection.Root = true
						continue
					}
					return nil, vault.ErrOperation
				}
				paths = append(paths, node.Path)
			}
			return paths, nil
		}
		includeDirs, err := resolveDir(req.IncludeDirIDs, true)
		if err != nil {
			return ExportTaskView{}, err
		}
		excludeDirs, err := resolveDir(req.ExcludeDirIDs, false)
		if err != nil {
			return ExportTaskView{}, err
		}
		resolveNotes := func(ids []string) ([]string, error) {
			paths := make([]string, 0, len(ids))
			for _, id := range ids {
				node, err := s.vault.Registered(id)
				if err != nil {
					return nil, err
				}
				if node.Kind != "note" {
					return nil, vault.ErrStaleNode
				}
				paths = append(paths, node.Path)
			}
			return paths, nil
		}
		includeNotes, err := resolveNotes(req.IncludeNoteIDs)
		if err != nil {
			return ExportTaskView{}, err
		}
		excludeNotes, err := resolveNotes(req.ExcludeNoteIDs)
		if err != nil {
			return ExportTaskView{}, err
		}
		selection.IncludeDirs, selection.ExcludeDirs = includeDirs, excludeDirs
		selection.IncludeNotes, selection.ExcludeNotes = includeNotes, excludeNotes
		snapshot, err := s.exports.BeginSiteExport(selection, req.DestinationID)
		if err != nil {
			return ExportTaskView{}, err
		}
		return exportTaskView(snapshot), nil
	})
}

type ExportTaskRequest struct {
	SessionRef
	TaskID string `json:"taskId"`
}

func (a *App) ExportTaskStatus(req ExportTaskRequest) Result[ExportTaskView] {
	if !validOpaqueID(req.TaskID) {
		return result(ExportTaskView{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (ExportTaskView, error) {
		if s.exports == nil {
			return ExportTaskView{}, errClosed
		}
		snapshot, ok := s.exports.Task(req.TaskID)
		if !ok {
			return ExportTaskView{}, export.ErrPlanUnavailable
		}
		return exportTaskView(snapshot), nil
	})
}

func (a *App) CancelExportTask(req ExportTaskRequest) Result[Done] {
	if !validOpaqueID(req.TaskID) {
		return result(Done{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		if s.exports == nil {
			return Done{}, errClosed
		}
		s.exports.CancelTask(req.TaskID)
		return Done{}, nil
	})
}

type ExportPlanRequest struct {
	SessionRef
	PlanID string `json:"planId"`
}

func (a *App) RetryExportPlan(req ExportPlanRequest) Result[ExportTaskView] {
	if !validOpaqueID(req.PlanID) {
		return result(ExportTaskView{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (ExportTaskView, error) {
		if s.exports == nil {
			return ExportTaskView{}, errClosed
		}
		snapshot, err := s.exports.RetryPlan(req.PlanID)
		if err != nil {
			return ExportTaskView{}, err
		}
		return exportTaskView(snapshot), nil
	})
}

type ExportSkipRequest struct {
	SessionRef
	PlanID   string   `json:"planId"`
	IssueIDs []string `json:"issueIds"`
}

func (a *App) SkipExportIssues(req ExportSkipRequest) Result[export.Plan] {
	if !validOpaqueID(req.PlanID) || len(req.IssueIDs) == 0 || len(req.IssueIDs) > 1000 {
		return result(export.Plan{}, vault.ErrOperation)
	}
	for _, id := range req.IssueIDs {
		if id == "" || len(id) > 128 {
			return result(export.Plan{}, vault.ErrOperation)
		}
	}
	return within(a, req.SessionRef, func(s *active) (export.Plan, error) {
		if s.exports == nil {
			return export.Plan{}, errClosed
		}
		plan, err := s.exports.SkipIssues(req.PlanID, req.IssueIDs)
		if err != nil {
			return export.Plan{}, err
		}
		return *plan, nil
	})
}

func (a *App) ConfirmExportPlan(req ExportPlanRequest) Result[ExportTaskView] {
	if !validOpaqueID(req.PlanID) {
		return result(ExportTaskView{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (ExportTaskView, error) {
		if s.exports == nil {
			return ExportTaskView{}, errClosed
		}
		snapshot, err := s.exports.Confirm(req.PlanID)
		if err != nil {
			return ExportTaskView{}, err
		}
		return exportTaskView(snapshot), nil
	})
}
