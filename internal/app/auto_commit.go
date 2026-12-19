package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"atlas/internal/gitversion"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

const autoCommitTimeout = 30 * time.Second

type AutoCommitStatus struct {
	Status  string   `json:"status"`
	OID     string   `json:"oid,omitempty"`
	Staged  bool     `json:"staged,omitempty"`
	Failure *Failure `json:"failure,omitempty"`
}

type AutoCommitEvent struct {
	SessionID   string           `json:"sessionId"`
	OperationID string           `json:"operationId,omitempty"`
	Path        string           `json:"path"`
	Outcome     AutoCommitStatus `json:"outcome"`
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

type autoCommitRequest struct {
	id       string
	roots    []string
	primary  string
	at       time.Time
	template string
	attempt  *autoCommitAttempt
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

func (a *App) emitAutoCommit(s *active, event AutoCommitEvent) {
	if s.publishAutoCommit != nil {
		s.publishAutoCommit(event)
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

// startAutoCommit reserves the session's Git slot while a save holds App.mu.
func (a *App) startAutoCommit(s *active, id, file, revision string, savedAt time.Time) {
	settings, err := s.git.AutoCommitSettings()
	if err == nil && !settings.AutoCommit && !settings.AutoCommitAll {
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
	if err == nil && settings.AutoCommitAll {
		a.scheduleAllAutoCommit(s, autoCommitRequest{
			id: id, roots: []string{file}, primary: file, at: savedAt, template: settings.AutoCommitTemplate, attempt: attempt,
		}, settings, nil)
		return
	}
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
		a.emitAutoCommit(s, AutoCommitEvent{SessionID: s.id, OperationID: id, Path: file, Outcome: attempt.result})
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, autoCommitTimeout)
	task := &gitTask{id: id, done: make(chan struct{}), cancel: cancel, autoPath: file}
	attempt.done, s.gitTask = task.done, task
	publisher := s.publishAutoCommit
	go func() {
		value, err := s.git.AutoCommit(ctx, file, revision, settings.AutoCommitTemplate, savedAt)
		cancel()
		var result AutoCommitStatus
		if err == nil {
			result = AutoCommitStatus{Status: "committed", OID: value.OID, Staged: value.Staged}
		} else {
			result = failedAutoCommit(err, value.Staged)
		}
		attempt.result = result
		if publisher != nil {
			publisher(AutoCommitEvent{SessionID: s.id, OperationID: id, Path: file, Outcome: result})
		}
		// Stop can wait with App.mu held. Publish the outcome before releasing it.
		close(task.done)
		a.mu.Lock()
		if a.current == s && s.gitTask == task {
			s.gitTask = nil
		}
		a.startNextAutoCommitLocked(s)
		a.mu.Unlock()
	}()
}

// scheduleVaultAutoCommit is called for successful vault mutations while
// App.mu is held. It is active only in the "commit any changes" mode.
func (a *App) scheduleVaultAutoCommit(s *active, primary string, roots ...string) {
	if s == nil || s.ctx.Err() != nil || primary == "" || len(roots) == 0 {
		return
	}
	settings, err := s.git.AutoCommitSettings()
	if err != nil || !settings.AutoCommitAll {
		return
	}
	a.scheduleAllAutoCommit(s, autoCommitRequest{
		roots: roots, primary: primary, at: time.Now(), template: settings.AutoCommitTemplate,
	}, settings, nil)
}

func (a *App) scheduleAllAutoCommit(s *active, req autoCommitRequest, settings gitversion.Settings, settingsErr error) {
	err := settingsErr
	switch {
	case err != nil:
	case req.primary == "" || len(req.roots) == 0:
		err = gitversion.ErrDirty
	case !settings.Available:
		err = gitversion.ErrUnavailable
	}
	if err != nil {
		result := failedAutoCommit(err, false)
		if req.attempt != nil {
			req.attempt.result = result
		}
		a.emitAutoCommit(s, AutoCommitEvent{SessionID: s.id, OperationID: req.id, Path: req.primary, Outcome: result})
		return
	}
	req.template = settings.AutoCommitTemplate
	if req.attempt != nil {
		req.attempt.result = AutoCommitStatus{Status: "pending"}
		req.attempt.done = nil
	}
	if s.gitTask != nil {
		s.autoQueue = append(s.autoQueue, req)
		return
	}
	a.startAllAutoTaskLocked(s, req)
}

func (a *App) startAllAutoTaskLocked(s *active, req autoCommitRequest) {
	if a.current != s || s.ctx.Err() != nil {
		result := failedAutoCommit(context.Canceled, false)
		if req.attempt != nil {
			req.attempt.result = result
		}
		a.emitAutoCommit(s, AutoCommitEvent{SessionID: s.id, OperationID: req.id, Path: req.primary, Outcome: result})
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, autoCommitTimeout)
	taskID := req.id
	if taskID == "" {
		taskID = uuid.NewString()
	}
	task := &gitTask{id: taskID, done: make(chan struct{}), cancel: cancel, autoPath: req.primary}
	if req.attempt != nil {
		req.attempt.done = task.done
		req.attempt.result = AutoCommitStatus{Status: "pending"}
	}
	s.gitTask = task
	publisher := s.publishAutoCommit
	go func() {
		value, err := s.git.AutoCommitChanges(ctx, req.roots, req.primary, req.template, req.at)
		cancel()
		var result AutoCommitStatus
		if err == nil {
			result = AutoCommitStatus{Status: "committed", OID: value.OID, Staged: value.Staged}
		} else {
			result = failedAutoCommit(err, value.Staged)
		}
		if req.attempt != nil {
			req.attempt.result = result
		}
		if publisher != nil {
			publisher(AutoCommitEvent{SessionID: s.id, OperationID: req.id, Path: req.primary, Outcome: result})
		}
		close(task.done)
		a.mu.Lock()
		if a.current == s && s.gitTask == task {
			s.gitTask = nil
		}
		a.startNextAutoCommitLocked(s)
		a.mu.Unlock()
	}()
}

// startNextAutoCommitLocked drains queued any-change commits after the current
// Git task finishes. App.mu must be held.
func (a *App) startNextAutoCommitLocked(s *active) {
	if a.current != s || s.ctx.Err() != nil {
		return
	}
	if s.gitTask != nil {
		if s.gitTask.autoPath != "" && taskFinished(s.gitTask.done) {
			s.gitTask = nil
		} else {
			return
		}
	}
	if s.gitUnsafe || len(s.autoQueue) == 0 {
		return
	}
	next := s.autoQueue[0]
	s.autoQueue = s.autoQueue[1:]
	a.startAllAutoTaskLocked(s, next)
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
