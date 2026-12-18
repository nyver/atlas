package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"atlas/internal/assistant"
	"atlas/internal/gitversion"
)

func SetAnswerPublisher(a *App, publish func(assistant.Event)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.publishAnswer = publish
}

type ModelSettingsRequest struct {
	SessionRef
	Settings assistant.Settings `json:"settings"`
}

type ModelSecretRequest struct {
	SessionRef
	ProfileID string `json:"profileId"`
	Secret    string `json:"secret"`
}

type QuestionRequest struct {
	SessionRef
	Question   string               `json:"question"`
	Scope      string               `json:"scope"`
	ScopeID    string               `json:"scopeId"`
	Overview   bool                 `json:"overview"`
	Selection  *assistant.Selection `json:"selection,omitempty"`
	Mode       string               `json:"mode"`
	Engine     string               `json:"engine"`
	DocType    string               `json:"docType"`
	FromCommit string               `json:"fromCommit"`
	ToCommit   string               `json:"toCommit"`
	CommandID  string               `json:"commandId"`
}

type QuestionPlanRequest struct {
	SessionRef
	PlanID string `json:"planId"`
	Digest string `json:"digest"`
}

type RefineQuestionRequest struct {
	QuestionPlanRequest
	KeepSourceIDs []string `json:"keepSourceIds"`
}

type AnswerRequest struct {
	SessionRef
	RequestID string `json:"requestId"`
}

type AnswerStarted struct {
	RequestID string `json:"requestId"`
}

type CitationRequest struct {
	AnswerRequest
	SourceID string `json:"sourceId"`
}

type CitationResponse struct {
	assistant.Citation
	FileID string `json:"fileId"`
}

// assistantWork snapshots the session under App.mu. The assistant owns its
// work independently so closing the workspace can cancel it without waiting
// for code that needs App.mu.
func assistantWork[T any](a *App, ref SessionRef, run func(*assistant.Service) (T, error)) Result[T] {
	a.mu.Lock()
	current := a.current
	a.mu.Unlock()
	var empty T
	if current == nil || current.id != ref.SessionID || current.ctx.Err() != nil {
		return result(empty, errClosed)
	}
	value, err := run(current.assistant)
	if current.ctx.Err() != nil {
		return result(empty, errClosed)
	}
	return result(value, err)
}

func (a *App) ModelSettings(ref SessionRef) Result[assistant.SettingsView] {
	return within(a, ref, func(s *active) (assistant.SettingsView, error) { return s.assistant.Settings() })
}

func (a *App) SaveProfile(req ModelSettingsRequest) Result[assistant.SettingsView] {
	return within(a, req.SessionRef, func(s *active) (assistant.SettingsView, error) { return s.assistant.Save(req.Settings) })
}

func (a *App) SetSecret(req ModelSecretRequest) Result[assistant.SettingsView] {
	return within(a, req.SessionRef, func(s *active) (assistant.SettingsView, error) {
		if req.ProfileID == "" {
			req.ProfileID = assistant.LocalProfile
		}
		if req.ProfileID != assistant.LocalProfile && req.ProfileID != assistant.RouterProfile {
			return assistant.SettingsView{}, assistant.ErrConfig
		}
		return s.assistant.SetSecret(req.ProfileID, req.Secret)
	})
}

func (a *App) Probe(ref SessionRef) Result[assistant.ModelList] {
	return assistantWork(a, ref, (*assistant.Service).Probe)
}

