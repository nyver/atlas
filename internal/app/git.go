package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"atlas/internal/gitversion"
	"atlas/internal/render"
	"atlas/internal/vault"
)

func rasterizeGitSVG(ctx context.Context, source []byte) (vault.Asset, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	picture, err := render.Browser(ctx, "svg", string(source), "default", 1)
	if errors.Is(err, context.DeadlineExceeded) {
		return vault.Asset{}, render.ErrTimeout
	}
	if err != nil {
		return vault.Asset{}, err
	}
	return vault.RasterAsset(picture.PNG)
}

type gitTask struct {
	id        string
	writes    bool
	autoPath  string
	autoPaths map[string]bool
	done      chan struct{}
	cancel    context.CancelFunc
}

func (s *active) allowVaultWrite() error {
	if s.gitUnsafe {
		return gitversion.ErrUncertain
	}
	if s.gitTask != nil && s.gitTask.writes {
		return gitversion.ErrBusy
	}
	return nil
}

func runGit[T any](a *App, req JobRequest, prepare func(*active) (func(context.Context) (T, error), error)) Result[T] {
	var empty T
	if !validOpaqueID(req.JobID) {
		return result(empty, vault.ErrOperation)
	}
	a.mu.Lock()
	s := a.current
	if s == nil || s.id != req.SessionID || s.ctx.Err() != nil {
		a.mu.Unlock()
		return result(empty, errClosed)
	}
	s.clearFinishedAutoCommit()
	if s.gitTask != nil {
		a.mu.Unlock()
		return result(empty, gitversion.ErrBusy)
	}
	ctx, cancel := context.WithTimeout(s.ctx, 105*time.Second)
	task := &gitTask{id: req.JobID, done: make(chan struct{}), cancel: cancel}
	s.gitTask = task
	work, err := prepare(s)
	if err != nil {
		cancel()
		s.gitTask = nil
		a.mu.Unlock()
		return result(empty, err)
	}
	a.mu.Unlock()

	value, err := work(ctx)
	cause := ctx.Err()
	cancel()
	close(task.done)
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		if s.gitTask == nil {
			a.startNextAutoCommitLocked(s)
		}
	}()
	if a.current != s || s.ctx.Err() != nil {
		return result(empty, errClosed)
	}
	s.gitTask = nil
	if sync, ok := any(value).(gitversion.SyncResult); ok && task.writes && sync.Reconciled {
		s.gitUnsafe = sync.Unsafe
		if s.index != nil {
			s.index.Reconcile()
		}
	}
	if merge, ok := any(value).(gitversion.MergeResult); ok {
		if merge.Reconciled {
			s.gitUnsafe = merge.Unsafe
			if s.index != nil {
				s.index.Reconcile()
			}
		} else if merge.Unsafe {
			s.gitUnsafe = true
		}
	}
	if recovery, ok := any(value).(gitversion.MergeRecovery); ok {
		if recovery.Unsafe {
			s.gitUnsafe = true
		}
		if recovery.Reconciled && recovery.State == "completed" {
			s.gitUnsafe = false
			if s.index != nil {
				s.index.Reconcile()
			}
		}
	}
	if status, ok := any(value).(gitversion.Snapshot); ok && s.gitUnsafe && err == nil && !status.Busy && len(status.Changes) == 0 {
		s.gitUnsafe = false
	}
	if cause == context.Canceled && errors.Is(err, context.Canceled) {
		return Result[T]{Error: &Failure{"GIT_CANCELLED", "Операция отменена. Сверьте состояние Git.", true}}
	}
	if cause == context.DeadlineExceeded && errors.Is(err, context.DeadlineExceeded) {
		err = gitversion.ErrTimeout
	}
	return result(value, err)
}

func gitCommand[T any](a *App, req JobRequest, work func(context.Context, *gitversion.Repository) (T, error)) Result[T] {
	return runGit(a, req, func(s *active) (func(context.Context) (T, error), error) {
		return func(ctx context.Context) (T, error) { return work(ctx, s.git) }, nil
	})
}

func (a *App) GitSettings(ref SessionRef) Result[gitversion.Settings] {
	return within(a, ref, func(s *active) (gitversion.Settings, error) {
		settings, err := s.git.Settings()
		settings.ReadOnly = s.gitUnsafe
		return settings, err
	})
}

