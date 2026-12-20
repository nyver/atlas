package app

import (
	"atlas/internal/assistant"
	"atlas/internal/vault"
)

func (a *App) HistoryStatus(ref SessionRef) Result[assistant.HistoryStatus] {
	return assistantWork(a, ref, func(s *assistant.Service) (assistant.HistoryStatus, error) {
		return s.HistoryStatus()
	})
}

func (a *App) AcknowledgeHistoryNotice(ref SessionRef) Result[Done] {
	return assistantWork(a, ref, func(s *assistant.Service) (Done, error) {
		return Done{}, s.AcknowledgeHistoryNotice()
	})
}

func (a *App) NewChat(ref SessionRef) Result[assistant.Chat] {
	return assistantWork(a, ref, func(s *assistant.Service) (assistant.Chat, error) {
		return s.NewChat()
	})
}

type ChatListRequest struct {
	SessionRef
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

func (a *App) ListChats(req ChatListRequest) Result[assistant.ChatPage] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.ChatPage, error) {
		return s.ListChats(req.Cursor, req.Limit)
	})
}

type ChatExchangesRequest struct {
	SessionRef
	ChatID string `json:"chatId"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

func (a *App) ListChatExchanges(req ChatExchangesRequest) Result[assistant.ExchangePage] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.ExchangePage, error) {
		return s.ListChatExchanges(req.ChatID, req.Cursor, req.Limit)
	})
}

type ChatRenameRequest struct {
	SessionRef
	ChatID  string `json:"chatId"`
	Title   string `json:"title"`
	Version int64  `json:"version"`
}

func (a *App) RenameChat(req ChatRenameRequest) Result[assistant.Chat] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.Chat, error) {
		return s.RenameChat(req.ChatID, req.Title, req.Version)
	})
}

type ChatPinRequest struct {
	SessionRef
	ChatID  string `json:"chatId"`
	Pinned  bool   `json:"pinned"`
	Version int64  `json:"version"`
}

func (a *App) PinChat(req ChatPinRequest) Result[assistant.Chat] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.Chat, error) {
		return s.SetChatPinned(req.ChatID, req.Pinned, req.Version)
	})
}

type ChatRequest struct {
	SessionRef
	ChatID string `json:"chatId"`
}

func (a *App) DeleteChat(req ChatRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		return Done{}, s.assistant.DeleteChat(req.ChatID)
	})
}

type ChatSearchRequest struct {
	SessionRef
	Query  string `json:"query"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

func (a *App) SearchChats(req ChatSearchRequest) Result[assistant.ChatSearchPage] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.ChatSearchPage, error) {
		return s.SearchChats(req.Query, req.Cursor, req.Limit)
	})
}

type ChatFeedbackRequest struct {
	SessionRef
	RequestID string `json:"requestId"`
	SourceID  string `json:"sourceId,omitempty"`
	Active    bool   `json:"active"`
}

func (a *App) SetAnswerFeedback(req ChatFeedbackRequest) Result[Done] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (Done, error) {
		return Done{}, s.SetFeedback(assistant.FeedbackRecord{RequestID: req.RequestID, Kind: "answer", Active: req.Active})
	})
}

func (a *App) SetSourceFeedback(req ChatFeedbackRequest) Result[Done] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (Done, error) {
		return Done{}, s.SetFeedback(assistant.FeedbackRecord{RequestID: req.RequestID, SourceID: req.SourceID, Kind: "source", Active: req.Active})
	})
}

type AnswerEditOperationsRequest struct {
	SessionRef
	RequestID string `json:"requestId"`
}

func (a *App) EditOperations(req AnswerEditOperationsRequest) Result[[]assistant.EditOperation] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) ([]assistant.EditOperation, error) {
		return s.EditOperations(req.RequestID)
	})
}

func (a *App) RetrySaveAnswer(req AnswerRequest) Result[Done] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (Done, error) {
		return Done{}, s.RetrySaveAnswer(req.RequestID)
	})
}

type ChatVerifyRequest struct {
	SessionRef
	ChatID string `json:"chatId"`
}

