package app

import "atlas/internal/vault"

type AutoSaveSettingsRequest struct {
	SessionRef
	Enabled      bool `json:"enabled"`
	DelaySeconds int  `json:"delaySeconds"`
}

func (a *App) AutoSaveSettings(ref SessionRef) Result[vault.AutoSaveSettings] {
	return within(a, ref, func(s *active) (vault.AutoSaveSettings, error) {
		return vault.ReadAutoSaveSettings(s.vault.DataDir)
	})
}

func (a *App) SetAutoSaveSettings(req AutoSaveSettingsRequest) Result[vault.AutoSaveSettings] {
	return within(a, req.SessionRef, func(s *active) (vault.AutoSaveSettings, error) {
		settings := vault.AutoSaveSettings{Enabled: req.Enabled, DelaySeconds: req.DelaySeconds}
		if err := vault.WriteAutoSaveSettings(s.vault.DataDir, settings); err != nil {
			return vault.AutoSaveSettings{}, err
		}
		return vault.ReadAutoSaveSettings(s.vault.DataDir)
	})
}
