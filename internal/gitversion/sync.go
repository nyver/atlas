package gitversion

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

type SyncReview struct {
	ID      string   `json:"id"`
	Action  string   `json:"action"`
	Remote  string   `json:"remote"`
	Branch  string   `json:"branch"`
	Target  string   `json:"target"`
	Head    string   `json:"head"`
	Commits []Commit `json:"commits"`
	Paths   []string `json:"paths"`
}

type destination struct {
	remote, ref, tracking, oid, url string
}

type syncPlan struct {
	SyncReview
	destination destination
}

func (r *Repository) destination(ctx context.Context, state Snapshot, action string) (destination, error) {
	if state.Branch == "" {
		return destination{}, ErrDetached
	}
	if state.Head == "" || state.Upstream == "" {
		return destination{}, ErrUpstream
	}
	raw, err := r.run(ctx, 32<<10, "for-each-ref", "--count=1",
		"--format=%(upstream:remotename)%00%(upstream:remoteref)%00%(upstream)", "refs/heads/"+state.Branch)
	if err != nil {
		return destination{}, err
	}
	fields := strings.Split(strings.TrimRight(string(raw), "\r\n"), "\x00")
	if len(fields) != 3 || !remoteName(fields[0]) || !strings.HasPrefix(fields[1], "refs/heads/") ||
		!strings.HasPrefix(fields[2], "refs/remotes/"+fields[0]+"/") {
		return destination{}, ErrUpstream
	}
	target := destination{remote: fields[0], ref: fields[1], tracking: fields[2]}
	args := []string{"remote", "get-url", "--all"}
	if action == "push" {
		args = append(args, "--push")
	}
	raw, err = r.run(ctx, 64<<10, append(args, target.remote)...)
	target.url = strings.TrimRight(string(raw), "\r\n")
	if err != nil || target.url == "" || strings.ContainsAny(target.url, "\r\n\x00") {
		return destination{}, ErrUpstream
	}
	raw, err = r.run(ctx, 1024, "rev-parse", "--verify", target.tracking)
	if err != nil {
		if action == "fetch" && errors.Is(err, ErrRejected) {
			return target, nil
		}
		return destination{}, ErrUpstream
	}
	target.oid = strings.TrimSpace(string(raw))
	if !oid(target.oid) {
		return destination{}, ErrUpstream
	}
	return target, nil
}

func remoteName(name string) bool {
	if name == "" || strings.HasPrefix(name, "-") || name == "." {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._/-", c)) {
			return false
		}
	}
	return true
}

func (r *Repository) checkSync(ctx context.Context, action string, check DraftCheck) (Snapshot, destination, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return Snapshot{}, destination{}, err
	}
	settings, err := r.Settings()
	if err != nil || !settings.Remote {
		if err == nil {
			err = ErrRemote
		}
		return Snapshot{}, destination{}, err
	}
	switch action {
	case "fetch", "push", "pull":
	default:
		return Snapshot{}, destination{}, vault.ErrOperation
	}
	state, err := r.readStatus(ctx)
	if err != nil {
		return Snapshot{}, destination{}, err
	}
	if action == "pull" {
		if state.Busy || len(state.Changes) != 0 || r.commit != nil {
			return Snapshot{}, destination{}, ErrDirty
		}
		if err := check(nil); err != nil {
			return Snapshot{}, destination{}, err
		}
	}
	if action != "fetch" && state.Ahead > 0 && state.Behind > 0 {
		return Snapshot{}, destination{}, ErrDiverged
	}
	target, err := r.destination(ctx, state, action)
	return state, target, err
}

