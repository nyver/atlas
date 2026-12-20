package assistant

import (
	"context"
	"time"
)

type PreparedEdit struct {
	OperationID      string
	SaveOperationID  string
	Path             string
	PathKey          string
	BeforeIdentity   string
	BeforeRevision   string
	ExpectedRevision string
	BeforeText       string
	AfterText        string
	SourceBytes      []byte
}

func (s *Service) CreateEditAttempt(attemptID, requestID string) (exists bool, status string, results []EditResult, err error) {
	if err := s.historyReady(); err != nil {
		return false, "", nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	created, status, err := s.store.createEditAttempt(ctx, attemptID, requestID)
	if err != nil {
		return false, "", nil, err
	}
	if created {
		return false, status, nil, nil
	}
	results, err = s.store.editResults(ctx, attemptID)
	return true, status, results, err
}

func (s *Service) StorePreparedEdit(input PreparedEdit) error {
	if err := s.historyReady(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.store.putEditPrepared(ctx, editFileRecord{OperationID: input.OperationID, Path: input.Path,
		PathKey: input.PathKey, BeforeIdentity: input.BeforeIdentity, BeforeRevision: input.BeforeRevision,
		ExpectedRevision: input.ExpectedRevision, BeforeText: input.BeforeText, AfterText: input.AfterText,
		SourceBytes: input.SourceBytes, SaveOperationID: input.SaveOperationID})
}

func (s *Service) StoreEditResult(attemptID string, result EditResult) error {
	if err := s.historyReady(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.store.addEditResult(ctx, attemptID, EditResultRecord{Path: result.Path, FileID: result.FileID,
		Status: result.Status, Revision: result.Revision, Code: result.Code, Message: result.Message, Ordinal: result.Ordinal})
}

func (s *Service) ApplyEditOutcome(attemptID, pathKey, outcome, identity, revision, reason string) error {
	if err := s.historyReady(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch outcome {
	case "applied":
		return s.store.markEditApplied(ctx, attemptID, pathKey, identity, revision)
	case "prepared":
		return s.store.removePreparedEdit(ctx, attemptID, pathKey)
	case "uncertain":
		return s.store.markEditUncertain(ctx, attemptID, pathKey, reason)
	default:
		return ErrHistoryQuery
	}
}

func (s *Service) CompleteEditAttempt(attemptID string) (string, error) {
	if err := s.historyReady(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.store.finalizeEditAttempt(ctx, attemptID)
}

func (s *Service) ExchangeStartInfo(requestID string) (string, string, int) {
	if s.store == nil {
		return "", "", 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	item, err := s.store.GetExchange(ctx, requestID)
	if err != nil {
		return "", "", 0
	}
	title := ""
	if chat, err := s.store.GetChat(ctx, item.ChatID); err == nil {
		title = chat.Title
	}
	return item.ChatID, title, item.Ordinal
}

func (s *Service) HistoryAvailable() bool {
	return s.historyReady() == nil
}
