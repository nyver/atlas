package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"atlas/internal/gitversion"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

const autoCommitTimeout = 30 * time.Second

var autoCommitBatchWindow = 60 * time.Second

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

type AutoCommitBatchStatus struct {
	Pending     bool     `json:"pending"`
	Paths       []string `json:"paths"`
	OperationID string   `json:"operationId,omitempty"`
	Path        string   `json:"path,omitempty"`
}

// Declare the bridge fields explicitly so Wails registers nested types
// such as HistoryWarning when generating its TypeScript constructors.
type SaveReceipt struct {
	FileID         string                `json:"fileId"`
	Revision       string                `json:"revision"`
	EditSeq        int                   `json:"editSeq"`
	IndexState     string                `json:"indexState"`
	Path           string                `json:"path,omitempty"`
	Created        bool                  `json:"created,omitempty"`
	Attachment     *vault.Attachment     `json:"attachment,omitempty"`
	HistoryWarning *vault.HistoryWarning `json:"historyWarning,omitempty"`
	AutoCommit     *AutoCommitStatus     `json:"autoCommit,omitempty"`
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

type autoCommitBatchEntry struct {
	path     string
	revision string
}

type autoCommitBatch struct {
	entries     map[string]autoCommitBatchEntry
	primaryID   string
	primaryPath string
	at          time.Time
	template    string
	timer       *time.Timer
	done        chan struct{}
	attempts    []*autoCommitAttempt
}

func (s *active) saveReceipt(receipt vault.Receipt, id string) SaveReceipt {
	out := SaveReceipt{
		FileID: receipt.FileID, Revision: receipt.Revision, EditSeq: receipt.EditSeq, IndexState: receipt.IndexState,
		Path: receipt.Path, Created: receipt.Created, Attachment: receipt.Attachment, HistoryWarning: receipt.HistoryWarning,
	}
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
		if task := s.gitTask; task != nil && task.autoPath != "" &&
			(strings.EqualFold(task.autoPath, file) || task.autoPaths[strings.ToLower(file)]) {
			a.mu.Unlock()
			select {
			case <-task.done:
				continue
			case <-wait.Done():
				return result(SaveReceipt{}, gitversion.ErrTimeout)
			}
		}
		delete(s.autoCommits, req.OperationID)
		source := "manual"
		if req.Auto {
			source = "auto"
		}
		receipt, err := s.vault.SaveSource(s.ctx, req.SaveInput, source)
		savedAt := time.Now()
		if err == nil {
			s.invalidateAttachmentScanLocked()
			if node, lookup := s.vault.Registered(receipt.FileID); lookup == nil && s.index != nil && s.index.Notify(node.Path) {
				receipt.IndexState = "queued"
			}
			if receipt.Revision != req.ExpectedRevision {
				a.startAutoCommit(s, req.OperationID, file, receipt.Revision, savedAt, req.Auto)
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
			if op.Status == "saved" {
				a.ensureBasesAutoCommit(s, req.OperationID, op.Receipt.Revision)
			}
			receipt := s.saveReceipt(*op.Receipt, req.OperationID)
			out.Receipt = &receipt
		}
		return out, nil
	})
}

// startAutoCommit reserves the session's Git slot while a save holds App.mu.
func (a *App) startAutoCommit(s *active, id, file, revision string, savedAt time.Time, auto bool) {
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
		attempt.result = AutoCommitStatus{Status: "pending"}
		a.scheduleAllAutoCommit(s, autoCommitRequest{
			id: id, roots: []string{file}, primary: file, at: savedAt, template: settings.AutoCommitTemplate, attempt: attempt,
		}, settings, nil)
		return
	}
	if auto {
		switch {
		case err != nil:
		case file == "":
			err = gitversion.ErrDirty
		case !settings.Available:
			err = gitversion.ErrUnavailable
		}
		if err != nil {
			attempt.result = failedAutoCommit(err, false)
			a.emitAutoCommit(s, AutoCommitEvent{SessionID: s.id, OperationID: id, Path: file, Outcome: attempt.result})
			return
		}
		if s.autoBatch == nil {
			s.autoBatch = &autoCommitBatch{entries: map[string]autoCommitBatchEntry{}, done: make(chan struct{})}
		}
		batch := s.autoBatch
		batch.entries[strings.ToLower(file)] = autoCommitBatchEntry{path: file, revision: revision}
		batch.primaryID, batch.primaryPath, batch.at = id, file, savedAt
		batch.template = settings.AutoCommitTemplate
		attempt.result = AutoCommitStatus{Status: "pending"}
		attempt.done = batch.done
		batch.attempts = append(batch.attempts, attempt)
		a.resetAutoCommitBatchTimerLocked(s, batch)
		return
	}
	var oldBatch *autoCommitBatch
	if s.autoBatch != nil {
		oldBatch = s.autoBatch
		if oldBatch.timer != nil {
			oldBatch.timer.Stop()
			oldBatch.timer = nil
		}
		s.autoBatch = nil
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
		result := failedAutoCommit(err, false)
		if oldBatch != nil {
			for _, attempt := range oldBatch.attempts {
				attempt.result = result
			}
			close(oldBatch.done)
		}
		attempt.result = result
		a.emitAutoCommit(s, AutoCommitEvent{SessionID: s.id, OperationID: id, Path: file, Outcome: result})
		return
	}
	revisions := make(map[string]string)
	if oldBatch != nil {
		for _, entry := range oldBatch.entries {
			revisions[entry.path] = entry.revision
		}
	}
	if file != "" {
		revisions[file] = revision
	}
	a.startRevisedAutoTaskLocked(s, id, file, settings.AutoCommitTemplate, savedAt, revisions, attempt, oldBatch)
}