func (r *Repository) PrepareSync(ctx context.Context, action string, check DraftCheck) (SyncReview, error) {
	if r.sync != nil {
		return SyncReview{}, ErrBusy
	}
	state, target, err := r.checkSync(ctx, action, check)
	if err != nil {
		return SyncReview{}, err
	}
	review := SyncReview{uuid.NewString(), action, target.remote, state.Branch, target.ref, state.Head, []Commit{}, []string{}}
	if action == "push" {
		if state.Behind > 0 {
			return SyncReview{}, ErrDiverged
		}
		commitRange := target.oid + ".." + state.Head
		raw, err := r.run(ctx, MaxDiff, "log", "-z", logFormat, commitRange, "--")
		if err != nil {
			return SyncReview{}, err
		}
		review.Commits, err = parseLog(raw, "")
		if err != nil {
			return SyncReview{}, err
		}
		raw, err = r.run(ctx, MaxDiff, "log", "--format=", "--name-only", "--no-renames", "-m", "-z", commitRange, "--")
		if err != nil {
			return SyncReview{}, err
		}
		for name := range strings.SplitSeq(string(raw), "\x00") {
			if name != "" {
				review.Paths = append(review.Paths, strings.ToValidUTF8(name, "�"))
			}
		}
		slices.Sort(review.Paths)
		review.Paths = slices.Compact(review.Paths)
	}
	r.sync = &syncPlan{review, target}
	return review, nil
}

func (r *Repository) CancelSync(id string) error {
	if r.sync == nil || r.sync.ID != id {
		return ErrStale
	}
	r.sync = nil
	return nil
}

func (r *Repository) SyncAction(id string) string {
	if r.sync != nil && r.sync.ID == id {
		return r.sync.Action
	}
	return ""
}

type SyncResult struct {
	Status     Snapshot `json:"status"`
	Unsafe     bool     `json:"unsafe"`
	Relation   string   `json:"relation,omitempty"`   // equal, ahead, behind, diverged
	NextAction string   `json:"nextAction,omitempty"` // none, push, pull, merge
	Reconciled bool     `json:"-"`
}

func syncRelation(state Snapshot) (string, string) {
	switch {
	case state.Ahead == 0 && state.Behind == 0:
		return "equal", "none"
	case state.Ahead > 0 && state.Behind == 0:
		return "ahead", "push"
	case state.Ahead == 0 && state.Behind > 0:
		return "behind", "pull"
	default:
		return "diverged", "merge"
	}
}

func (r *Repository) ConfirmSync(ctx context.Context, id string, check DraftCheck) (SyncResult, error) {
	plan := r.sync
	if plan == nil || id != plan.ID {
		return SyncResult{}, ErrStale
	}
	r.sync = nil
	state, target, err := r.checkSync(ctx, plan.Action, check)
	if err != nil {
		return SyncResult{}, err
	}
	if state.Branch != plan.Branch || state.Head != plan.Head || target != plan.destination {
		return SyncResult{}, ErrStale
	}
	var args []string
	switch plan.Action {
	case "fetch":
		args = []string{"fetch", "--no-tags", "--no-prune", "--no-prune-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--refmap=", "--",
			target.remote, "+" + target.ref + ":" + target.tracking}
	case "pull":
		args = []string{"pull", "--ff-only", "--no-rebase", "--no-autostash", "--no-recurse-submodules", "--no-tags", "--",
			target.remote, target.ref}
	case "push":
		args = []string{"-c", "remote." + target.remote + ".mirror=false", "push", "--no-follow-tags", "--recurse-submodules=no",
			"--", target.remote, plan.Head + ":" + target.ref}
	}
	_, commandErr := r.command(ctx, true, MaxDiff, nil, args...)
	verifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	after, statusErr := r.Status(verifyCtx)
	result := SyncResult{Status: after, Reconciled: true, Unsafe: plan.Action == "pull" && (statusErr != nil || after.Busy || len(after.Changes) != 0)}
	if statusErr != nil || result.Unsafe || after.Branch != plan.Branch {
		return result, ErrUncertain
	}
	if plan.Action == "fetch" && commandErr == nil {
		result.Relation, result.NextAction = syncRelation(after)
	}
	if commandErr != nil {
		if plan.Action == "push" && !errors.Is(commandErr, ErrAuth) && !errors.Is(commandErr, ErrDiverged) {
			return result, errors.Join(ErrUncertain, commandErr)
		}
		return result, commandErr
	}
	return result, nil
}
