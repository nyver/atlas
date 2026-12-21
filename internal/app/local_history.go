package app

import (
	"time"

	"atlas/internal/vault"
)

type HistoryCompareRequest struct {
	SessionRef
	FileID  string `json:"fileId"`
	EventID string `json:"eventId"`
}

type HistoryRestoreRequest struct {
	SessionRef
	FileID           string                 `json:"fileId"`
	EventID          string                 `json:"eventId"`
	ExpectedRevision string                 `json:"expectedRevision"`
	OperationID      string                 `json:"operationId"`
	Buffers          []vault.OpenNoteBuffer `json:"buffers,omitempty"`
}

func (a *App) ListHistory(req FileRequest) Result[vault.HistoryView] {
	return within(a, req.SessionRef, func(s *active) (vault.HistoryView, error) {
		return s.vault.History(req.FileID)
	})
}

func (a *App) CompareHistory(req HistoryCompareRequest) Result[vault.HistoryVersionView] {
	return within(a, req.SessionRef, func(s *active) (vault.HistoryVersionView, error) {
		return s.vault.HistoryCompare(req.FileID, req.EventID)
	})
}

func (a *App) RetryHistory(req FileRequest) Result[vault.HistoryView] {
	return within(a, req.SessionRef, func(s *active) (vault.HistoryView, error) {
		return s.vault.HistoryRetry(req.FileID)
	})
}

func (a *App) RestoreHistory(req HistoryRestoreRequest) Result[SaveReceipt] {
	return within(a, req.SessionRef, func(s *active) (SaveReceipt, error) {
		if err := s.allowVaultWrite(); err != nil {
			return SaveReceipt{}, err
		}
		file, _ := s.vault.GitFilePath(req.FileID)
		delete(s.autoCommits, req.OperationID)
		receipt, err := s.vault.HistoryRestore(s.ctx, vault.HistoryRestoreInput{
			FileID: req.FileID, EventID: req.EventID, ExpectedRevision: req.ExpectedRevision,
			OperationID: req.OperationID, Buffers: req.Buffers,
		})
		if err != nil {
			return SaveReceipt{}, err
		}
		s.invalidateAttachmentScanLocked()
		if node, lookup := s.vault.Registered(receipt.FileID); lookup == nil && s.index != nil && s.index.Notify(node.Path) {
			receipt.IndexState = "queued"
		}
		if receipt.Revision != req.ExpectedRevision {
			a.startAutoCommit(s, req.OperationID, file, receipt.Revision, time.Now(), false)
		}
		return s.saveReceipt(receipt, req.OperationID), nil
	})
}

func (a *App) ClearHistory(ref SessionRef) Result[Done] {
	return within(a, ref, func(s *active) (Done, error) {
		return Done{}, s.vault.HistoryClear()
	})
}