func (a *App) PrepareQuestion(req QuestionRequest) Result[assistant.Plan] {
	input := within(a, req.SessionRef, func(s *active) (assistant.Question, error) {
		question := assistant.Question{Text: req.Question, Overview: req.Overview, Selection: req.Selection,
			Mode: req.Mode, Engine: req.Engine, DocType: req.DocType, FromCommit: req.FromCommit, ToCommit: req.ToCommit}
		switch req.Scope {
		case "vault":
			if req.ScopeID != "" || req.Selection != nil || req.Overview {
				return assistant.Question{}, assistant.ErrQuestion
			}
		case "folder", "document", "selection":
			node, err := s.vault.Registered(req.ScopeID)
			if err != nil {
				return assistant.Question{}, err
			}
			if req.Scope == "folder" {
				if node.Kind != "directory" || req.Selection != nil || req.Overview {
					return assistant.Question{}, assistant.ErrQuestion
				}
				question.Folder = node.Path
			} else {
				if (node.Kind != "note" && node.Kind != "source") || (req.Scope == "selection") != (req.Selection != nil) ||
					(req.Scope == "selection" && req.Overview) {
					return assistant.Question{}, assistant.ErrQuestion
				}
				question.File = node.Path
			}
		default:
			return assistant.Question{}, assistant.ErrQuestion
		}
		return question, nil
	})
	if !input.OK {
		return Result[assistant.Plan]{Error: input.Error}
	}
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.Plan, error) {
		return s.PrepareTask(*input.Value, req.CommandID)
	})
}

func (a *App) Send(req QuestionPlanRequest) Result[AnswerStarted] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (AnswerStarted, error) {
		if !validOpaqueID(req.PlanID) || len(req.Digest) != 64 {
			return AnswerStarted{}, assistant.ErrStale
		}
		id, err := s.Send(req.PlanID, req.Digest)
		return AnswerStarted{RequestID: id}, err
	})
}

func (a *App) ConfirmQuestion(req QuestionPlanRequest) Result[AnswerStarted] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (AnswerStarted, error) {
		if !validOpaqueID(req.PlanID) || len(req.Digest) != 64 {
			return AnswerStarted{}, assistant.ErrStale
		}
		id, err := s.Confirm(req.PlanID, req.Digest)
		return AnswerStarted{RequestID: id}, err
	})
}

func (a *App) RefinePlan(req RefineQuestionRequest) Result[assistant.Plan] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.Plan, error) {
		if !validOpaqueID(req.PlanID) || len(req.Digest) != 64 {
			return assistant.Plan{}, assistant.ErrStale
		}
		if len(req.KeepSourceIDs) > 6 {
			return assistant.Plan{}, assistant.ErrQuestion
		}
		return s.Refine(req.PlanID, req.Digest, req.KeepSourceIDs)
	})
}

func (a *App) CancelQuestion(req QuestionPlanRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		s.assistant.CancelPlan(req.PlanID)
		return Done{}, nil
	})
}

func (a *App) Stop(req AnswerRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		return Done{}, s.assistant.Stop(req.RequestID)
	})
}

func (a *App) AnswerSnapshot(req AnswerRequest) Result[assistant.Answer] {
	return within(a, req.SessionRef, func(s *active) (assistant.Answer, error) {
		return s.assistant.Snapshot(req.RequestID)
	})
}

func (a *App) OpenCitation(req CitationRequest) Result[CitationResponse] {
	read := assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.Citation, error) {
		return s.Citation(req.RequestID, req.SourceID)
	})
	if !read.OK {
		return Result[CitationResponse]{Error: read.Error}
	}
	return within(a, req.SessionRef, func(s *active) (CitationResponse, error) {
		out := CitationResponse{Citation: *read.Value}
		if out.Line != 0 || out.State == "draft" {
			node, err := s.vault.Lookup(out.Source.Path)
			if err != nil {
				out.State, out.Line = "unavailable", 0
			} else {
				out.FileID = node.ID
			}
		}
		return out, nil
	})
}