func (a *App) resetAutoCommitBatchTimerLocked(s *active, batch *autoCommitBatch) {
	if batch.timer != nil {
		batch.timer.Stop()
	}
	delay := s.autoCommitBatchWindow
	if delay <= 0 {
		delay = autoCommitBatchWindow
	}
	batch.timer = time.AfterFunc(delay, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.fireAutoCommitBatchLocked(s, batch)
	})
}

// fireAutoCommitBatchLocked commits or skips the pending batch exactly once.
// App.mu must be held.
func (a *App) fireAutoCommitBatchLocked(s *active, batch *autoCommitBatch) {
	if a.current != s || s.ctx.Err() != nil || s.autoBatch != batch {
		return
	}
	s.autoBatch = nil
	if batch.timer != nil {
		batch.timer.Stop()
		batch.timer = nil
	}
	if len(batch.entries) == 0 {
		a.resolveAutoBatchLocked(s, batch, failedAutoCommit(gitversion.ErrAutoCommitNoChanges, false))
		return
	}
	if s.gitTask != nil {
		a.resolveAutoBatchLocked(s, batch, failedAutoCommit(gitversion.ErrBusy, false))
		return
	}
	if s.gitUnsafe {
		a.resolveAutoBatchLocked(s, batch, failedAutoCommit(gitversion.ErrUncertain, false))
		return
	}
	revisions := make(map[string]string, len(batch.entries))
	for _, entry := range batch.entries {
		revisions[entry.path] = entry.revision
	}
	a.startRevisedAutoTaskLocked(s, batch.primaryID, batch.primaryPath, batch.template, batch.at, revisions, nil, batch)
}

func (a *App) resolveAutoBatchLocked(s *active, batch *autoCommitBatch, result AutoCommitStatus) {
	for _, attempt := range batch.attempts {
		attempt.result = result
	}
	close(batch.done)
	a.emitAutoCommit(s, AutoCommitEvent{SessionID: s.id, OperationID: batch.primaryID, Path: batch.primaryPath, Outcome: result})
}

func (a *App) startRevisedAutoTaskLocked(s *active, id, primary, template string, at time.Time, revisions map[string]string, attempt *autoCommitAttempt, pendingBatch *autoCommitBatch) {
	if a.current != s || s.ctx.Err() != nil {
		result := failedAutoCommit(context.Canceled, false)
		if attempt != nil {
			attempt.result = result
		}
		if pendingBatch != nil {
			for _, old := range pendingBatch.attempts {
				old.result = result
			}
			close(pendingBatch.done)
		}
		a.emitAutoCommit(s, AutoCommitEvent{SessionID: s.id, OperationID: id, Path: primary, Outcome: result})
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, autoCommitTimeout)
	task := &gitTask{id: id, done: make(chan struct{}), cancel: cancel, autoPath: primary, autoPaths: make(map[string]bool, len(revisions))}
	for path := range revisions {
		task.autoPaths[strings.ToLower(path)] = true
	}
	if attempt != nil {
		attempt.result = AutoCommitStatus{Status: "pending"}
		attempt.done = task.done
	}
	s.gitTask = task
	publisher := s.publishAutoCommit
	go func() {
		value, err := s.git.AutoCommitRevisions(ctx, revisions, primary, template, at)
		cancel()
		var result AutoCommitStatus
		if err == nil {
			result = AutoCommitStatus{Status: "committed", OID: value.OID, Staged: value.Staged}
		} else {
			result = failedAutoCommit(err, value.Staged)
		}
		if attempt != nil {
			attempt.result = result
		}
		if pendingBatch != nil {
			for _, old := range pendingBatch.attempts {
				old.result = result
			}
			close(pendingBatch.done)
		}
		if publisher != nil {
			publisher(AutoCommitEvent{SessionID: s.id, OperationID: id, Path: primary, Outcome: result})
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

func (a *App) AutoCommitBatch(ref SessionRef) Result[AutoCommitBatchStatus] {
	return within(a, ref, func(s *active) (AutoCommitBatchStatus, error) {
		status := AutoCommitBatchStatus{Paths: []string{}}
		batch := s.autoBatch
		if batch == nil || len(batch.entries) == 0 {
			return status, nil
		}
		status.Pending = true
		for _, entry := range batch.entries {
			status.Paths = append(status.Paths, entry.path)
		}
		slices.Sort(status.Paths)
		status.OperationID, status.Path = batch.primaryID, batch.primaryPath
		return status, nil
	})
}

func (a *App) FlushAutoCommitBatch(ref SessionRef) Result[AutoCommitBatchStatus] {
	return within(a, ref, func(s *active) (AutoCommitBatchStatus, error) {
		status := AutoCommitBatchStatus{Paths: []string{}}
		batch := s.autoBatch
		if batch == nil {
			return status, nil
		}
		for _, entry := range batch.entries {
			status.Paths = append(status.Paths, entry.path)
		}
		slices.Sort(status.Paths)
		status.OperationID, status.Path = batch.primaryID, batch.primaryPath
		a.fireAutoCommitBatchLocked(s, batch)
		return status, nil
	})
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