type GitTrustRequest struct {
	JobRequest
	Root    string `json:"root"`
	Trusted bool   `json:"trusted"`
}

func (a *App) TrustRepository(req GitTrustRequest) Result[gitversion.Settings] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.Settings, error) {
		return git.SetTrust(ctx, req.Root, req.Trusted)
	})
}

type GitRemoteRequest struct {
	JobRequest
	Enabled bool `json:"enabled"`
}

func (a *App) SetGitRemote(req GitRemoteRequest) Result[gitversion.Settings] {
	return gitCommand(a, req.JobRequest, func(_ context.Context, git *gitversion.Repository) (gitversion.Settings, error) {
		return git.SetRemote(req.Enabled)
	})
}

type GitAutoCommitRequest struct {
	JobRequest
	Enabled  bool   `json:"enabled"`
	All      bool   `json:"all"`
	Template string `json:"template"`
}

func (a *App) SetGitAutoCommit(req GitAutoCommitRequest) Result[gitversion.Settings] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.Settings, error) {
		return git.SetAutoCommit(ctx, req.Enabled, req.All, req.Template)
	})
}

type GitTemplateRequest struct {
	SessionRef
	Template string `json:"template"`
}

type GitTemplatePreview struct {
	Message string `json:"message"`
}

func (a *App) PreviewGitAutoCommit(req GitTemplateRequest) Result[GitTemplatePreview] {
	return within(a, req.SessionRef, func(_ *active) (GitTemplatePreview, error) {
		message, err := gitversion.PreviewAutoCommit(req.Template)
		return GitTemplatePreview{Message: message}, err
	})
}

type GitInitRequest struct {
	JobRequest
	Root   string `json:"root"`
	Branch string `json:"branch"`
}

func (a *App) InitRepository(req GitInitRequest) Result[gitversion.Settings] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.Settings, error) {
		return git.Init(ctx, req.Root, req.Branch)
	})
}

func (a *App) GitStatus(req JobRequest) Result[gitversion.Snapshot] {
	return gitCommand(a, req, func(ctx context.Context, git *gitversion.Repository) (gitversion.Snapshot, error) {
		return git.Status(ctx)
	})
}

type GitDiffRequest struct {
	JobRequest
	SnapshotID string `json:"snapshotId"`
	ChangeID   string `json:"changeId"`
	Side       string `json:"side"`
}

func (a *App) GitDiff(req GitDiffRequest) Result[gitversion.Comparison] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.Comparison, error) {
		return git.Diff(ctx, req.SnapshotID, req.ChangeID, req.Side)
	})
}

type GitHistoryRequest struct {
	JobRequest
	FileID string `json:"fileId"`
	Cursor string `json:"cursor"`
}

func (a *App) GitHistory(req GitHistoryRequest) Result[gitversion.History] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.History, error), error) {
		var relative string
		if req.FileID != "" {
			var err error
			relative, err = s.vault.GitFilePath(req.FileID)
			if err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context) (gitversion.History, error) { return s.git.History(ctx, relative, req.Cursor) }, nil
	})
}

type GitShowRequest struct {
	JobRequest
	CommitID string `json:"commitId"`
	FileID   string `json:"fileId"`
}

func (a *App) GitShow(req GitShowRequest) Result[gitversion.Version] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.Version, error), error) {
		path, err := s.vault.GitFilePath(req.FileID)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) (gitversion.Version, error) {
			version, _, err := s.git.Version(ctx, req.CommitID, path)
			return version, err
		}, nil
	})
}

func (a *App) GitRestore(req GitShowRequest) Result[vault.Node] {
	type copyData struct {
		path string
		raw  []byte
	}
	source := runGit(a, req.JobRequest, func(s *active) (func(context.Context) (copyData, error), error) {
		path, err := s.vault.GitFilePath(req.FileID)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) (copyData, error) {
			_, raw, err := s.git.Version(ctx, req.CommitID, path)
			return copyData{path, raw}, err
		}, nil
	})
	if !source.OK {
		return Result[vault.Node]{Error: source.Error}
	}
	return within(a, req.SessionRef, func(s *active) (vault.Node, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.Node{}, err
		}
		node, err := s.vault.RestoreVersion(s.ctx, source.Value.path, source.Value.raw)
		if err == nil {
			if s.index != nil {
				s.index.Notify(node.Path)
			}
			a.scheduleVaultAutoCommit(s, node.Path, node.Path)
		}
		return node, err
	})
}

