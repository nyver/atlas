package gitversion

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"atlas/internal/platform"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

var (
	ErrUnavailable = errors.New("Git executable unavailable")
	ErrUntrusted   = errors.New("repository is untrusted")
	ErrConfig      = errors.New("Git preferences unavailable")
	ErrNested      = errors.New("vault is inside a repository")
	ErrRepository  = errors.New("repository unavailable")
	ErrStale       = errors.New("Git plan or snapshot stale")
	ErrDirty       = errors.New("Git operation blocked by changes")
	ErrStaged      = errors.New("existing staged changes")
	ErrDiverged    = errors.New("branches diverged")
	ErrUpstream    = errors.New("upstream unavailable")
	ErrRemote      = errors.New("Git remote disabled")
	ErrDetached    = errors.New("detached HEAD")
	ErrRejected    = errors.New("Git command rejected")
	ErrAuth        = errors.New("Git authentication failed")
	ErrNetwork     = errors.New("Git connection failed")
	ErrUncertain   = errors.New("verify actual Git state before retrying")
	ErrTimeout     = errors.New("Git command timed out")
	ErrBusy        = errors.New("Git operation in progress")
)

const MaxDiff = 2 << 20

type Settings struct {
	Root               string `json:"root"`
	Available          bool   `json:"available"`
	Exists             bool   `json:"exists"`
	Parent             string `json:"parent"`
	Trusted            bool   `json:"trusted"`
	Remote             bool   `json:"remoteEnabled"`
	InitBranch         string `json:"initBranch"`
	ReadOnly           bool   `json:"readOnly"`
	AutoCommit         bool   `json:"autoCommit"`
	AutoCommitAll      bool   `json:"autoCommitAll"`
	AutoCommitTemplate string `json:"autoCommitTemplate"`
	gitID              string
}

type preferences struct {
	Version            int    `json:"version"`
	RootID             string `json:"rootId"`
	GitID              string `json:"gitId"`
	Remote             bool   `json:"remoteEnabled"`
	AutoCommit         bool   `json:"autoCommit,omitempty"`
	AutoCommitAll      bool   `json:"autoCommitAll,omitempty"`
	AutoCommitTemplate string `json:"autoCommitTemplate,omitempty"`
}

// Repository belongs to one workspace session. Its caller serializes access.
type Repository struct {
	root, rootID, home, exe string
	current                 Snapshot
	files                   map[string]string
	commit                  *commitPlan
	sync                    *syncPlan
	merge                   *mergePlan
	mergeHook               func(string) error
	autoCommitUncertain     bool
	history                 *historyPage
	rasterizeSVG            func(context.Context, []byte) (vault.Asset, error)
}

func New(w *vault.Workspace, rasterizeSVG func(context.Context, []byte) (vault.Asset, error)) *Repository {
	return &Repository{root: w.RootPath, rootID: w.RootIdentity, home: w.DataDir,
		exe: installedGit(w.RootPath), rasterizeSVG: rasterizeSVG}
}

