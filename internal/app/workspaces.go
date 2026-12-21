package app

import "atlas/internal/vault"

type NamedWorkspaceListRequest struct {
	SessionRef
}

type NamedWorkspaceSaveRequest struct {
	SessionRef
	Name             string       `json:"name"`
	ExpectedRevision string       `json:"expectedRevision,omitempty"`
	Layout           vault.Layout `json:"layout"`
}

type NamedWorkspaceOpenRequest struct {
	SessionRef
	Name string `json:"name"`
}

type NamedWorkspaceRenameRequest struct {
	SessionRef
	Name             string `json:"name"`
	NewName          string `json:"newName"`
	ExpectedRevision string `json:"expectedRevision"`
}

type NamedWorkspaceDeleteRequest struct {
	SessionRef
	Name             string `json:"name"`
	ExpectedRevision string `json:"expectedRevision"`
}

// NamedWorkspaces lists saved layouts of the current profile. Layouts are
// resolved against the current vault; missing paths are reported separately
// and the saved record itself is never rewritten on read.
func (a *App) NamedWorkspaces(ref SessionRef) Result[[]vault.NamedWorkspace] {
	return within(a, ref, func(s *active) ([]vault.NamedWorkspace, error) {
		list, err := s.vault.NamedWorkspaceList()
		if list == nil {
			list = []vault.NamedWorkspace{}
		}
		return list, err
	})
}

func (a *App) SaveNamedWorkspace(req NamedWorkspaceSaveRequest) Result[vault.NamedWorkspace] {
	return within(a, req.SessionRef, func(s *active) (vault.NamedWorkspace, error) {
		return s.vault.NamedWorkspaceSave(req.Name, req.Layout, req.ExpectedRevision)
	})
}

func (a *App) OpenNamedWorkspace(req NamedWorkspaceOpenRequest) Result[vault.NamedWorkspace] {
	return within(a, req.SessionRef, func(s *active) (vault.NamedWorkspace, error) {
		return s.vault.NamedWorkspaceOpen(req.Name)
	})
}

func (a *App) RenameNamedWorkspace(req NamedWorkspaceRenameRequest) Result[vault.NamedWorkspace] {
	return within(a, req.SessionRef, func(s *active) (vault.NamedWorkspace, error) {
		return s.vault.NamedWorkspaceRename(req.Name, req.NewName, req.ExpectedRevision)
	})
}

func (a *App) DeleteNamedWorkspace(req NamedWorkspaceDeleteRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		return Done{}, s.vault.NamedWorkspaceDelete(req.Name, req.ExpectedRevision)
	})
}
