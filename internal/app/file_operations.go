package app

import (
	"atlas/internal/vault"
)

type NodeRequest struct {
	SessionRef
	NodeID    string                 `json:"nodeId"`
	Permanent bool                   `json:"permanent,omitempty"`
	Buffers   []vault.OpenNoteBuffer `json:"buffers,omitempty"`
}

type DeleteNodeRequest struct {
	SessionRef
	vault.DeleteInput
	PlanID     string                 `json:"planId,omitempty"`
	AcceptRisk bool                   `json:"acceptRisk,omitempty"`
	Buffers    []vault.OpenNoteBuffer `json:"buffers,omitempty"`
}

type RenameNodeRequest struct {
	SessionRef
	vault.RenameInput
}

type MoveNodeRequest struct {
	SessionRef
	vault.MoveInput
}

type CopyNodeRequest struct {
	SessionRef
	vault.CopyInput
}

type DuplicateNodeRequest struct {
	SessionRef
	vault.DuplicateInput
}

type MovePreviewRequest struct {
	SessionRef
	vault.MovePreviewInput
}

type UndoOperationRequest struct {
	SessionRef
	vault.UndoInput
}

func (a *App) DeletePreview(req NodeRequest) Result[vault.DeletePreview] {
	return within(a, req.SessionRef, func(s *active) (vault.DeletePreview, error) {
		return s.vault.DeletePreviewWith(s.ctx, vault.DeletePreviewInput{
			NodeID: req.NodeID, Permanent: req.Permanent, Buffers: req.Buffers,
		})
	})
}

func (a *App) DeleteNode(req DeleteNodeRequest) Result[vault.DeleteReport] {
	return within(a, req.SessionRef, func(s *active) (vault.DeleteReport, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.DeleteReport{}, err
		}
		node, nodeErr := s.vault.Registered(req.NodeID)
		report, err := s.vault.DeleteConfirmed(s.ctx, vault.DeleteConfirmedInput{
			DeleteInput: req.DeleteInput, PlanID: req.PlanID, AcceptRisk: req.AcceptRisk, Buffers: req.Buffers,
		})
		s.invalidateAttachmentScanLocked()
		if nodeErr == nil {
			if s.index != nil {
				s.index.Notify(node.Path)
			}
			if err == nil {
				a.scheduleVaultAutoCommit(s, node.Path, node.Path)
			}
		}
		return report, err
	})
}

func (a *App) RenameNode(req RenameNodeRequest) Result[vault.MoveResult] {
	return within(a, req.SessionRef, func(s *active) (vault.MoveResult, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.MoveResult{}, err
		}
		node, nodeErr := s.vault.Registered(req.NodeID)
		result, err := s.vault.Rename(s.ctx, req.RenameInput)
		s.invalidateAttachmentScanLocked()
		if nodeErr == nil {
			a.notifyMove(s, node.Path, result, err)
			if err == nil {
				roots := append([]string{node.Path, result.Node.Path}, result.Links.Updated...)
				a.scheduleVaultAutoCommit(s, result.Node.Path, roots...)
			}
		}
		return result, err
	})
}

func (a *App) MoveNode(req MoveNodeRequest) Result[vault.MoveResult] {
	return within(a, req.SessionRef, func(s *active) (vault.MoveResult, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.MoveResult{}, err
		}
		node, nodeErr := s.vault.Registered(req.NodeID)
		result, err := s.vault.Move(s.ctx, req.MoveInput)
		s.invalidateAttachmentScanLocked()
		if nodeErr == nil {
			a.notifyMove(s, node.Path, result, err)
			if err == nil {
				roots := append([]string{node.Path, result.Node.Path}, result.Links.Updated...)
				a.scheduleVaultAutoCommit(s, result.Node.Path, roots...)
			}
		}
		return result, err
	})
}

func (a *App) CopyNode(req CopyNodeRequest) Result[vault.CopyResult] {
	return within(a, req.SessionRef, func(s *active) (vault.CopyResult, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.CopyResult{}, err
		}
		result, err := s.vault.Copy(s.ctx, req.CopyInput)
		s.invalidateAttachmentScanLocked()
		if err == nil {
			if s.index != nil {
				s.index.Notify(result.Node.Path)
			}
			a.scheduleVaultAutoCommit(s, result.Node.Path, result.Node.Path)
		}
		return result, err
	})
}

