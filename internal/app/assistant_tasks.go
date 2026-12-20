package app

import (
	"bytes"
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
	RequestID      string                 `json:"requestId"`
	ConfirmationID string                 `json:"confirmationId,omitempty"`
	Paths          []string               `json:"paths"`
	Buffers        []vault.OpenNoteBuffer `json:"buffers,omitempty"`
}

// EditApplyResult is the per-file outcome of a confirmed multi-edit. A failed
// file keeps its previous state; the draft stays available for a retry.
type EditApplyResult struct {
	Path        string   `json:"path"`
	FileID      string   `json:"fileId,omitempty"`
	Status      string   `json:"status"`
	Revision    string   `json:"revision,omitempty"`
	OperationID string   `json:"operationId,omitempty"`
	Error       *Failure `json:"error,omitempty"`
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
		selected, err := selectEditTargets(edits, req.Paths)
		if err != nil {
			return nil, err
		}
		if err := s.allowVaultWrite(); err != nil {
			return nil, err
		}
		confirmationID := req.ConfirmationID
		if confirmationID == "" {
			confirmationID = uuid.NewString()
		} else if !validOpaqueID(confirmationID) {
			return nil, vault.ErrOperation
		}
		exists, _, stored, err := s.assistant.CreateEditAttempt(confirmationID, req.RequestID)
		if err != nil {
			return nil, err
		}
		if exists {
			return convertStoredEditResults(confirmationID, stored), nil
		}
		results := make([]EditApplyResult, 0, len(selected))
		var applied []string
		for index, edit := range selected {
			result, record := applyEditDurable(s, confirmationID, edit, index, req.Buffers)
			results = append(results, result)
			if err := s.assistant.StoreEditResult(confirmationID, record); err != nil && result.Error == nil {
				failure := failureFor(err)
				result.Error = &failure
			}
			if result.Status == "applied" {
				applied = append(applied, result.Path)
			}
		}
		_, _ = s.assistant.CompleteEditAttempt(confirmationID)
		if len(applied) != 0 {
			a.scheduleVaultAutoCommit(s, applied[0], applied...)
		}
		return results, nil
	})
}