func installedGit(root string) string {
	for _, directory := range []string{os.Getenv("ProgramW6432"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
		if !filepath.IsAbs(directory) {
			continue
		}
		cmd := filepath.Join(directory, "Git", "cmd")
		if vault.Overlaps(root, cmd) {
			continue
		}
		dir, err := platform.OpenDirectory(cmd)
		if err != nil {
			continue
		}
		info, err := dir.Stat("git.exe")
		dir.Close()
		if err == nil && !info.Directory {
			return filepath.Join(cmd, "git.exe")
		}
	}
	return ""
}

func (r *Repository) openRoot() (*platform.Directory, error) {
	dir, err := platform.OpenDirectory(r.root)
	if err != nil {
		return nil, err
	}
	if dir.Info.ID != r.rootID {
		dir.Close()
		return nil, platform.ErrBoundary
	}
	return dir, nil
}

func (r *Repository) Settings() (Settings, error) {
	dir, err := r.openRoot()
	if err != nil {
		return Settings{}, err
	}
	defer dir.Close()
	state := Settings{Root: r.root, Available: r.exe != "", InitBranch: "main", AutoCommitTemplate: DefaultAutoCommitTemplate}
	marker, err := dir.Stat(".git")
	if errors.Is(err, fs.ErrNotExist) {
		state.Parent, err = repositoryParent(r.root)
		return state, err
	}
	if err != nil {
		return Settings{}, err
	}
	state.Exists = true
	state.gitID = marker.ID
	pref, err := r.preferences()
	if err != nil {
		return Settings{}, err
	}
	state.Trusted = pref.RootID == r.rootID && pref.GitID == marker.ID
	state.Remote = state.Trusted && pref.Remote
	if state.Trusted {
		state.AutoCommit = pref.AutoCommit
		state.AutoCommitAll = pref.AutoCommitAll
		if pref.AutoCommitTemplate != "" {
			state.AutoCommitTemplate = pref.AutoCommitTemplate
		}
	}
	return state, nil
}

func (r *Repository) SetAutoCommit(ctx context.Context, enabled, all bool, template string) (Settings, error) {
	state, err := r.Settings()
	if err != nil {
		return Settings{}, err
	}
	if !state.Trusted {
		return Settings{}, ErrUntrusted
	}
	if _, err := PreviewAutoCommit(template); err != nil {
		return Settings{}, err
	}
	if enabled || all {
		if err := r.verifyTop(ctx, state.gitID); err != nil {
			return Settings{}, err
		}
	}
	if all {
		enabled = false
	}
	pref, err := r.preferences()
	if err != nil {
		return Settings{}, err
	}
	checked, err := r.Settings()
	if err != nil {
		return Settings{}, err
	}
	if checked.gitID != state.gitID || !checked.Trusted || pref.RootID != r.rootID || pref.GitID != state.gitID {
		return Settings{}, ErrStale
	}
	pref.AutoCommit, pref.AutoCommitAll, pref.AutoCommitTemplate = enabled, all, template
	if err := vault.WriteJSON(r.preferencesPath(), pref); err != nil {
		return Settings{}, err
	}
	return r.Settings()
}

func (r *Repository) AutoCommitSettings() (Settings, error) {
	pref, err := r.preferences()
	if err != nil || (!pref.AutoCommit && !pref.AutoCommitAll) {
		return Settings{}, err
	}
	return r.Settings()
}

func repositoryParent(root string) (string, error) {
	for current := root; filepath.Dir(current) != current; {
		current = filepath.Dir(current)
		parent, err := platform.OpenDirectory(current)
		if err != nil {
			return "", err
		}
		_, err = parent.Stat(".git")
		parent.Close()
		if err == nil {
			return current, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return "", nil
}

func (r *Repository) preferencesPath() string {
	return filepath.Join(r.home, "git.json")
}

func (r *Repository) preferences() (preferences, error) {
	var pref preferences
	err := vault.ReadJSON(r.preferencesPath(), &pref)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return preferences{Version: 1}, nil
	case err != nil || pref.Version != 1:
		return preferences{}, ErrConfig
	default:
		return pref, nil
	}
}

func (r *Repository) SetTrust(ctx context.Context, expectedRoot string, trusted bool) (Settings, error) {
	if expectedRoot != r.root {
		return Settings{}, ErrStale
	}
	if !trusted && r.commit != nil {
		return Settings{}, ErrStaged
	}
	dir, err := r.openRoot()
	if err != nil {
		return Settings{}, err
	}
	defer dir.Close()
	pref, err := r.preferences()
	if err != nil {
		return Settings{}, err
	}
	if trusted {
		marker, err := dir.Stat(".git")
		if err != nil {
			return Settings{}, err
		}
		if err := r.verifyTop(ctx, marker.ID); err != nil {
			return Settings{}, err
		}
		if after, err := dir.Stat(".git"); err != nil || after.ID != marker.ID {
			return Settings{}, ErrStale
		}
		if pref.RootID != r.rootID || pref.GitID != marker.ID {
			pref = preferences{Version: 1, RootID: r.rootID, GitID: marker.ID}
		}
	} else {
		pref = preferences{Version: 1}
	}
	if err := vault.WriteJSON(r.preferencesPath(), pref); err != nil {
		return Settings{}, err
	}
	r.current, r.sync, r.history = Snapshot{}, nil, nil
	r.autoCommitUncertain = false
	return r.Settings()
}

func (r *Repository) SetRemote(enabled bool) (Settings, error) {
	state, err := r.Settings()
	if err != nil {
		return Settings{}, err
	}
	if !state.Trusted {
		return Settings{}, ErrUntrusted
	}
	pref, err := r.preferences()
	if err != nil {
		return Settings{}, err
	}
	pref.Remote = enabled
	if err := vault.WriteJSON(r.preferencesPath(), pref); err != nil {
		return Settings{}, err
	}
	r.sync = nil
	return r.Settings()
}

func (r *Repository) Init(ctx context.Context, expectedRoot, branch string) (Settings, error) {
	state, err := r.Settings()
	if err != nil {
		return Settings{}, err
	}
	if state.Root != expectedRoot || state.Exists || branch != state.InitBranch {
		return Settings{}, ErrStale
	}
	if state.Parent != "" {
		return Settings{}, ErrNested
	}
	err = r.processInit(ctx, branch)
	if err != nil {
		return Settings{}, err
	}
	return r.SetTrust(ctx, state.Root, true)
}

func (r *Repository) processInit(ctx context.Context, branch string) error {
	_, err := r.process(ctx, "", false, MaxDiff, nil, "init", "--initial-branch="+branch)
	return err
}

func (r *Repository) verifyTop(ctx context.Context, gitID string) error {
	output, err := r.process(ctx, gitID, false, MaxDiff, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Clean(strings.TrimRight(string(output), "\r\n")), r.root) {
		return ErrNested
	}
	return nil
}

func (r *Repository) run(ctx context.Context, limit int64, args ...string) ([]byte, error) {
	return r.command(ctx, false, limit, nil, args...)
}

func (r *Repository) command(ctx context.Context, remote bool, limit int64, input []byte, args ...string) ([]byte, error) {
	state, err := r.Settings()
	if err != nil {
		return nil, err
	}
	if !state.Available {
		return nil, ErrUnavailable
	}
	if !state.Trusted {
		return nil, ErrUntrusted
	}
	if remote && !state.Remote {
		return nil, ErrRemote
	}
	return r.process(ctx, state.gitID, remote, limit, input, args...)
}

func (r *Repository) process(ctx context.Context, gitID string, remote bool, limit int64, input []byte, args ...string) ([]byte, error) {
	return r.processWithEnv(ctx, gitID, remote, limit, input, r.environment(), args...)
}

func (r *Repository) processWithEnv(ctx context.Context, gitID string, remote bool, limit int64, input []byte, env []string, args ...string) ([]byte, error) {
	if r.exe == "" {
		return nil, ErrUnavailable
	}
	dir, err := r.openRoot()
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	marker, markerErr := dir.Stat(".git")
	if gitID != "" {
		if markerErr != nil || marker.ID != gitID {
			return nil, ErrStale
		}
		if marker.Directory {
			if err := dir.Descend(".git", marker.ID); err != nil {
				return nil, err
			}
		}
	} else if !errors.Is(markerErr, fs.ErrNotExist) {
		return nil, ErrStale
	}

	timeout := 12 * time.Second
	if remote {
		timeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	prefix := []string{"--no-pager", "--no-optional-locks", "--literal-pathspecs", "-c", "color.ui=false",
		"-c", "core.fsmonitor=false", "-c", "core.quotePath=false", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}
	output, err := platform.RunProcess(ctx, r.exe, r.root, append(prefix, args...), env, input, limit, 128<<10)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return nil, ErrTimeout
	case errors.Is(err, platform.ErrProcessLimit):
		return nil, vault.ErrExceeded
	case err != nil:
		return nil, err
	case output.ExitCode != 0:
		return nil, gitError(output.Stderr)
	default:
		return output.Stdout, nil
	}
}

func (r *Repository) environment() []string {
	system := os.Getenv("SystemRoot")
	installation := filepath.Dir(filepath.Dir(r.exe))
	env := []string{"PATH=" + strings.Join([]string{filepath.Dir(r.exe), filepath.Join(installation, "usr", "bin"),
		filepath.Join(installation, "mingw64", "bin"), filepath.Join(system, "System32"), system}, ";"),
		"TEMP=" + r.home, "TMP=" + r.home, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never",
		"GIT_CEILING_DIRECTORIES=" + filepath.Dir(r.root), "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1"}
	for _, key := range []string{"USERPROFILE", "HOMEDRIVE", "HOMEPATH", "LOCALAPPDATA", "APPDATA", "USERNAME", "COMSPEC", "SSH_AUTH_SOCK"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	if home := os.Getenv("USERPROFILE"); home != "" {
		env = append(env, "HOME="+home)
	}
	return env
}

func gitError(stderr []byte) error {
	reason := strings.ToLower(string(stderr))
	switch {
	case strings.Contains(reason, "not possible to fast-forward"), strings.Contains(reason, "non-fast-forward"):
		return ErrDiverged
	case strings.Contains(reason, "authentication failed"), strings.Contains(reason, "permission denied"),
		strings.Contains(reason, "could not read username"), strings.Contains(reason, "403"):
		return ErrAuth
	case strings.Contains(reason, "could not resolve"), strings.Contains(reason, "failed to connect"),
		strings.Contains(reason, "connection"), strings.Contains(reason, "unexpected disconnect"):
		return ErrNetwork
	default:
		return ErrRejected
	}
}

type Change struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	OldPath  string `json:"oldPath"`
	Staged   string `json:"staged"`
	Unstaged string `json:"unstaged"`
	Conflict bool   `json:"conflict"`
	Allowed  bool   `json:"allowed"`
}

type Snapshot struct {
	ID       string   `json:"id"`
	Head     string   `json:"head"`
	Branch   string   `json:"branch"`
	Upstream string   `json:"upstream"`
	Ahead    int      `json:"ahead"`
	Behind   int      `json:"behind"`
	Busy     bool     `json:"busy"`
	Changes  []Change `json:"changes"`
}

func (r *Repository) Status(ctx context.Context) (Snapshot, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return Snapshot{}, err
	}
	state, err := r.readStatus(ctx)
	if err == nil {
		r.files = make(map[string]string)
		for i, change := range state.Changes {
			if err := ctx.Err(); err != nil {
				return Snapshot{}, err
			}
			if !change.Allowed || change.Unstaged == "." {
				continue
			}
			paths := []string{change.Path}
			if change.OldPath != "" {
				paths = append(paths, change.OldPath)
			}
			hashes, readErr := r.fingerprint(ctx, paths)
			if readErr != nil {
				state.Changes[i].Allowed = false
				continue
			}
			for name, hash := range hashes {
				r.files[name] = hash
			}
		}
		r.current = state
		r.autoCommitUncertain = false
	}
	return state, err
}

func (r *Repository) requireTrusted(ctx context.Context) error {
	state, err := r.Settings()
	switch {
	case err != nil:
		return err
	case !state.Available:
		return ErrUnavailable
	case !state.Trusted:
		return ErrUntrusted
	default:
		return r.verifyTop(ctx, state.gitID)
	}
}

func (r *Repository) readStatus(ctx context.Context) (Snapshot, error) {
	raw, err := r.run(ctx, 8<<20, "status", "--porcelain=v2", "-z", "--branch", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return Snapshot{}, err
	}
	state, err := parseStatus(raw)
	if err != nil {
		return Snapshot{}, err
	}
	args := []string{"rev-parse", "--path-format=absolute"}
	for _, name := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer", "BISECT_LOG", "index.lock"} {
		args = append(args, "--git-path", name)
	}
	raw, err = r.run(ctx, 16<<10, args...)
	if err != nil {
		return Snapshot{}, err
	}
	for name := range strings.SplitSeq(strings.TrimRight(string(raw), "\r\n"), "\n") {
		_, err = os.Lstat(strings.TrimSuffix(name, "\r"))
		if !errors.Is(err, fs.ErrNotExist) {
			state.Busy = true
			break
		}
	}
	return state, nil
}