type GitCommitRequest struct {
	JobRequest
	SnapshotID string   `json:"snapshotId"`
	ChangeIDs  []string `json:"changeIds"`
	Message    string   `json:"message"`
	DirtyIDs   []string `json:"dirtyIds"`
}

type GitPlanRequest struct {
	JobRequest
	PlanID   string   `json:"planId"`
	DirtyIDs []string `json:"dirtyIds"`
	Action   string   `json:"action"`
}

func gitDraftCheck(s *active, dirtyIDs []string) (gitversion.DraftCheck, error) {
	if len(dirtyIDs) > 400 {
		return nil, vault.ErrExceeded
	}
	dirty := make(map[string]bool)
	for _, fileID := range dirtyIDs {
		relative, err := s.vault.GitFilePath(fileID)
		if err != nil {
			return nil, gitversion.ErrDirty
		}
		dirty[strings.ToLower(relative)] = true
	}
	recovery, err := s.vault.CollectRecovery()
	if err != nil {
		return nil, err
	}
	for _, draft := range recovery.Drafts {
		dirty[strings.ToLower(draft.Draft.Path)] = true
	}
	for _, record := range recovery.Uncertain {
		dirty[strings.ToLower(record.Path)] = true
	}
	return func(paths []string) error {
		if recovery.Unreadable != 0 || (paths == nil && len(dirty) != 0) {
			return gitversion.ErrDirty
		}
		for _, path := range paths {
			if dirty[strings.ToLower(path)] {
				return gitversion.ErrDirty
			}
		}
		return nil
	}, nil
}

func (a *App) PrepareCommit(req GitCommitRequest) Result[gitversion.CommitReview] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.CommitReview, error), error) {
		check, err := gitDraftCheck(s, req.DirtyIDs)
		s.gitTask.writes = true
		return func(ctx context.Context) (gitversion.CommitReview, error) {
			return s.git.PrepareCommit(ctx, req.SnapshotID, req.ChangeIDs, req.Message, check)
		}, err
	})
}

func (a *App) ConfirmCommit(req GitPlanRequest) Result[gitversion.CommitResult] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.CommitResult, error), error) {
		check, err := gitDraftCheck(s, req.DirtyIDs)
		s.gitTask.writes = true
		return func(ctx context.Context) (gitversion.CommitResult, error) {
			return s.git.ConfirmCommit(ctx, req.PlanID, check)
		}, err
	})
}

func (a *App) CancelCommit(req GitPlanRequest) Result[gitversion.Snapshot] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.Snapshot, error) {
		return git.CancelCommit(ctx, req.PlanID, req.Action)
	})
}

func (a *App) PrepareSync(req GitPlanRequest) Result[gitversion.SyncReview] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.SyncReview, error), error) {
		check := func([]string) error { return nil }
		var err error
		if req.Action == "pull" {
			check, err = gitDraftCheck(s, req.DirtyIDs)
		}
		return func(ctx context.Context) (gitversion.SyncReview, error) {
			return s.git.PrepareSync(ctx, req.Action, check)
		}, err
	})
}

func (a *App) ConfirmSync(req GitPlanRequest) Result[gitversion.SyncResult] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.SyncResult, error), error) {
		check := func([]string) error { return nil }
		var err error
		if s.git.SyncAction(req.PlanID) == "pull" {
			check, err = gitDraftCheck(s, req.DirtyIDs)
			s.gitTask.writes = true
		}
		return func(ctx context.Context) (gitversion.SyncResult, error) {
			return s.git.ConfirmSync(ctx, req.PlanID, check)
		}, err
	})
}

func (a *App) CancelSync(req GitPlanRequest) Result[Done] {
	return gitCommand(a, req.JobRequest, func(_ context.Context, git *gitversion.Repository) (Done, error) {
		return Done{}, git.CancelSync(req.PlanID)
	})
}

func (a *App) CancelGit(req JobRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		if s.gitTask != nil && s.gitTask.id == req.JobID {
			s.gitTask.cancel()
		}
		return Done{}, nil
	})
}
