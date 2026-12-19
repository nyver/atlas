package app

import (
	"context"
	"encoding/base64"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"atlas/internal/assistant"
	"atlas/internal/gitversion"
	"atlas/internal/render"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type ApplyEditRequest struct {
	SessionRef
	RequestID string   `json:"requestId"`
	Paths     []string `json:"paths"`
}

// EditApplyResult is the per-file outcome of a confirmed multi-edit. A failed
// file keeps its previous state; the draft stays available for a retry.
type EditApplyResult struct {
	Path     string   `json:"path"`
	FileID   string   `json:"fileId,omitempty"`
	Status   string   `json:"status"`
	Revision string   `json:"revision,omitempty"`
	Error    *Failure `json:"error,omitempty"`
}

func (a *App) ListCommands(ref SessionRef) Result[[]assistant.CommandView] {
	return assistantWork(a, ref, (*assistant.Service).Commands)
}

func (a *App) ApplyEdit(req ApplyEditRequest) Result[[]EditApplyResult] {
	return within(a, req.SessionRef, func(s *active) ([]EditApplyResult, error) {
		edits, err := s.assistant.EditDraft(req.RequestID)
		if err != nil {
			return nil, err
		}
		if len(req.Paths) != 0 {
			if len(req.Paths) > len(edits) {
				return nil, assistant.ErrQuestion
			}
			var selected []assistant.FileEdit
			for _, name := range req.Paths {
				at := -1
				for i, edit := range edits {
					if strings.EqualFold(edit.Path, name) {
						at = i
						break
					}
				}
				if at < 0 {
					return nil, assistant.ErrQuestion
				}
				selected = append(selected, edits[at])
			}
			edits = selected
		}
		if err := s.allowVaultWrite(); err != nil {
			return nil, err
		}
		results := make([]EditApplyResult, 0, len(edits))
		var applied []string
		for _, edit := range edits {
			result := applyOneEdit(s, edit)
			results = append(results, result)
			if result.Status == "applied" {
				applied = append(applied, result.Path)
			}
		}
		if len(applied) != 0 {
			a.scheduleVaultAutoCommit(s, applied[0], applied...)
		}
		return results, nil
	})
}

func applyOneEdit(s *active, edit assistant.FileEdit) EditApplyResult {
	node, err := s.vault.Lookup(edit.Path)
	if err != nil {
		failure := failureFor(err)
		return EditApplyResult{Path: edit.Path, Status: "source_changed", Error: &failure}
	}
	doc, err := s.vault.Read(node.ID)
	if err != nil {
		failure := failureFor(err)
		return EditApplyResult{Path: edit.Path, FileID: node.ID, Status: "failed", Error: &failure}
	}
	if doc.Revision != edit.Revision {
		failure := failureFor(assistant.ErrChanged)
		return EditApplyResult{Path: edit.Path, FileID: node.ID, Status: "source_changed", Error: &failure}
	}
	receipt, err := s.vault.Save(s.ctx, vault.SaveInput{FileID: node.ID, ExpectedRevision: edit.Revision,
		Text: edit.After, OperationID: uuid.NewString()})
	if err != nil {
		failure := failureFor(err)
		return EditApplyResult{Path: edit.Path, FileID: node.ID, Status: "failed", Error: &failure}
	}
	if s.index != nil {
		s.index.Notify(node.Path)
	}
	return EditApplyResult{Path: edit.Path, FileID: node.ID, Status: "applied", Revision: receipt.Revision}
}

func (a *App) RejectEdit(req AnswerRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		return Done{}, s.assistant.RejectEdit(req.RequestID)
	})
}

func (a *App) StageDiagramEdit(req AnswerRequest) Result[[]assistant.FileEdit] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) ([]assistant.FileEdit, error) {
		return s.StageDiagramEdit(req.RequestID)
	})
}

type GenerateConfirmRequest struct {
	SessionRef
	RequestID string `json:"requestId"`
	ParentID  string `json:"parentId"`
	Name      string `json:"name"`
}

type GenerateConfirmResponse struct {
	Node     vault.Node `json:"node"`
	Revision string     `json:"revision"`
}

