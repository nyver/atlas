package assistant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"atlas/internal/vault"
)

type serviceOptions struct {
	historyDir    string
	vaultID       string
	rootIdentity  string
	privacy       func() (vault.PrivacyState, error)
	historyHooks  *historyHooks
	privacyChecks bool
	workspace     editWorkspace
	exportRoots   []string
}

type Option func(*serviceOptions)

func WithHistory(dataDir, vaultID, rootIdentity string) Option {
	return func(o *serviceOptions) {
		o.historyDir = dataDir
		o.vaultID = vaultID
		o.rootIdentity = rootIdentity
	}
}

func WithPrivacy(reader func() (vault.PrivacyState, error)) Option {
	return func(o *serviceOptions) {
		o.privacy = reader
		o.privacyChecks = true
	}
}

func withHistoryTestHooks(hooks *historyHooks) Option {
	return func(o *serviceOptions) { o.historyHooks = hooks }
}

func (s *Service) historyReady() error {
	if s.options.historyDir == "" {
		return ErrHistoryUnavailable
	}
	if s.historyErr != nil {
		return s.historyErr
	}
	if s.store == nil {
		return ErrHistoryUnavailable
	}
	return nil
}

func (s *Service) historyContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

func (s *Service) HistoryStatus() (HistoryStatus, error) {
	if err := s.historyReady(); err != nil {
		return HistoryStatus{Available: false, Reason: "История ассистента недоступна; функции базы продолжают работать."}, nil
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	notice, err := s.store.noticeRequired(ctx)
	if err != nil {
		return HistoryStatus{}, err
	}
	count, err := s.store.chatCount(ctx)
	if err != nil {
		return HistoryStatus{}, err
	}
	return HistoryStatus{Available: true, NoticeRequired: notice, Chats: count}, nil
}

func (s *Service) AcknowledgeHistoryNotice() error {
	if err := s.historyReady(); err != nil {
		return err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.acknowledgeNotice(ctx)
}

func (s *Service) NewChat() (Chat, error) {
	if err := s.historyReady(); err != nil {
		return Chat{}, err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.CreateChat(ctx, historyDefaultTitle)
}

func (s *Service) ListChats(cursor string, limit int) (ChatPage, error) {
	if err := s.historyReady(); err != nil {
		return ChatPage{}, err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.ListChats(ctx, cursor, limit)
}

func (s *Service) GetChat(id string) (Chat, error) {
	if err := s.historyReady(); err != nil {
		return Chat{}, err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.GetChat(ctx, id)
}

func (s *Service) RenameChat(id, title string, version int64) (Chat, error) {
	if err := s.historyReady(); err != nil {
		return Chat{}, err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.RenameChat(ctx, id, title, version)
}

func (s *Service) SetChatPinned(id string, pinned bool, version int64) (Chat, error) {
	if err := s.historyReady(); err != nil {
		return Chat{}, err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.SetChatPinned(ctx, id, pinned, version)
}

func (s *Service) ListChatExchanges(chatID, cursor string, limit int) (ExchangePage, error) {
	if err := s.historyReady(); err != nil {
		return ExchangePage{}, err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.ListExchanges(ctx, chatID, cursor, limit)
}

func (s *Service) SearchChats(query, cursor string, limit int) (ChatSearchPage, error) {
	if err := s.historyReady(); err != nil {
		return ChatSearchPage{}, err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.SearchChats(ctx, query, cursor, limit)
}

func (s *Service) SetFeedback(input FeedbackRecord) error {
	if err := s.historyReady(); err != nil {
		return err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.SetFeedback(ctx, input)
}

func (s *Service) EditOperations(requestID string) ([]EditOperation, error) {
	if err := s.historyReady(); err != nil {
		return nil, err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	item, err := s.store.GetExchange(ctx, requestID)
	if err != nil {
		if errors.Is(err, ErrExchangeNotFound) {
			return nil, ErrAnswer
		}
		return nil, err
	}
	if item.Operations == nil {
		return []EditOperation{}, nil
	}
	return item.Operations, nil
}

func (s *Service) chatBusy(chatID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil && s.active.chatID == chatID {
		return true
	}
	if s.plan != nil && s.plan.chatID == chatID {
		return true
	}
	return false
}

func (s *Service) DeleteChat(chatID string) error {
	if err := s.historyReady(); err != nil {
		return err
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	if !validUUID(chatID) {
		return ErrChatNotFound
	}
	if _, err := s.store.GetChat(ctx, chatID); err != nil {
		return err
	}
	if s.chatBusy(chatID) {
		return ErrChatBusy
	}
	incomplete, err := s.store.hasIncompleteEditForChat(ctx, chatID)
	if err != nil {
		return err
	}
	if incomplete {
		return ErrChatBusy
	}
	if s.chatVerificationActive(chatID) {
		return ErrChatBusy
	}
	return s.store.DeleteChat(ctx, chatID)
}

func (s *Service) exportByID(id string) *chatExportPlan {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exportPlans[id]
}

func (s *Service) currentPlanRequestID(plan *prepared) string {
	if plan == nil {
		return ""
	}
	return ""
}

func (s *Service) snapshotStored(requestID string) (Answer, error) {
	if s.store == nil {
		return Answer{}, ErrAnswer
	}
	if !validUUID(requestID) {
		return Answer{}, ErrAnswer
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	item, err := s.store.GetExchange(ctx, requestID)
	if errors.Is(err, ErrExchangeNotFound) {
		return Answer{}, ErrAnswer
	}
	if err != nil {
		return Answer{}, err
	}
	return item.Answer, nil
}

func (s *Service) citationStored(requestID, sourceID string) (Citation, error) {
	if s.store == nil || !validUUID(requestID) {
		return Citation{}, ErrAnswer
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	item, err := s.store.GetExchange(ctx, requestID)
	if errors.Is(err, ErrExchangeNotFound) {
		return Citation{}, ErrAnswer
	}
	if err != nil {
		return Citation{}, err
	}
	if !containsString(item.Answer.CitedIDs, sourceID) {
		return Citation{}, ErrAnswer
	}
	source, ok := sourceByID(item.Plan.Sources, sourceID)
	if !ok {
		return Citation{}, ErrAnswer
	}
	if item.Answer.Mode == ModeChangeReview {
		return Citation{Source: source, State: "current", Line: source.FirstLine, Column: source.Column,
			EndLine: source.LastLine, EndColumn: source.EndColumn}, nil
	}
	readCtx, readCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer readCancel()
	return citationState(readCtx, s.retrieval.files, source)
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func sourceByID(sources []Source, id string) (Source, bool) {
	for _, source := range sources {
		if source.ID == id {
			return source, true
		}
	}
	return Source{}, false
}

func (s *Service) startExchange(plan *prepared, requestID string) (ExchangeStartResult, error) {
	if s.options.historyDir != "" {
		if err := s.historyReady(); err != nil {
			return ExchangeStartResult{}, err
		}
	}
	if s.store == nil {
		return ExchangeStartResult{}, nil
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	provider := plan.profile.ProfileID
	from, to := plan.question.FromCommit, plan.question.ToCommit
	sources := make([]Source, len(plan.plan.Sources))
	copy(sources, plan.plan.Sources)
	// Masked source text was already stored in plan.plan.Sources; the original
	// unmasked text remains only in the transient plan and is never persisted.
	for index := range plan.plan.Sources {
		sources[index].original = ""
		sources[index].start = 0
	}
	return s.store.StartExchange(ctx, ExchangeStart{
		ChatID: plan.chatID, RequestID: requestID, Question: plan.question.Text, Mode: plan.plan.Mode,
		Model: plan.plan.Model, Provider: provider, Sources: sources, Total: plan.plan.Total,
		Partial: plan.plan.Partial, ContextIDs: plan.contextIDs, FromCommit: from, ToCommit: to,
	})
}

func (s *Service) setSaveError(response *response, err error) {
	s.mu.Lock()
	if err == nil {
		response.saveErr = ""
		response.answer.SaveError = ""
	} else {
		response.saveErr = persistenceReason(err)
		response.answer.SaveError = response.saveErr
	}
	s.mu.Unlock()
}

func persistenceReason(err error) string {
	switch {
	case errors.Is(err, ErrHistoryBusy):
		return "Хранилище истории занято. Повторите сохранение."
	case errors.Is(err, ErrHistoryLimit):
		return "Ответ превышает допустимый размер истории."
	case errors.Is(err, ErrHistoryCorrupt), errors.Is(err, ErrHistorySchema):
		return "Хранилище истории недоступно. Проверьте профиль."
	default:
		return "Не удалось сохранить ответ в истории. Повторите сохранение."
	}
}

func (s *Service) persistProgress(response *response, seq uint64, text string) {
	if s.store == nil || len(text) == 0 {
		return
	}
	response.persistMu.Lock()
	defer response.persistMu.Unlock()
	if seq == 0 || response.finished {
		return
	}
	if !response.lastPersist.IsZero() && time.Since(response.lastPersist) < 200*time.Millisecond {
		return
	}
	if response.persistedLen == len(text) {
		return
	}
	response.lastPersist = time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.store.UpdateExchangeProgress(ctx, response.answer.RequestID, seq, text)
	if err != nil {
		s.setSaveError(response, err)
		return
	}
	response.persistedLen = len(text)
	s.setSaveError(response, nil)
}

type finalSnapshot struct {
	status       string
	seq          uint64
	text         string
	finishReason string
	code         string
	retryAfter   string
	cited        []string
	unknown      []string
	draft        *Draft
	draftError   string
	saveErr      string
}

func (s *Service) persistFinal(response *response, snap finalSnapshot) {
	if s.store == nil {
		return
	}
	response.persistMu.Lock()
	defer response.persistMu.Unlock()
	response.finalStatus = snap.status
	if response.finished {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.store.FinishExchange(ctx, ExchangeFinish{RequestID: response.answer.RequestID, Seq: snap.seq, Text: snap.text,
		Status: snap.status, FinishReason: snap.finishReason, Code: snap.code, RetryAfter: snap.retryAfter,
		CitedIDs: snap.cited, UnknownIDs: snap.unknown})
	if err != nil {
		response.saveErr = persistenceReason(err)
		response.answer.SaveError = response.saveErr
		return
	}
	response.finished = true
	response.finalStatus = snap.status
	response.persistedLen = len(snap.text)
	response.lastPersist = time.Now()
	response.saveErr = ""
	response.answer.SaveError = ""
}

func (s *Service) RetrySaveAnswer(requestID string) error {
	s.mu.Lock()
	response := s.find(requestID)
	if response == nil || response.saveErr == "" {
		s.mu.Unlock()
		if s.store == nil {
			return ErrAnswer
		}
		return nil
	}
	status := response.finalStatus
	seq := response.answer.Seq
	text := response.text.String()
	cited := append([]string(nil), response.answer.CitedIDs...)
	unknown := append([]string(nil), response.answer.UnknownIDs...)
	finishReason := response.answer.FinishReason
	code := response.answer.Code
	retryAfter := response.answer.RetryAfter
	s.mu.Unlock()
	if status != "" {
		snap := finalSnapshot{status: status, seq: seq, text: text, finishReason: finishReason, code: code,
			retryAfter: retryAfter, cited: cited, unknown: unknown}
		response.persistMu.Lock()
		// persistFinal takes the same lock; perform the retry directly here.
		if !response.finished {
			ctx, cancel := s.historyContext()
			err := s.store.FinishExchange(ctx, ExchangeFinish{RequestID: requestID, Seq: seq, Text: text, Status: snap.status,
				FinishReason: snap.finishReason, Code: snap.code, RetryAfter: snap.retryAfter, CitedIDs: snap.cited, UnknownIDs: snap.unknown})
			cancel()
			if err != nil {
				response.saveErr = persistenceReason(err)
				response.persistMu.Unlock()
				s.setSaveError(response, err)
				return err
			}
			response.finished = true
			response.finalStatus = snap.status
			response.persistedLen = len(text)
			response.lastPersist = time.Now()
			response.saveErr = ""
		}
		response.persistMu.Unlock()
		s.setSaveError(response, nil)
		return nil
	}
	s.persistProgress(response, seq, text)
	if response.saveErr != "" {
		return errors.New(response.saveErr)
	}
	return nil
}

func (s *Service) checkChatMutation(chatID string) error {
	if s.store == nil {
		return nil
	}
	if !validUUID(chatID) {
		return ErrChatNotFound
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	_, err := s.store.GetChat(ctx, chatID)
	if errors.Is(err, ErrChatNotFound) {
		return ErrChatNotFound
	}
	return err
}

func (s *Service) chatTitleFor(chatID string) string {
	if s.store == nil {
		return ""
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	chat, err := s.store.GetChat(ctx, chatID)
	if err != nil {
		return ""
	}
	return chat.Title
}

func (s *Service) startPlanChat(question *Question) error {
	if s.options.historyDir != "" {
		if err := s.historyReady(); err != nil {
			return err
		}
	}
	if s.store == nil {
		if question.ChatID == "" {
			question.ChatID = "local-chat"
		}
		return nil
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	if question.ChatID == "" {
		chat, err := s.store.CreateChat(ctx, historyDefaultTitle)
		if err != nil {
			return err
		}
		question.ChatID = chat.ID
		return nil
	}
	if !validUUID(question.ChatID) {
		return ErrChatNotFound
	}
	if _, err := s.store.GetChat(ctx, question.ChatID); err != nil {
		return err
	}
	return nil
}

func (s *Service) historySourceList(chatID string) ([]HistoryExchange, error) {
	if s.store == nil || !validUUID(chatID) {
		return nil, ErrChatNotFound
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	return s.store.AllExchanges(ctx, chatID)
}

func summarizeError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%v", err)
}

var _ = strings.TrimSpace