func selectEditTargets(edits []assistant.FileEdit, paths []string) ([]assistant.FileEdit, error) {
	if len(paths) == 0 {
		seen := map[string]bool{}
		var selected []assistant.FileEdit
		for _, edit := range edits {
			key := strings.ToLower(edit.Path)
			if seen[key] {
				continue
			}
			seen[key] = true
			selected = append(selected, edit)
		}
		return selected, nil
	}
	seen := map[string]bool{}
	var selected []assistant.FileEdit
	for _, name := range paths {
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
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
	if len(seen) > len(edits) {
		return nil, assistant.ErrQuestion
	}
	return selected, nil
}

func convertStoredEditResults(operationID string, stored []assistant.EditResult) []EditApplyResult {
	results := make([]EditApplyResult, 0, len(stored))
	for _, item := range stored {
		result := EditApplyResult{Path: item.Path, FileID: item.FileID, Status: item.Status, Revision: item.Revision,
			OperationID: operationID}
		if item.Code != "" || item.Message != "" {
			result.Error = &Failure{Code: item.Code, Message: item.Message,
				Retryable: item.Status == "failed" || item.Status == "source_changed"}
		}
		results = append(results, result)
	}
	return results
}

func dirtyAssistantBuffer(buffers []vault.OpenNoteBuffer, fileID, path string) bool {
	for _, buffer := range buffers {
		if strings.EqualFold(buffer.FileID, fileID) {
			return true
		}
	}
	return false
}

func applyEditDurable(s *active, confirmationID string, edit assistant.FileEdit, ordinal int, buffers []vault.OpenNoteBuffer) (EditApplyResult, assistant.EditResult) {
	result := EditApplyResult{Path: edit.Path, OperationID: confirmationID}
	record := assistant.EditResult{Path: edit.Path, Ordinal: ordinal}
	fail := func(status, fileID string, failure Failure, err error) (EditApplyResult, assistant.EditResult) {
		if err != nil && failure.Code == "" {
			failure = failureFor(err)
		}
		result.Status, result.FileID = status, fileID
		result.Error = &failure
		record.Path, record.FileID, record.Status = result.Path, fileID, status
		record.Code, record.Message = failure.Code, failure.Message
		return result, record
	}
	node, err := s.vault.Lookup(edit.Path)
	if err != nil {
		failure := failureFor(assistant.ErrChanged)
		return fail("source_changed", "", failure, nil)
	}
	path := node.Path
	result.Path, record.Path = path, path
	inspect, err := s.vault.Inspect(node.ID)
	if err != nil {
		return fail("failed", node.ID, Failure{}, err)
	}
	if inspect.Revision != edit.Revision {
		failure := failureFor(assistant.ErrChanged)
		return fail("source_changed", node.ID, failure, nil)
	}
	if dirtyAssistantBuffer(buffers, node.ID, path) {
		return fail("failed", node.ID, failureFor(vault.ErrBusy), nil)
	}
	if inspect.ReadOnly {
		return fail("failed", node.ID, failureFor(vault.ErrReadOnly), nil)
	}
	expected, _, err := s.vault.ExpectedRevision(node.ID, edit.Revision, edit.After, "")
	if err != nil {
		if errors.Is(err, vault.ErrConflict) {
			return fail("source_changed", node.ID, failureFor(assistant.ErrChanged), nil)
		}
		return fail("failed", node.ID, Failure{}, err)
	}
	pathKey := strings.ToLower(path)
	saveOperationID := uuid.NewSHA1(uuid.NameSpaceURL, []byte("atlas-edit:"+confirmationID+":"+pathKey)).String()
	if err := s.assistant.StorePreparedEdit(assistant.PreparedEdit{OperationID: confirmationID,
		SaveOperationID: saveOperationID, Path: path, PathKey: pathKey, BeforeIdentity: inspect.Identity,
		BeforeRevision: inspect.Revision, ExpectedRevision: expected, BeforeText: inspect.Text,
		AfterText: edit.After, SourceBytes: inspect.Raw}); err != nil {
		return fail("failed", node.ID, Failure{}, err)
	}
	_, saveErr := s.vault.Save(s.ctx, vault.SaveInput{FileID: node.ID, ExpectedRevision: edit.Revision,
		Text: edit.After, OperationID: saveOperationID})
	afterNode, lookupErr := s.vault.Lookup(path)
	var after vault.FileInspection
	var afterErr error
	if lookupErr == nil {
		after, afterErr = s.vault.Inspect(afterNode.ID)
	} else {
		afterErr = lookupErr
	}
	if saveErr == nil && afterErr == nil && after.Revision == expected {
		if outcomeErr := s.assistant.ApplyEditOutcome(confirmationID, pathKey, "applied", after.Identity, after.Revision, ""); outcomeErr != nil {
			return fail("uncertain", afterNode.ID, Failure{}, outcomeErr)
		}
		if s.index != nil {
			s.index.Notify(path)
		}
		result.Path, result.FileID, result.Status, result.Revision = path, after.FileID, "applied", after.Revision
		result.Error = nil
		record.Path, record.FileID, record.Status, record.Revision = path, after.FileID, "applied", after.Revision
		record.Code, record.Message = "", ""
		return result, record
	}
	beforeUnchanged := afterErr == nil && after.Revision == inspect.Revision && bytes.Equal(after.Raw, inspect.Raw)
	if beforeUnchanged {
		_ = s.assistant.ApplyEditOutcome(confirmationID, pathKey, "prepared", "", "", "")
		if saveErr == nil {
			saveErr = assistant.ErrChanged
		}
		status := "failed"
		switch {
		case errors.Is(saveErr, vault.ErrConflict), errors.Is(saveErr, assistant.ErrChanged):
			status = "source_changed"
		}
		return fail(status, node.ID, Failure{}, saveErr)
	}
	reason := "Состояние файла после записи не совпадает с исходной и ожидаемой ревизией."
	_ = s.assistant.ApplyEditOutcome(confirmationID, pathKey, "uncertain", "", "", reason)
	failure := Failure{Code: "EDIT_UNCERTAIN", Message: reason, Retryable: false}
	result.Status, result.FileID, result.Error = "uncertain", node.ID, &failure
	record.Status, record.FileID, record.Code, record.Message = "uncertain", node.ID, failure.Code, failure.Message
	return result, record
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
