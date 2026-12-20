package app

import (
	"context"
	"path"

	"atlas/internal/gitversion"
	"atlas/internal/vault"
)

type GitPrepareMergeRequest struct {
	JobRequest
	DirtyIDs []string `json:"dirtyIds"`
}

func (a *App) PrepareMerge(req GitPrepareMergeRequest) Result[gitversion.MergePlan] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.MergePlan, error), error) {
		check, err := gitDraftCheck(s, req.DirtyIDs)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) (gitversion.MergePlan, error) {
			return s.git.PrepareMerge(ctx, check)
		}, nil
	})
}

type GitSelectMergeBlockRequest struct {
	JobRequest
	PlanID  string `json:"planId"`
	FileID  string `json:"fileId"`
	BlockID string `json:"blockId"`
	Side    string `json:"side"`
}

func (a *App) SelectMergeBlock(req GitSelectMergeBlockRequest) Result[gitversion.MergePlan] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.MergePlan, error) {
		return git.SelectMergeBlock(ctx, req.PlanID, req.FileID, req.BlockID, req.Side)
	})
}

type GitConfirmMergeRequest struct {
	JobRequest
	PlanID     string   `json:"planId"`
	Generation int      `json:"generation"`
	DirtyIDs   []string `json:"dirtyIds"`
}

func (a *App) ConfirmMerge(req GitConfirmMergeRequest) Result[gitversion.MergeResult] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.MergeResult, error), error) {
		check, err := gitDraftCheck(s, req.DirtyIDs)
		s.gitTask.writes = true
		return func(ctx context.Context) (gitversion.MergeResult, error) {
			return s.git.ConfirmMerge(ctx, req.PlanID, req.Generation, check)
		}, err
	})
}

func (a *App) CancelMerge(req GitPlanRequest) Result[Done] {
	return gitCommand(a, req.JobRequest, func(_ context.Context, git *gitversion.Repository) (Done, error) {
		return Done{}, git.CancelMerge(req.PlanID)
	})
}

func (a *App) MergeRecovery(req JobRequest) Result[gitversion.MergeRecovery] {
	return gitCommand(a, req, func(ctx context.Context, git *gitversion.Repository) (gitversion.MergeRecovery, error) {
		return git.CheckMergeRecovery(ctx)
	})
}

type GitResumeMergeRequest struct {
	JobRequest
	OperationID string   `json:"operationId"`
	Action      string   `json:"action"`
	DirtyIDs    []string `json:"dirtyIds"`
}

func (a *App) ResumeMerge(req GitResumeMergeRequest) Result[gitversion.MergeResult] {
	return runGit(a, req.JobRequest, func(s *active) (func(context.Context) (gitversion.MergeResult, error), error) {
		check, err := gitDraftCheck(s, req.DirtyIDs)
		s.gitTask.writes = true
		return func(ctx context.Context) (gitversion.MergeResult, error) {
			return s.git.ResumeMerge(ctx, req.OperationID, req.Action, check)
		}, err
	})
}

func (a *App) ListMergeBackups(ref SessionRef) Result[[]gitversion.MergeBackupOperation] {
	return within(a, ref, func(s *active) ([]gitversion.MergeBackupOperation, error) {
		return s.git.ListMergeBackups(s.ctx)
	})
}

type GitRestoreMergeBackupRequest struct {
	JobRequest
	OperationID string `json:"operationId"`
	EntryID     string `json:"entryId"`
	DirID       string `json:"dirId,omitempty"`
}

func (a *App) RestoreMergeBackup(req GitRestoreMergeBackupRequest) Result[vault.Node] {
	type backupData struct {
		entry gitversion.MergeBackupEntry
		raw   []byte
	}
	source := runGit(a, req.JobRequest, func(s *active) (func(context.Context) (backupData, error), error) {
		return func(ctx context.Context) (backupData, error) {
			backups, err := s.git.ListMergeBackups(ctx)
			if err != nil {
				return backupData{}, err
			}
			for _, operation := range backups {
				if operation.OperationID != req.OperationID {
					continue
				}
				for _, entry := range operation.Entries {
					if entry.ID != req.EntryID {
						continue
					}
					if !entry.Exists {
						return backupData{}, vault.ErrOperation
					}
					_, _, raw, err := s.git.ReadMergeBackup(ctx, req.OperationID, req.EntryID)
					if err != nil {
						return backupData{}, err
					}
					return backupData{entry, raw}, nil
				}
			}
			return backupData{}, gitversion.ErrStale
		}, nil
	})
	if !source.OK {
		return Result[vault.Node]{Error: source.Error}
	}
	return within(a, req.SessionRef, func(s *active) (vault.Node, error) {
		if err := s.allowVaultWrite(); err != nil {
			return vault.Node{}, err
		}
		relative := source.Value.entry.Path
		if req.DirID != "" {
			node, err := s.vault.Registered(req.DirID)
			if err != nil {
				return vault.Node{}, vault.ErrOperation
			}
			if node.Kind != "directory" {
				return vault.Node{}, vault.ErrOperation
			}
			relative = path.Join(node.Path, path.Base(source.Value.entry.Path))
		}
		node, err := s.vault.RestoreVersion(s.ctx, relative, source.Value.raw)
		if err == nil {
			if s.index != nil {
				s.index.Notify(node.Path)
			}
			a.scheduleVaultAutoCommit(s, node.Path, node.Path)
		}
		return node, err
	})
}

type GitDescribeSyncRequest struct {
	JobRequest
	Action string `json:"action"`
}

func (a *App) DescribeSync(req GitDescribeSyncRequest) Result[gitversion.SyncDestination] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.SyncDestination, error) {
		return git.DescribeSync(ctx, req.Action)
	})
}

type GitDiagnoseSyncRequest struct {
	JobRequest
	Action string `json:"action"`
	Remote string `json:"remote"`
	Target string `json:"target"`
}

func (a *App) DiagnoseSync(req GitDiagnoseSyncRequest) Result[gitversion.SyncDiagnosis] {
	return gitCommand(a, req.JobRequest, func(ctx context.Context, git *gitversion.Repository) (gitversion.SyncDiagnosis, error) {
		return git.DiagnoseSync(ctx, req.Action, req.Remote, req.Target)
	})
}
