package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"atlas/internal/gitversion"
	"atlas/internal/vault"
)

const autoCommitTimeout = 30 * time.Second

type AutoCommitStatus struct {
	Status  string   `json:"status"`
	OID     string   `json:"oid,omitempty"`
	Staged  bool     `json:"staged,omitempty"`
	Failure *Failure `json:"failure,omitempty"`
}

type SaveReceipt struct {
	vault.Receipt
	AutoCommit *AutoCommitStatus `json:"autoCommit,omitempty"`
}

type SaveOperation struct {
	Status  string       `json:"status"`
	Receipt *SaveReceipt `json:"receipt,omitempty"`
}

type autoCommitAttempt struct {
	done   <-chan struct{}
	result AutoCommitStatus
}

func (s *active) saveReceipt(receipt vault.Receipt, id string) SaveReceipt {
	out := SaveReceipt{Receipt: receipt}
	if attempt := s.autoCommits[id]; attempt != nil {
		state := AutoCommitStatus{Status: "pending"}
		if attempt.done == nil || taskFinished(attempt.done) {
			state = attempt.result
		}
		out.AutoCommit = &state
	}
	return out
}

func taskFinished(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func (s *active) clearFinishedAutoCommit() {
	if task := s.gitTask; task != nil && task.autoPath != "" && taskFinished(task.done) {
		s.gitTask = nil
	}
}

func (a *App) SaveFile(req SaveRequest) Result[SaveReceipt] {
	wait, cancel := context.WithTimeout(a.ctx, autoCommitTimeout+5*time.Second)
	defer cancel()
	for {
		a.mu.Lock()
		s := a.current
		if s == nil || s.id != req.SessionID || s.ctx.Err() != nil {
			a.mu.Unlock()
			return result(SaveReceipt{}, errClosed)
		}
		if receipt, replay, err := s.vault.ReplaySave(req.SaveInput); replay {
			out := s.saveReceipt(receipt, req.OperationID)
			a.mu.Unlock()
			return result(out, err)
		}
		s.clearFinishedAutoCommit()
		if err := s.allowVaultWrite(); err != nil {
			a.mu.Unlock()
			return result(SaveReceipt{}, err)
		}
		file, _ := s.vault.GitFilePath(req.FileID)
		if task := s.gitTask; task != nil && task.autoPath != "" && strings.EqualFold(task.autoPath, file) {
			a.mu.Unlock()
			select {
			case <-task.done:
				continue
			case <-wait.Done():
				return result(SaveReceipt{}, gitversion.ErrTimeout)
			}
		}
		delete(s.autoCommits, req.OperationID)
		receipt, err := s.vault.Save(s.ctx, req.SaveInput)
		savedAt := time.Now()
		if err == nil {
			if node, lookup := s.vault.Registered(receipt.FileID); lookup == nil && s.index != nil && s.index.Notify(node.Path) {
				receipt.IndexState = "queued"
			}
			if receipt.Revision != req.ExpectedRevision {
				a.startAutoCommit(s, req.OperationID, file, receipt.Revision, savedAt)
			}
		}
		out := s.saveReceipt(receipt, req.OperationID)
		a.mu.Unlock()
		return result(out, err)
	}
}

func (a *App) GetOperation(req OperationRequest) Result[SaveOperation] {
	return within(a, req.SessionRef, func(s *active) (SaveOperation, error) {
		op := s.vault.Operation(req.OperationID)
		out := SaveOperation{Status: op.Status}
		if op.Receipt != nil {
			receipt := s.saveReceipt(*op.Receipt, req.OperationID)
			out.Receipt = &receipt
		}
		return out, nil
	})
}

// startAutoCommit reserves the session's Git slot while the save holds App.mu.
func (a *App) startAutoCommit(s *active, id, file, revision string, savedAt time.Time) {
	settings, err := s.git.AutoCommitSettings()
	if err == nil && !settings.AutoCommit {
		return
	}
	if s.autoCommits == nil {
		s.autoCommits = make(map[string]*autoCommitAttempt)
	}
	if len(s.autoCommits) >= 1000 {
		for old := range s.autoCommits {
			if !s.vault.HasOperation(old) {
				delete(s.autoCommits, old)
			}
		}
	}
	attempt := &autoCommitAttempt{}
	s.autoCommits[id] = attempt
	switch {
	case err != nil:
	case file == "":
		err = gitversion.ErrDirty
	case !settings.Available:
		err = gitversion.ErrUnavailable
	case s.gitTask != nil:
		err = gitversion.ErrBusy
	}
	if err != nil {
		attempt.result = failedAutoCommit(err, false)
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, autoCommitTimeout)
	task := &gitTask{id: id, done: make(chan struct{}), cancel: cancel, autoPath: file}
	attempt.done, s.gitTask = task.done, task
	go func() {
		value, err := s.git.AutoCommit(ctx, file, revision, settings.AutoCommitTemplate, savedAt)
		cancel()
		if err == nil {
			attempt.result = AutoCommitStatus{Status: "committed", OID: value.OID, Staged: value.Staged}
		} else {
			attempt.result = failedAutoCommit(err, value.Staged)
		}
		// Stop can wait with App.mu held. Publish the outcome before releasing it.
		close(task.done)
		a.mu.Lock()
		if a.current == s && s.gitTask == task {
			s.gitTask = nil
		}
		a.mu.Unlock()
	}()
}

func failedAutoCommit(err error, staged bool) AutoCommitStatus {
	state := "failed"
	failure := failureFor(err)
	switch {
	case errors.Is(err, context.Canceled):
		failure = Failure{"GIT_CANCELLED", "Автокоммит отменён. Проверьте статус Git.", false}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, gitversion.ErrTimeout):
		failure = failureFor(gitversion.ErrTimeout)
	case errors.Is(err, gitversion.ErrUncertain):
		state = "uncertain"
		failure = Failure{"GIT_UNCERTAIN", "Результат автокоммита неизвестен. Сверьте HEAD и подготовленные пути в Git-панели.", false}
	case failure.Code == "GIT_BUSY", failure.Code == "GIT_STAGED", failure.Code == "GIT_IGNORED",
		failure.Code == "GIT_NO_CHANGES", failure.Code == "GIT_PLAN_STALE", failure.Code == "GIT_DIRTY",
		failure.Code == "GIT_DETACHED", failure.Code == "GIT_CHECK_STATE", failure.Code == "GIT_UNAVAILABLE":
		state = "skipped"
	}
	return AutoCommitStatus{Status: state, Staged: staged, Failure: &failure}
}
