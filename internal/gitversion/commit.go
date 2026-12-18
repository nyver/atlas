package gitversion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

type CommitReview struct {
	ID      string   `json:"id"`
	Branch  string   `json:"branch"`
	Head    string   `json:"head"`
	Message string   `json:"message"`
	Paths   []string `json:"paths"`
	Diff    string   `json:"diff"`
}

type commitPlan struct {
	CommitReview
	tree        string
	fingerprint map[string]string
	cancelled   bool
}

type CommitResult struct {
	OID    string   `json:"oid"`
	Status Snapshot `json:"status"`
}

// DraftCheck operates on the session's immutable snapshot of open buffers and drafts.
type DraftCheck func(paths []string) error

func (r *Repository) PrepareCommit(ctx context.Context, snapshotID string, ids []string, message string, check DraftCheck) (CommitReview, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return CommitReview{}, err
	}
	if len(message) > maxCommitMessage || !utf8.ValidString(message) || strings.ContainsRune(message, 0) || strings.TrimSpace(message) == "" ||
		len(ids) == 0 || len(ids) > 100 {
		return CommitReview{}, vault.ErrOperation
	}
	if r.commit != nil || r.sync != nil {
		return CommitReview{}, ErrBusy
	}
	fresh, err := r.readStatus(ctx)
	if err != nil {
		return CommitReview{}, err
	}
	if err := cleanIndex(fresh); err != nil {
		return CommitReview{}, err
	}
	if snapshotID == "" || snapshotID != r.current.ID || !sameStatus(r.current, fresh) {
		return CommitReview{}, ErrStale
	}
	paths, err := selectedPaths(r.current, ids)
	if err != nil {
		return CommitReview{}, err
	}
	if err := check(paths); err != nil {
		return CommitReview{}, err
	}
	fingerprint, err := r.fingerprint(ctx, paths)
	if err != nil {
		return CommitReview{}, err
	}
	for _, name := range paths {
		if r.files[name] != fingerprint[name] {
			return CommitReview{}, ErrStale
		}
	}
	_, addErr := r.run(ctx, MaxDiff, append([]string{"add", "--"}, paths...)...)
	if addErr != nil {
		return CommitReview{}, addErr
	}
	pathsAfter, err := r.stagedPaths(ctx)
	if err != nil {
		return CommitReview{}, ErrUncertain
	}
	if !slices.Equal(paths, pathsAfter) {
		return CommitReview{}, ErrStale
	}
	after, err := r.readStatus(ctx)
	if err != nil || !sameBranch(fresh, after) || after.Busy {
		return CommitReview{}, ErrStale
	}
	if err := r.checkFiles(ctx, fingerprint, paths); err != nil {
		return CommitReview{}, err
	}
	tree, err := r.tree(ctx)
	if err != nil {
		return CommitReview{}, err
	}
	diff, err := r.run(ctx, MaxDiff, "diff", "--cached", "--no-ext-diff", "--no-textconv", "--no-color", "--")
	if err != nil {
		return CommitReview{}, err
	}
	if currentTree, err := r.tree(ctx); err != nil || tree != currentTree {
		return CommitReview{}, ErrStale
	}
	view := CommitReview{uuid.NewString(), fresh.Branch, fresh.Head, message, paths, strings.ToValidUTF8(string(diff), "�")}
	r.commit = &commitPlan{CommitReview: view, tree: tree, fingerprint: fingerprint}
	return view, nil
}

func cleanIndex(state Snapshot) error {
	if state.Branch == "" {
		return ErrDetached
	}
	if state.Busy || slices.ContainsFunc(state.Changes, func(change Change) bool { return change.Conflict }) {
		return ErrDirty
	}
	if slices.ContainsFunc(state.Changes, func(change Change) bool { return change.Staged != "." }) {
		return ErrStaged
	}
	return nil
}

func sameBranch(a, b Snapshot) bool {
	return a.Head == b.Head && a.Branch == b.Branch
}

func sameStatus(a, b Snapshot) bool {
	return sameBranch(a, b) && a.Busy == b.Busy && a.Upstream == b.Upstream && a.Ahead == b.Ahead && a.Behind == b.Behind &&
		slices.EqualFunc(a.Changes, b.Changes, func(a, b Change) bool {
			return a.Path == b.Path && a.OldPath == b.OldPath && a.Staged == b.Staged && a.Unstaged == b.Unstaged && a.Conflict == b.Conflict
		})
}

func selectedPaths(snapshot Snapshot, ids []string) ([]string, error) {
	var paths []string
	for _, id := range ids {
		index := slices.IndexFunc(snapshot.Changes, func(change Change) bool { return change.ID == id })
		if index < 0 {
			return nil, ErrStale
		}
		change := snapshot.Changes[index]
		if !change.Allowed || change.Conflict || change.Unstaged == "." {
			return nil, ErrDirty
		}
		paths = append(paths, change.Path)
		if change.OldPath != "" {
			paths = append(paths, change.OldPath)
		}
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	if len(strings.Join(paths, "\x00")) > 16<<10 {
		return nil, vault.ErrExceeded
	}
	return paths, nil
}

func (r *Repository) fingerprint(ctx context.Context, paths []string) (map[string]string, error) {
	result := make(map[string]string, len(paths))
	for _, name := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, err := r.workFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			result[name] = "-"
			continue
		}
		if err != nil {
			return nil, err
		}
		hash := sha256.New()
		_, readErr := io.Copy(hash, contextReader{ctx, file})
		if err := errors.Join(readErr, file.Close()); err != nil {
			return nil, err
		}
		result[name] = hex.EncodeToString(hash.Sum(nil))
	}
	return result, nil
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(buffer)
}

