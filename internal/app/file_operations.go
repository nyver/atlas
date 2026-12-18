package app

import (
	"atlas/internal/vault"
)

type NodeRequest struct {
	SessionRef
	NodeID string `json:"nodeId"`
}

type DeleteNodeRequest struct {
	SessionRef
	vault.DeleteInput
}

type RenameNodeRequest struct {
	SessionRef
	vault.RenameInput
}

type MoveNodeRequest struct {
	SessionRef
	vault.MoveInput
}

func (a *App) DeletePreview(req NodeRequest) Result[vault.DeletePreview] {
	return within(a, req.SessionRef, func(s *active) (vault.DeletePreview, error) {
		return s.vault.DeletePreview(req.NodeID)
	})
}

func (a *App) DeleteNode(req DeleteNodeRequest) Result[vault.DeleteReport] {
	return within(a, req.SessionRef, func(s *active) (vault.DeleteReport, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.DeleteReport{}, err
		}
		node, nodeErr := s.vault.Registered(req.NodeID)
		report, err := s.vault.Delete(s.ctx, req.DeleteInput)
		if s.index != nil && nodeErr == nil {
			s.index.Notify(node.Path)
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
		if nodeErr == nil {
			a.notifyMove(s, node.Path, result, err)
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
		if nodeErr == nil {
			a.notifyMove(s, node.Path, result, err)
		}
		return result, err
	})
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