func (a *App) DuplicateNode(req DuplicateNodeRequest) Result[vault.CopyResult] {
	return within(a, req.SessionRef, func(s *active) (vault.CopyResult, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.CopyResult{}, err
		}
		result, err := s.vault.Duplicate(s.ctx, req.DuplicateInput)
		s.invalidateAttachmentScanLocked()
		if err == nil {
			if s.index != nil {
				s.index.Notify(result.Node.Path)
			}
			a.scheduleVaultAutoCommit(s, result.Node.Path, result.Node.Path)
		}
		return result, err
	})
}

func (a *App) MovePreview(req MovePreviewRequest) Result[vault.MovePreview] {
	return within(a, req.SessionRef, func(s *active) (vault.MovePreview, error) {
		return s.vault.MovePreview(req.MovePreviewInput)
	})
}

func (a *App) OperationsJournal(ref SessionRef) Result[[]vault.JournalEntry] {
	return within(a, ref, func(s *active) ([]vault.JournalEntry, error) {
		return s.vault.Journal(), nil
	})
}

func (a *App) UndoLastOperation(req UndoOperationRequest) Result[vault.UndoReport] {
	return within(a, req.SessionRef, func(s *active) (vault.UndoReport, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.UndoReport{}, err
		}
		report, err := s.vault.UndoLast(s.ctx, req.UndoInput)
		s.invalidateAttachmentScanLocked()
		a.notifyUndo(s, report, err)
		if err == nil {
			a.scheduleUndoAutoCommit(s, report)
		}
		return report, err
	})
}

func (a *App) UndoOperation(req UndoOperationRequest) Result[vault.UndoReport] {
	return within(a, req.SessionRef, func(s *active) (vault.UndoReport, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.UndoReport{}, err
		}
		report, err := s.vault.UndoEntry(s.ctx, req.UndoInput)
		s.invalidateAttachmentScanLocked()
		a.notifyUndo(s, report, err)
		if err == nil {
			a.scheduleUndoAutoCommit(s, report)
		}
		return report, err
	})
}

func (a *App) scheduleUndoAutoCommit(s *active, report vault.UndoReport) {
	if report.Conflict != nil {
		return
	}
	primary := report.Path
	var roots []string
	switch report.Kind {
	case "delete":
		if report.Path != "" {
			roots = append(roots, report.Path)
		}
	case "copy":
		if report.PreviousPath != "" {
			roots = append(roots, report.PreviousPath)
			primary = report.PreviousPath
		}
	case "refactor":
		roots = append(roots, report.Files...)
		roots = append(roots, report.Removed...)
		if primary == "" && len(report.Files) > 0 {
			primary = report.Files[0]
		}
		if primary == "" && len(report.Removed) > 0 {
			primary = report.Removed[0]
		}
	default:
		if report.PreviousPath != "" {
			roots = append(roots, report.PreviousPath)
		}
		if report.Path != "" {
			roots = append(roots, report.Path)
		}
		roots = append(roots, report.Links.Updated...)
	}
	if primary == "" {
		primary = report.PreviousPath
	}
	if primary == "" || len(roots) == 0 {
		return
	}
	a.scheduleVaultAutoCommit(s, primary, roots...)
}

func (a *App) notifyUndo(s *active, report vault.UndoReport, err error) {
	if s.index == nil || err != nil {
		return
	}
	if report.PreviousPath != "" {
		s.index.Notify(report.PreviousPath)
	}
	if report.Path != "" {
		s.index.Notify(report.Path)
	}
	for _, source := range report.Links.Updated {
		s.index.Notify(source)
	}
	for _, source := range report.Files {
		s.index.Notify(source)
	}
	for _, removed := range report.Removed {
		s.index.Notify(removed)
	}
}

// notifyMove reindexes the old path, the new path and every rewritten source.
func (a *App) notifyMove(s *active, oldPath string, result vault.MoveResult, err error) {
	if s.index == nil {
		return
	}
	s.index.Notify(oldPath)
	if err != nil {
		return
	}
	s.index.Notify(result.Node.Path)
	for _, source := range result.Links.Updated {
		s.index.Notify(source)
	}
}
