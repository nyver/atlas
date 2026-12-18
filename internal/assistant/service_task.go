package assistant

import (
	"slices"
	"strings"

	"atlas/internal/index"
)

// CommandView is a library entry with its availability reason. The reason is
// shown in the command list; unavailable commands are never launched.
type CommandView struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	Provider  string `json:"provider"`
	Mode      string `json:"mode"`
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
}

func (s *Service) Commands() ([]CommandView, error) {
	if s.commands == nil {
		return nil, index.ErrDisabled
	}
	config, configErr := s.profiles.load()
	entries := s.commands.Commands()
	views := make([]CommandView, 0, len(entries))
	for _, entry := range entries {
		view := CommandView{Path: entry.Path, Name: entry.Command.Name, Scope: entry.Command.Scope,
			Provider: entry.Command.Provider, Mode: entry.Command.Mode}
		switch {
		case entry.Command.Reason != "":
			view.Reason = entry.Command.Reason
		case configErr != nil:
			view.Reason = "Настройки ассистента недоступны."
		default:
			check := profile{Settings: Settings{Mode: config.Mode, ProfileID: entry.Command.Provider}}
			if err := check.permit(); err != nil {
				view.Reason = PolicyExplanation(err)
			} else {
				view.Available = true
			}
		}
		views = append(views, view)
	}
	return views, nil
}

// EditDraft returns the confirmed-preview edits of a finished edit answer, or
// the edits staged from a diagram answer. The draft stays in session memory
// so a failed file write can be retried without a new model call.
func (s *Service) EditDraft(requestID string) ([]FileEdit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	response := s.find(requestID)
	if response == nil || s.ctx.Err() != nil {
		return nil, ErrAnswer
	}
	if len(response.staged) != 0 {
		return slices.Clone(response.staged), nil
	}
	if response.answer.Draft == nil || len(response.answer.Draft.Edits) == 0 {
		return nil, ErrDraft
	}
	return slices.Clone(response.answer.Draft.Edits), nil
}

func (s *Service) GeneratedDraft(requestID string) (GeneratedDocument, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	response := s.find(requestID)
	if response == nil || s.ctx.Err() != nil || response.answer.Draft == nil || response.answer.Draft.Document == nil {
		return GeneratedDocument{}, ErrAnswer
	}
	return *response.answer.Draft.Document, nil
}

// RejectEdit discards a prepared edit when the user declines or closes the
// preview. No file is touched.
func (s *Service) RejectEdit(requestID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	response := s.find(requestID)
	if response == nil || s.ctx.Err() != nil {
		return ErrAnswer
	}
	response.staged = nil
	if response.answer.Draft != nil {
		response.answer.Draft.Edits = nil
	}
	return nil
}

// StageDiagramEdit turns a validated diagram answer into an edit draft without
// another model call: a selected block is replaced in place, a generated
// diagram is appended to the task's document. The write still requires the
// confirmed apply boundary.
func (s *Service) StageDiagramEdit(requestID string) ([]FileEdit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	response := s.find(requestID)
	if response == nil || s.ctx.Err() != nil || response.answer.Mode != ModeDiagram ||
		response.answer.Draft == nil || response.answer.Draft.Diagram == nil || len(response.task.targets) != 1 {
		return nil, ErrAnswer
	}
	diagram := response.answer.Draft.Diagram
	target := response.task.targets[0]
	before := target.text
	replacement := diagram.Code
	if target.selection != nil {
		replacement = diagramReplacement(target.selection.Text, diagram.Code, diagram.Engine)
	} else {
		base := before
		if !strings.HasSuffix(base, "\n") {
			base += "\n"
		}
		replacement = base + "\n```" + diagram.Engine + "\n" + diagram.Code + "\n```\n"
		target.selection = nil
	}
	after, err := target.apply(replacement)
	if err != nil {
		return nil, err
	}
	edit := FileEdit{Path: target.path, Revision: target.revision, Before: before, After: after,
		Diff: lineDiff(target.path, before, after)}
	response.staged = []FileEdit{edit}
	return slices.Clone(response.staged), nil
}

// diagramReplacement keeps the fence language when the selection includes the
// fenced block, and replaces only the code when the selection is the body.
func diagramReplacement(selection, code, engine string) string {
	trimmed := strings.TrimSpace(selection)
	if !strings.HasPrefix(trimmed, "```") {
		return code
	}
	fence, _, _ := strings.Cut(selection, "\n")
	if strings.TrimSpace(fence) == "```" {
		fence = "```" + engine
	}
	return fence + "\n" + code + "\n```"
}