func parseStatus(raw []byte) (Snapshot, error) {
	state := Snapshot{ID: uuid.NewString(), Changes: []Change{}}
	records := strings.Split(string(raw), "\x00")
	for i := 0; i < len(records); i++ {
		line := records[i]
		if line == "" {
			continue
		}
		record, value, ok := strings.Cut(line, " ")
		if !ok {
			return Snapshot{}, ErrRepository
		}
		change := Change{ID: uuid.NewString(), Staged: ".", Unstaged: "."}
		switch record {
		case "#":
			key, value, _ := strings.Cut(value, " ")
			switch key {
			case "branch.oid":
				if value != "(initial)" {
					state.Head = value
				}
			case "branch.head":
				if value != "(detached)" {
					state.Branch = value
				}
			case "branch.upstream":
				state.Upstream = value
			case "branch.ab":
				ahead, behind, _ := strings.Cut(value, " ")
				state.Ahead, _ = strconv.Atoi(strings.TrimPrefix(ahead, "+"))
				state.Behind, _ = strconv.Atoi(strings.TrimPrefix(behind, "-"))
			}
			continue
		case "?":
			change.Path, change.Unstaged = value, "?"
		case "1", "2", "u":
			count := map[string]int{"1": 8, "2": 9, "u": 10}[record]
			fields := strings.SplitN(value, " ", count)
			if len(fields) != count || len(fields[0]) != 2 {
				return Snapshot{}, ErrRepository
			}
			change.Staged, change.Unstaged = fields[0][:1], fields[0][1:]
			change.Conflict = record == "u"
			change.Path = fields[count-1]
			if record == "2" {
				i++
				if i >= len(records) || records[i] == "" {
					return Snapshot{}, ErrRepository
				}
				change.OldPath = records[i]
			}
			change.Allowed = fields[1] == "N..."
			modeEnd := 5
			if record == "u" {
				modeEnd = 6
			}
			for _, mode := range fields[2:modeEnd] {
				change.Allowed = change.Allowed && (mode == "000000" || regularMode(mode))
			}
		default:
			return Snapshot{}, ErrRepository
		}
		change.Allowed = (record == "?" || change.Allowed) && safePath(change.Path) && (change.OldPath == "" || safePath(change.OldPath))
		state.Changes = append(state.Changes, change)
	}
	return state, nil
}

func safePath(name string) bool {
	return utf8.ValidString(name) && vault.GitPathAllowed(name)
}
