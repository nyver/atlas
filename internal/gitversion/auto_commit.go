package gitversion

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"atlas/internal/vault"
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

// AutoCommitChanges commits all safe working-tree changes affecting roots.
// A root matches a changed path or its OldPath exactly or as a directory
// prefix, which covers renames, folder moves and deletions.
func (r *Repository) AutoCommitChanges(ctx context.Context, roots []string, primaryPath, template string, at time.Time) (AutoCommitResult, error) {
	if r.autoCommitUncertain {
		return AutoCommitResult{}, ErrAutoCommitCheckState
	}
	if r.commit != nil || r.sync != nil {
		return AutoCommitResult{}, ErrBusy
	}
	if err := r.requireTrusted(ctx); err != nil {
		return AutoCommitResult{}, err
	}
	normalized, err := normalizeAutoRoots(roots)
	if err != nil {
		return AutoCommitResult{}, err
	}
	if len(normalized) == 0 {
		return AutoCommitResult{}, ErrAutoCommitNoChanges
	}
	if primaryPath == "" {
		primaryPath = normalized[0]
	}
	if !safePath(primaryPath) {
		return AutoCommitResult{}, ErrDirty
	}
	message, err := expandAutoCommit(template, primaryPath, at)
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
	selected, err := selectAutoChanges(state, normalized)
	if err != nil {
		return AutoCommitResult{}, err
	}
	if len(selected) == 0 {
		return AutoCommitResult{}, ErrAutoCommitNoChanges
	}
	paths := autoChangePaths(selected)
	if len(paths) > 1000 || len(strings.Join(paths, "\x00")) > 16<<10 {
		return AutoCommitResult{}, vault.ErrExceeded
	}
	fingerprint, err := r.fingerprint(ctx, paths)
	if err != nil {
		return AutoCommitResult{}, err
	}
	r.current, r.files, r.history = Snapshot{}, nil, nil
	plan := &commitPlan{CommitReview: CommitReview{Branch: state.Branch, Head: state.Head, Paths: paths, Message: message}, fingerprint: fingerprint}
	plan.tree, err = r.stageAutoCommitPaths(ctx, plan, paths)
	if err != nil {
		return r.reconcileAutoCommit(ctx, plan, err, false)
	}
	return r.commitAutoPath(ctx, plan)
}

