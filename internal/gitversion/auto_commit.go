package gitversion

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

var (
	ErrAutoCommitIgnored    = errors.New("saved path is ignored by Git")
	ErrAutoCommitNoChanges  = errors.New("saved path has no Git changes")
	ErrAutoCommitCheckState = errors.New("refresh Git status before the next auto-commit")
)

type AutoCommitResult struct {
	OID    string
	Staged bool
}

func (r *Repository) AutoCommit(ctx context.Context, filePath, revision, template string, savedAt time.Time) (AutoCommitResult, error) {
	if r.autoCommitUncertain {
		return AutoCommitResult{}, ErrAutoCommitCheckState
	}
	if r.commit != nil || r.sync != nil {
		return AutoCommitResult{}, ErrBusy
	}
	if err := r.requireTrusted(ctx); err != nil {
		return AutoCommitResult{}, err
	}
	message, err := expandAutoCommit(template, filePath, savedAt)
	if err != nil {
		return AutoCommitResult{}, err
	}
	state, err := r.readStatus(ctx)
	if err != nil {
		return AutoCommitResult{}, err
	}
	if err := cleanIndex(state); err != nil {
		return AutoCommitResult{}, err
	}
	if err := r.autoCommitPath(ctx, state, filePath); err != nil {
		return AutoCommitResult{}, err
	}
	paths := []string{filePath}
	fingerprint := map[string]string{filePath: strings.TrimPrefix(revision, "sha256:")}
	if err := r.checkFiles(ctx, fingerprint, paths); err != nil {
		return AutoCommitResult{}, err
	}

	r.current, r.files, r.history = Snapshot{}, nil, nil
	plan := &commitPlan{CommitReview: CommitReview{Branch: state.Branch, Head: state.Head, Paths: paths, Message: message}, fingerprint: fingerprint}
	plan.tree, err = r.stageAutoCommit(ctx, plan)
	if err != nil {
		return r.reconcileAutoCommit(ctx, plan, err, false)
	}
	return r.commitAutoPath(ctx, plan)
}

func (r *Repository) autoCommitPath(ctx context.Context, state Snapshot, filePath string) error {
	if !safePath(filePath) {
		return ErrDirty
	}
	for _, change := range state.Changes {
		if change.Path == filePath {
			if !change.Allowed || change.OldPath != "" || change.Unstaged == "D" {
				return ErrDirty
			}
			return nil
		}
	}
	ignored, err := r.run(ctx, MaxDiff, "ls-files", "--others", "--ignored", "--exclude-standard", "-z", "--", filePath)
	if err != nil {
		return err
	}
	if string(ignored) == filePath+"\x00" {
		return ErrAutoCommitIgnored
	}
	return ErrAutoCommitNoChanges
}

func (r *Repository) stageAutoCommit(ctx context.Context, plan *commitPlan) (string, error) {
	if _, err := r.run(ctx, MaxDiff, "add", "--", plan.Paths[0]); err != nil {
		return "", err
	}
	paths, err := r.stagedPaths(ctx)
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", ErrAutoCommitNoChanges
	}
	if !slices.Equal(paths, plan.Paths) {
		return "", ErrStaged
	}
	return r.tree(ctx)
}

func (r *Repository) commitAutoPath(ctx context.Context, plan *commitPlan) (AutoCommitResult, error) {
	err := r.verifyCommit(ctx, plan, func([]string) error { return nil })
	if err != nil {
		return r.reconcileAutoCommit(ctx, plan, err, false)
	}
	return r.writeAutoCommit(ctx, plan)
}

func (r *Repository) writeAutoCommit(ctx context.Context, plan *commitPlan) (AutoCommitResult, error) {
	attempted, err := r.commitVerifiedTree(ctx, plan, "--cleanup=verbatim")
	if !attempted && errors.Is(err, ErrUncertain) {
		r.autoCommitUncertain = true
		return AutoCommitResult{}, ErrUncertain
	}
	return r.reconcileAutoCommit(ctx, plan, err, attempted)
}

func (r *Repository) reconcileAutoCommit(ctx context.Context, plan *commitPlan, cause error, attempted bool) (AutoCommitResult, error) {
	verify, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	state, err := r.readStatus(verify)
	if err != nil {
		r.autoCommitUncertain = true
		return AutoCommitResult{}, ErrUncertain
	}
	out := AutoCommitResult{Staged: slices.ContainsFunc(state.Changes, func(change Change) bool {
		return change.Path == plan.Paths[0] && change.Staged != "."
	})}
	if !attempted || (state.Branch == plan.Branch && state.Head == plan.Head && cause != nil) {
		return out, cause
	}
	if state.Branch == plan.Branch && state.Head != plan.Head && !state.Busy {
		raw, err := r.run(verify, 8<<10, "show", "-s", "--format=%H %T %P", state.Head, "--")
		expected := strings.Fields(strings.Join([]string{state.Head, plan.tree, plan.Head}, " "))
		if err == nil && slices.Equal(strings.Fields(string(raw)), expected) {
			out.OID = state.Head
			return out, nil
		}
	}
	r.autoCommitUncertain = true
	return out, ErrUncertain
}
