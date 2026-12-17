package app

import (
	"errors"

	"atlas/internal/assistant"
	"atlas/internal/session"
	"github.com/google/uuid"
)

var errForgetOpen = errors.New("profile is open")

type ForgetPreview struct {
	session.ForgetPreview
	ConfirmationID    string `json:"confirmationId"`
	CredentialsRemain bool   `json:"credentialsRemain"`
}

type ForgetRequest struct {
	VaultID        string `json:"vaultId"`
	ConfirmationID string `json:"confirmationId"`
}

type forgetApproval struct {
	id   string
	plan session.ForgetPlan
}

func (a *App) PreviewForget(req RecentRequest) Result[ForgetPreview] {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != nil && a.current.vault.VaultID == req.VaultID {
		return result(ForgetPreview{}, errForgetOpen)
	}
	plan, err := a.profiles.PreviewForget(a.ctx, req.VaultID)
	if err != nil {
		return result(ForgetPreview{}, err)
	}
	id := uuid.NewString()
	a.forget = &forgetApproval{id: id, plan: plan}
	credentials, err := assistant.NewProfiles("", req.VaultID).HasStoredSecrets()
	return result(ForgetPreview{ForgetPreview: plan.Preview, ConfirmationID: id,
		CredentialsRemain: credentials || err != nil}, nil)
}

func (a *App) CancelForget(req ForgetRequest) Result[Done] {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.matchesForget(req) {
		a.forget = nil
	}
	return result(Done{}, nil)
}

func (a *App) ForgetVault(req ForgetRequest) Result[session.ForgetResult] {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.matchesForget(req) {
		return result(session.ForgetResult{}, session.ErrForgetStale)
	}
	plan := a.forget.plan
	a.forget = nil
	if a.current != nil && a.current.vault.VaultID == req.VaultID {
		return result(session.ForgetResult{}, errForgetOpen)
	}
	value, err := a.profiles.Forget(a.ctx, plan, a.removeProfileSecrets)
	return result(value, err)
}

func (a *App) matchesForget(req ForgetRequest) bool {
	return a.forget != nil && a.forget.id == req.ConfirmationID && a.forget.plan.Preview.VaultID == req.VaultID
}