func (a *App) ConfirmGenerate(req GenerateConfirmRequest) Result[GenerateConfirmResponse] {
	return within(a, req.SessionRef, func(s *active) (GenerateConfirmResponse, error) {
		doc, err := s.assistant.GeneratedDraft(req.RequestID)
		if err != nil {
			return GenerateConfirmResponse{}, err
		}
		if err := s.allowVaultWrite(); err != nil {
			return GenerateConfirmResponse{}, err
		}
		node, err := s.vault.Create(s.ctx, vault.CreateInput{ParentID: req.ParentID, Name: req.Name,
			OperationID: uuid.NewString()}, false)
		if err != nil {
			return GenerateConfirmResponse{}, err
		}
		created, err := s.vault.Read(node.ID)
		if err != nil {
			return GenerateConfirmResponse{}, err
		}
		receipt, err := s.vault.Save(s.ctx, vault.SaveInput{FileID: node.ID, ExpectedRevision: created.Revision,
			Text: doc.Text, OperationID: uuid.NewString()})
		if err != nil {
			return GenerateConfirmResponse{}, err
		}
		if s.index != nil {
			s.index.Notify(node.Path)
		}
		a.scheduleVaultAutoCommit(s, node.Path, node.Path)
		return GenerateConfirmResponse{Node: node, Revision: receipt.Revision}, nil
	})
}

type ChangeRangeRequest struct {
	JobRequest
	FromCommit string `json:"fromCommit"`
	ToCommit   string `json:"toCommit"`
}

func (a *App) ChangeRange(req ChangeRangeRequest) Result[gitversion.Range] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.Range, error) {
		return git.RangeDiff(ctx, req.FromCommit, req.ToCommit)
	})
}

type ValidateDiagramRequest struct {
	SessionRef
	JobID  string  `json:"jobId"`
	Engine string  `json:"engine"`
	Source string  `json:"source"`
	Scale  float64 `json:"scale"`
}

// ValidateDiagram checks generated diagram code with the same local engines
// the live preview uses. A successful check returns the rendered picture; a
// syntax error returns the engine diagnostic and blocks insertion; an
// unavailable engine leaves the source readable as text.
func (a *App) ValidateDiagram(req ValidateDiagramRequest) Result[PreviewResponse] {
	source := strings.ReplaceAll(strings.ReplaceAll(req.Source, "\r\n", "\n"), "\r", "\n")
	scale := req.Scale
	if scale == 0 {
		scale = 1
	}
	if !validOpaqueID(req.JobID) || (req.Engine != "mermaid" && req.Engine != "plantuml") || source == "" ||
		math.IsNaN(scale) || scale < 0.5 || scale > 3 {
		return result(PreviewResponse{}, vault.ErrOperation)
	}
	if len(source) > render.MaxSource {
		return result(PreviewResponse{}, render.ErrLimit)
	}
	if !utf8.ValidString(source) {
		return result(PreviewResponse{}, vault.ErrUnsupported)
	}
	input := within(a, req.SessionRef, func(s *active) (previewSource, error) {
		current := previewSource{cache: s.previews, root: s.vault.RootPath}
		var err error
		if req.Engine == "plantuml" {
			current.tools, err = render.ReadTools(s.vault.DataDir)
		}
		return current, err
	})
	if !input.OK {
		return Result[PreviewResponse]{Error: input.Error}
	}
	current := *input.Value
	sourceHash := render.SourceHash(source)
	response := PreviewResponse{JobID: req.JobID, SourceHash: sourceHash}
	var diagnostic error
	preview := a.runPreview(req.SessionRef, req.JobID, req.Engine, func(ctx context.Context) (render.Picture, error) {
		picture, err := generatePreview(ctx, PreviewRequest{Engine: req.Engine, Theme: "default", Scale: scale},
			current, source, sourceHash, false)
		if ctx.Err() == nil && err != nil {
			diagnostic = err
			return render.Picture{}, nil
		}
		return picture, err
	})
	if !preview.OK {
		return Result[PreviewResponse]{Error: preview.Error}
	}
	return within(a, req.SessionRef, func(s *active) (PreviewResponse, error) {
		if diagnostic != nil {
			_ = s.log.write(renderModule, renderOutcome(diagnostic), 0, s.renders.Pending(), 0)
			failure := failureFor(diagnostic)
			response.Diagnostic = &failure
			var details render.Diagnostic
			if errors.As(diagnostic, &details) && details.Line > 0 {
				response.Line = details.Line
			}
			return response, nil
		}
		picture := *preview.Value
		response.Asset = &vault.Asset{MIME: "image/png", Base64: base64.StdEncoding.EncodeToString(picture.PNG),
			Width: picture.Width, Height: picture.Height}
		return response, nil
	})
}
