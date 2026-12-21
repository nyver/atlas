package app

import (
	"unicode/utf8"

	"atlas/internal/document"
	"atlas/internal/vault"
)

type TOCRequest struct {
	SessionRef
	Text string `json:"text"`
}

func (a *App) DocumentTOC(req TOCRequest) Result[document.TOCResult] {
	return within(a, req.SessionRef, func(s *active) (document.TOCResult, error) {
		if len(req.Text) > vault.MaxText || !utf8.ValidString(req.Text) {
			return document.TOCResult{}, vault.ErrExceeded
		}
		return document.UpdateTableOfContents(req.Text), nil
	})
}