// AutoCommitRevisions commits exactly the confirmed file revisions. Any file
// changed after its save, a dirty index or an unrelated staged entry skips the
// whole batch without retrying.
func (r *Repository) AutoCommitRevisions(ctx context.Context, revisions map[string]string, primaryPath, template string, at time.Time) (AutoCommitResult, error) {
	if r.autoCommitUncertain {
		return AutoCommitResult{}, ErrAutoCommitCheckState
	}
	if r.commit != nil || r.sync != nil {
		return AutoCommitResult{}, ErrBusy
	}
	if err := r.requireTrusted(ctx); err != nil {
		return AutoCommitResult{}, err
	}
	if len(revisions) == 0 {
		return AutoCommitResult{}, ErrAutoCommitNoChanges
	}
	expected := make(map[string]string, len(revisions))
	paths := make([]string, 0, len(revisions))
	for raw, revision := range revisions {
		path := strings.ReplaceAll(raw, "\\", "/")
		path = strings.TrimPrefix(path, "./")
		if !safePath(path) {
			return AutoCommitResult{}, ErrDirty
		}
		key := strings.ToLower(path)
		if _, exists := expected[key]; exists {
			continue
		}
		expected[key] = strings.TrimPrefix(revision, "sha256:")
		paths = append(paths, path)
	}
	slices.Sort(paths)
	if primaryPath == "" {
		primaryPath = paths[0]
	} else {
		primaryPath = strings.ReplaceAll(primaryPath, "\\", "/")
		primaryPath = strings.TrimPrefix(primaryPath, "./")
	}
	if !safePath(primaryPath) {
		return AutoCommitResult{}, ErrDirty
	}
	message, err := expandAutoCommit(template, primaryPath, at)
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
	selected, err := selectAutoChanges(state, paths)
	if err != nil {
		return AutoCommitResult{}, err
	}
	byPath := make(map[string]Change, len(selected))
	for _, change := range selected {
		byPath[strings.ToLower(change.Path)] = change
	}
	actualPaths := make([]string, 0, len(paths))
	for _, path := range paths {
		change, ok := byPath[strings.ToLower(path)]
		if !ok {
			if err := r.autoCommitPath(ctx, state, path); err != nil {
				return AutoCommitResult{}, err
			}
			return AutoCommitResult{}, ErrAutoCommitNoChanges
		}
		if change.OldPath != "" || change.Unstaged == "D" {
			return AutoCommitResult{}, ErrDirty
		}
		actualPaths = append(actualPaths, change.Path)
	}
	slices.Sort(actualPaths)
	actualPaths = slices.Compact(actualPaths)
	actual, err := r.fingerprint(ctx, actualPaths)
	if err != nil {
		return AutoCommitResult{}, err
	}
	for _, path := range actualPaths {
		if actual[path] != expected[strings.ToLower(path)] {
			return AutoCommitResult{}, ErrStale
		}
	}
	r.current, r.files, r.history = Snapshot{}, nil, nil
	plan := &commitPlan{CommitReview: CommitReview{Branch: state.Branch, Head: state.Head, Paths: actualPaths, Message: message}, fingerprint: actual}
	plan.tree, err = r.stageAutoCommitPaths(ctx, plan, actualPaths)
	if err != nil {
		return r.reconcileAutoCommit(ctx, plan, err, false)
	}
	return r.commitAutoPath(ctx, plan)
}

func normalizeAutoRoots(roots []string) ([]string, error) {
	seen := make(map[string]bool, len(roots))
	result := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.ReplaceAll(root, "\\", "/")
		root = strings.TrimPrefix(root, "./")
		root = strings.TrimSuffix(root, "/")
		if root == "" || root == "." {
			continue
		}
		if !safePath(root) {
			return nil, ErrDirty
		}
		key := strings.ToLower(root)
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, root)
	}
	slices.Sort(result)
	return result, nil
}

func pathAffectedByRoot(root, candidate string) bool {
	if candidate == "" {
		return false
	}
	lowerRoot := strings.ToLower(root)
	lowerCandidate := strings.ToLower(candidate)
	return lowerCandidate == lowerRoot || strings.HasPrefix(lowerCandidate, lowerRoot+"/")
}

func selectAutoChanges(state Snapshot, roots []string) ([]Change, error) {
	var selected []Change
	for _, change := range state.Changes {
		matched := false
		for _, root := range roots {
			if pathAffectedByRoot(root, change.Path) || pathAffectedByRoot(root, change.OldPath) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if !change.Allowed || change.Conflict || change.Staged != "." {
			return nil, ErrDirty
		}
		if change.Unstaged == "." {
			continue
		}
		selected = append(selected, change)
	}
	return selected, nil
}

func autoChangePaths(changes []Change) []string {
	paths := make([]string, 0, len(changes)*2)
	for _, change := range changes {
		paths = append(paths, change.Path)
		if change.OldPath != "" {
			paths = append(paths, change.OldPath)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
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
	return r.stageAutoCommitPaths(ctx, plan, plan.Paths)
}

func (r *Repository) stageAutoCommitPaths(ctx context.Context, plan *commitPlan, addPaths []string) (string, error) {
	if len(addPaths) == 0 {
		return "", ErrAutoCommitNoChanges
	}
	args := append([]string{"add", "-A", "--"}, addPaths...)
	if _, err := r.run(ctx, MaxDiff, args...); err != nil {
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
		if change.Staged == "." {
			return false
		}
		return slices.Contains(plan.Paths, change.Path) || (change.OldPath != "" && slices.Contains(plan.Paths, change.OldPath))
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
