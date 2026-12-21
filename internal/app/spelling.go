package app

import (
	"context"
	"errors"
	"unicode/utf8"

	"atlas/internal/document"
	"atlas/internal/spell"
	"atlas/internal/vault"
)

type MarkdownCheckRequest struct {
	SessionRef
	Text string `json:"text"`
}

type SpellCheckRequest struct {
	SessionRef
	Key      string `json:"key"`
	Version  int    `json:"version"`
	Text     string `json:"text"`
	Language string `json:"language,omitempty"`
}

type SpellCheckResponse struct {
	Key      string          `json:"key"`
	Version  int             `json:"version"`
	Findings []spell.Finding `json:"findings"`
}

type DictionaryWordRequest struct {
	SessionRef
	Word             string `json:"word"`
	ExpectedRevision string `json:"expectedRevision,omitempty"`
}

func validMarkdownText(text string) bool {
	return len(text) <= vault.MaxText && utf8.ValidString(text)
}

func (a *App) LintMarkdown(req MarkdownCheckRequest) Result[document.MarkdownCheck] {
	return within(a, req.SessionRef, func(s *active) (document.MarkdownCheck, error) {
		if !validMarkdownText(req.Text) {
			return document.MarkdownCheck{}, vault.ErrExceeded
		}
		return document.LintMarkdown(req.Text), nil
	})
}

func (a *App) FormatMarkdownView(req MarkdownCheckRequest) Result[document.MarkdownFormatView] {
	return within(a, req.SessionRef, func(s *active) (document.MarkdownFormatView, error) {
		if !validMarkdownText(req.Text) {
			return document.MarkdownFormatView{}, vault.ErrExceeded
		}
		return document.FormatMarkdown(req.Text), nil
	})
}

func (a *App) Dictionary(ref SessionRef) Result[vault.DictionaryCatalog] {
	return within(a, ref, func(s *active) (vault.DictionaryCatalog, error) {
		return s.vault.Dictionary()
	})
}

func (a *App) AddDictionaryWord(req DictionaryWordRequest) Result[vault.DictionaryCatalog] {
	return within(a, req.SessionRef, func(s *active) (vault.DictionaryCatalog, error) {
		return s.vault.AddDictionaryWord(req.Word, req.ExpectedRevision)
	})
}

func (a *App) RemoveDictionaryWord(req DictionaryWordRequest) Result[vault.DictionaryCatalog] {
	return within(a, req.SessionRef, func(s *active) (vault.DictionaryCatalog, error) {
		return s.vault.RemoveDictionaryWord(req.Word, req.ExpectedRevision)
	})
}

func (a *App) CheckSpelling(req SpellCheckRequest) Result[SpellCheckResponse] {
	a.mu.Lock()
	s := a.current
	session := req.SessionID
	if s == nil || s.id != session || s.ctx.Err() != nil {
		a.mu.Unlock()
		return result(SpellCheckResponse{}, errClosed)
	}
	service := s.spell
	vaultRef := s.vault
	ctx := s.ctx
	a.mu.Unlock()
	if len(req.Text) > vault.MaxText || !utf8.ValidString(req.Text) || len(req.Key) > 300 {
		return result(SpellCheckResponse{}, vault.ErrExceeded)
	}
	if service == nil {
		return result(SpellCheckResponse{}, spell.ErrDictionary)
	}
	catalog, err := vaultRef.Dictionary()
	if err != nil && !errors.Is(err, vault.ErrDictionaryProfile) {
		return result(SpellCheckResponse{}, err)
	}
	if errors.Is(err, vault.ErrDictionaryProfile) {
		return result(SpellCheckResponse{}, err)
	}
	checked, err := service.Check(ctx, req.Key, req.Text, req.Language, catalog.Words)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			if ctx.Err() != nil {
				return result(SpellCheckResponse{}, errClosed)
			}
			return result(SpellCheckResponse{}, errSpellCancelled)
		}
		return result(SpellCheckResponse{}, err)
	}
	if checked.Findings == nil {
		checked.Findings = []spell.Finding{}
	}
	return result(SpellCheckResponse{Key: req.Key, Version: req.Version, Findings: checked.Findings}, nil)
}