func (a *App) StartChatVerification(req ChatVerifyRequest) Result[assistant.ChatVerifyStatus] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.ChatVerifyStatus, error) {
		return s.StartChatVerification(req.ChatID)
	})
}

type ChatVerifyJobRequest struct {
	SessionRef
	JobID string `json:"jobId"`
}

func (a *App) ChatVerifyStatus(req ChatVerifyJobRequest) Result[assistant.ChatVerifyStatus] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.ChatVerifyStatus, error) {
		return s.ChatVerifyStatus(req.JobID)
	})
}

func (a *App) CancelChatVerification(req ChatVerifyJobRequest) Result[Done] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (Done, error) {
		return Done{}, s.CancelChatVerification(req.JobID)
	})
}

type ChatExportRequest struct {
	SessionRef
	ExportID string `json:"exportId"`
}

func (a *App) PreviewChatExport(req ChatRequest) Result[assistant.ChatExportPreview] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.ChatExportPreview, error) {
		return s.PreviewChatExport(req.ChatID)
	})
}

func (a *App) CancelChatExport(req ChatExportRequest) Result[Done] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (Done, error) {
		s.CancelChatExport(req.ExportID)
		return Done{}, nil
	})
}

func (a *App) ConfirmChatExport(req ChatExportRequest) Result[assistant.ChatExportResult] {
	name := assistantWork(a, req.SessionRef, func(s *assistant.Service) (string, error) {
		return s.ChatExportDefaultName(req.ExportID)
	})
	if !name.OK {
		return Result[assistant.ChatExportResult]{Error: name.Error}
	}
	a.dialogMu.Lock()
	destination, dialogErr := a.dialogs.SaveExportFile("md", *name.Value)
	a.dialogMu.Unlock()
	if dialogErr != nil {
		return result(assistant.ChatExportResult{}, errDialog)
	}
	if destination == "" {
		_ = assistantWork(a, req.SessionRef, func(s *assistant.Service) (Done, error) {
			s.CancelChatExport(req.ExportID)
			return Done{}, nil
		})
		return result(assistant.ChatExportResult{Cancelled: true}, nil)
	}
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (assistant.ChatExportResult, error) {
		return s.ConfirmChatExport(req.ExportID, destination)
	})
}

type EditUndoPreviewRequest struct {
	SessionRef
	OperationID string                 `json:"operationId"`
	Buffers     []vault.OpenNoteBuffer `json:"buffers,omitempty"`
}

func (a *App) PreviewEditUndo(req EditUndoPreviewRequest) Result[assistant.EditUndoPreview] {
	return within(a, req.SessionRef, func(s *active) (assistant.EditUndoPreview, error) {
		return s.assistant.PreviewEditUndo(req.OperationID, req.Buffers)
	})
}

type EditUndoRequest struct {
	SessionRef
	OperationID string                 `json:"operationId"`
	PreviewID   string                 `json:"previewId"`
	Buffers     []vault.OpenNoteBuffer `json:"buffers,omitempty"`
}

func (a *App) ConfirmEditUndo(req EditUndoRequest) Result[assistant.EditUndoResult] {
	return within(a, req.SessionRef, func(s *active) (assistant.EditUndoResult, error) {
		if err := s.allowVaultWrite(); err != nil {
			return assistant.EditUndoResult{}, err
		}
		result, err := s.assistant.ConfirmEditUndo(req.PreviewID, req.OperationID, req.Buffers)
		if err == nil {
			s.invalidateAttachmentScanLocked()
			if s.index != nil {
				for _, path := range result.Restored {
					s.index.Notify(path)
				}
			}
			if len(result.Restored) > 0 {
				a.scheduleVaultAutoCommit(s, result.Restored[0], result.Restored...)
			}
		}
		return result, err
	})
}

type EditUndoCancelRequest struct {
	SessionRef
	PreviewID string `json:"previewId"`
}

func (a *App) CancelEditUndo(req EditUndoCancelRequest) Result[Done] {
	return assistantWork(a, req.SessionRef, func(s *assistant.Service) (Done, error) {
		s.CancelEditUndo(req.PreviewID)
		return Done{}, nil
	})
}
