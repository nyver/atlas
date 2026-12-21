package app

import (
	"atlas/internal/vault"
)

type RefactorRecoveryRequest struct {
	SessionRef
	PlanID string `json:"planId"`
	Action string `json:"action"`
}

func (a *App) RefactorRecoveries(ref SessionRef) Result[[]vault.RefactorRecoveryView] {
	return within(a, ref, func(s *active) ([]vault.RefactorRecoveryView, error) {
		list := s.vault.RefactorRecoveries()
		if list == nil {
			list = []vault.RefactorRecoveryView{}
		}
		return list, nil
	})
}

func (a *App) RecoverRefactor(req RefactorRecoveryRequest) Result[vault.RefactorReport] {
	return within(a, req.SessionRef, func(s *active) (vault.RefactorReport, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.RefactorReport{}, err
		}
		report, err := s.vault.RecoverRefactor(s.ctx, req.PlanID, req.Action)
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
		if err == nil && report.State == "applied" {
			roots := append([]string(nil), report.Applied...)
			if len(roots) > 0 {
				a.scheduleVaultAutoCommit(s, roots[0], roots...)
			}
		}
		return report, err
	})
}