func answerFailure(err error) *Failure {
	failure := Failure{}
	var remote *assistant.ProviderError
	switch {
	case errors.Is(err, assistant.ErrConfig):
		failure = Failure{"MODEL_CONFIG", "Проверьте профиль модели, лимиты и правила передачи. Адрес llama-server должен указывать на loopback.", false}
	case errors.Is(err, assistant.ErrPolicy):
		failure = Failure{"POLICY_DENIED", assistant.PolicyExplanation(err), false}
	case errors.Is(err, assistant.ErrUnconfigured):
		failure = Failure{"MODEL_UNCONFIGURED", "Укажите ID выбранной модели в настройках.", false}
	case errors.Is(err, assistant.ErrSensitive):
		failure = Failure{"SENSITIVE_CONTENT", "В вопросе или источнике распознан ключ. Выберите другой источник или уберите ключ из вопроса.", false}
	case errors.Is(err, assistant.ErrConfirmation):
		failure = Failure{"APPROVAL_REQUIRED", "Подтвердите показанный запрос с хотя бы одним источником.", false}
	case errors.Is(err, assistant.ErrCredentials):
		failure = Failure{"MODEL_KEY", "Хранилище ключей недоступно или формат ключа неверен.", true}
	case errors.Is(err, assistant.ErrQuestion):
		failure = Failure{"QUESTION_INVALID", "Проверьте вопрос и область источников.", false}
	case errors.Is(err, assistant.ErrEvidence):
		failure = Failure{"NO_EVIDENCE", "В выбранной области нет подтверждения. Измените вопрос или область.", true}
	case errors.Is(err, assistant.ErrChanged):
		failure = Failure{"SOURCE_CHANGED", "Источник изменился. Подготовьте вопрос заново.", true}
	case errors.Is(err, assistant.ErrContext):
		failure = Failure{"CONTEXT_LIMIT", "Вопрос и источники превышают бюджет модели. Сократите вопрос или выделение.", false}
	case errors.Is(err, assistant.ErrStale):
		failure = Failure{"APPROVAL_STALE", "План устарел или уже использован. Подготовьте вопрос заново.", true}
	case errors.Is(err, assistant.ErrBusy):
		failure = Failure{"ASSISTANT_BUSY", "Дождитесь окончания операции ассистента.", true}
	case errors.Is(err, assistant.ErrAnswer):
		failure = Failure{"ANSWER_UNAVAILABLE", "Ответ или цитата недоступны в текущей сессии.", false}
	case errors.Is(err, assistant.ErrDraft):
		failure = Failure{"DRAFT_INVALID", "Модель не вернула корректный черновик. Повторите задачу.", true}
	case errors.Is(err, assistant.ErrProvider), errors.Is(err, assistant.ErrTimeout), errors.As(err, &remote):
		code, retry := assistant.ProviderIssue(err)
		message := "Модель недоступна. Проверьте подключение и настройки."
		switch code {
		case "PROVIDER_REDIRECT":
			message = "Модель вернула перенаправление. Атлас его отклонил."
		case "PROVIDER_SERVER":
			message = "Ошибка на стороне провайдера модели."
		case "PROVIDER_AUTH":
			message = "Сервер отклонил авторизацию. Проверьте ключ."
		case "PROVIDER_BALANCE":
			message = "Проверьте баланс и ограничения профиля."
		case "PROVIDER_ACCESS":
			message = "Сервер запретил доступ к модели."
		case "PROVIDER_RATE_LIMIT":
			message = "Сервер ограничил частоту запросов."
			if retry != "" {
				message += fmt.Sprintf(" Retry-After %s.", retry)
			}
		case "PROVIDER_TIMEOUT":
			message = "Модель не ответила за отведённое время."
		}
		failure = Failure{code, message, true}
	default:
		return nil
	}
	return &failure
}

func newAssistant(s *active, publish func(assistant.Event), transport http.RoundTripper) *assistant.Service {
	profiles := assistant.NewProfiles(s.vault.DataDir, s.vault.VaultID)
	changes := gitChangeSource{s.git}
	// A typed nil index would look like an available interface in the assistant.
	if s.index == nil {
		return assistant.New(s.ctx, s.id, profiles, s.vault.IndexSource(), nil, nil, changes, publish, transport)
	}
	return assistant.New(s.ctx, s.id, profiles, s.vault.IndexSource(), s.index, s.index, changes, publish, transport)
}

// gitChangeSource adapts the session repository to the assistant's read-only
// range dependency. A truncated range requires narrowing before any model call.
type gitChangeSource struct {
	git *gitversion.Repository
}

func (g gitChangeSource) ChangeRange(ctx context.Context, from, to string) ([]assistant.DiffFile, error) {
	read, err := g.git.RangeDiff(ctx, from, to)
	if err != nil {
		return nil, err
	}
	if read.Truncated {
		return nil, assistant.ErrContext
	}
	files := make([]assistant.DiffFile, 0, len(read.Files))
	for _, file := range read.Files {
		files = append(files, assistant.DiffFile{Path: file.Path, Diff: file.Diff})
	}
	return files, nil
}