func (r *Repository) checkFiles(ctx context.Context, expected map[string]string, paths []string) error {
	actual, err := r.fingerprint(ctx, paths)
	if err != nil {
		return err
	}
	for _, name := range paths {
		if actual[name] != expected[name] {
			return ErrStale
		}
	}
	return nil
}

func (r *Repository) stagedPaths(ctx context.Context) ([]string, error) {
	raw, err := r.run(ctx, MaxDiff, "diff", "--cached", "--name-only", "--no-renames", "--no-ext-diff", "--no-textconv", "-z", "--")
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return []string{}, nil
	}
	paths := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	slices.Sort(paths)
	return paths, nil
}

func (r *Repository) tree(ctx context.Context) (string, error) {
	raw, err := r.run(ctx, 1024, "write-tree")
	tree := strings.TrimSpace(string(raw))
	if err == nil && !oid(tree) {
		err = ErrRepository
	}
	return tree, err
}

func (r *Repository) verifyCommit(ctx context.Context, plan *commitPlan, check DraftCheck) error {
	state, err := r.readStatus(ctx)
	if err != nil {
		return err
	}
	if state.Head != plan.Head || state.Branch != plan.Branch || state.Busy {
		return ErrStale
	}
	if err := check(plan.Paths); err != nil {
		return err
	}
	if err := r.checkFiles(ctx, plan.fingerprint, plan.Paths); err != nil {
		return err
	}
	paths, err := r.stagedPaths(ctx)
	if err != nil {
		return err
	}
	if !slices.Equal(paths, plan.Paths) {
		return ErrStale
	}
	tree, err := r.tree(ctx)
	if err == nil && tree != plan.tree {
		return ErrStale
	}
	return err
}

// commitVerifiedTree commits the approved tree through a private index, so
// concurrent working directory and real index changes are excluded. Normal
// git commit still runs repository hooks and configured signing.
func (r *Repository) commitVerifiedTree(ctx context.Context, plan *commitPlan, options ...string) (bool, error) {
	settings, err := r.Settings()
	if err != nil {
		return false, err
	}
	if !settings.Trusted {
		return false, ErrUntrusted
	}
	dir, err := os.MkdirTemp(r.home, "commit-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	env := append(r.environment(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	run := func(input []byte, args ...string) ([]byte, error) {
		return r.processWithEnv(ctx, settings.gitID, false, MaxDiff, input, env, args...)
	}
	if _, err := run(nil, "read-tree", plan.tree); err != nil {
		return false, err
	}
	state, err := r.readStatus(ctx)
	if err != nil || state.Branch != plan.Branch || state.Head != plan.Head || state.Busy {
		return false, ErrUncertain
	}
	args := append([]string{"commit"}, options...)
	args = append(args, "-F", "-")
	_, err = run([]byte(plan.Message), args...)
	return true, err
}

func (r *Repository) ConfirmCommit(ctx context.Context, id string, check DraftCheck) (CommitResult, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return CommitResult{}, err
	}
	plan := r.commit
	if plan == nil || id != plan.ID || plan.cancelled {
		return CommitResult{}, ErrStale
	}
	plan.cancelled = true
	if err := r.verifyCommit(ctx, plan, check); err != nil {
		return CommitResult{}, err
	}
	attempted, commitErr := r.commitVerifiedTree(ctx, plan)
	if !attempted {
		return CommitResult{}, commitErr
	}
	verifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	state, err := r.Status(verifyCtx)
	if err != nil || state.Branch != plan.Branch {
		return CommitResult{}, ErrUncertain
	}
	if state.Head == plan.Head {
		if commitErr != nil {
			return CommitResult{}, commitErr
		}
		return CommitResult{}, ErrUncertain
	}
	r.commit = nil
	raw, err := r.run(verifyCtx, 8<<10, "show", "-s", "--format=%H %T %P", state.Head, "--")
	expected := strings.Fields(strings.Join([]string{state.Head, plan.tree, plan.Head}, " "))
	if err != nil || !slices.Equal(strings.Fields(string(raw)), expected) {
		return CommitResult{}, ErrUncertain
	}
	return CommitResult{OID: state.Head, Status: state}, nil
}

func (r *Repository) CancelCommit(ctx context.Context, id, action string) (Snapshot, error) {
	if action != "keep" && action != "dismiss" && action != "unstage" {
		return Snapshot{}, vault.ErrOperation
	}
	if action == "dismiss" && (r.commit == nil || r.commit.ID == id) {
		r.commit = nil
		return r.current, nil
	}
	if err := r.requireTrusted(ctx); err != nil {
		return Snapshot{}, err
	}
	plan := r.commit
	if plan == nil || id != plan.ID {
		return Snapshot{}, ErrStale
	}
	plan.cancelled = true
	switch action {
	case "keep":
	case "unstage":
		if plan.Head == "" {
			return Snapshot{}, ErrStaged
		}
		if err := r.verifyCommit(ctx, plan, func([]string) error { return nil }); err != nil {
			return Snapshot{}, err
		}
		_, err := r.run(ctx, MaxDiff, append([]string{"restore", "--staged", "--source=" + plan.Head, "--"}, plan.Paths...)...)
		if err != nil {
			return Snapshot{}, err
		}
		r.commit = nil
	}
	return r.Status(ctx)
}
