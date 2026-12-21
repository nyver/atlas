package gitversion

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"atlas/internal/platform"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type MergeResult struct {
	Status      Snapshot `json:"status"`
	OID         string   `json:"oid,omitempty"`
	Paths       []string `json:"paths"`
	OperationID string   `json:"operationId,omitempty"`
	Unsafe      bool     `json:"unsafe"`
	Reconciled  bool     `json:"-"`
}

type MergeRecovery struct {
	State       string   `json:"state"` // none, completed, interrupted, unsafe
	OperationID string   `json:"operationId,omitempty"`
	PlanID      string   `json:"planId,omitempty"`
	Branch      string   `json:"branch,omitempty"`
	LocalOID    string   `json:"localOid,omitempty"`
	RemoteOID   string   `json:"remoteOid,omitempty"`
	ResultTree  string   `json:"resultTree,omitempty"`
	ResultOID   string   `json:"resultOid,omitempty"`
	Phase       string   `json:"phase,omitempty"`
	Paths       []string `json:"paths"`
	CanContinue bool     `json:"canContinue"`
	CanCancel   bool     `json:"canCancel"`
	Unsafe      bool     `json:"unsafe"`
	Message     string   `json:"message,omitempty"`
	Reconciled  bool     `json:"-"`
}

type journalResultFile struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Mode   string `json:"mode,omitempty"`
	OID    string `json:"oid,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

type journalPathVersions struct {
	Path   string `json:"path"`
	Base   string `json:"base,omitempty"`
	Local  string `json:"local,omitempty"`
	Remote string `json:"remote,omitempty"`
}

type mergeJournal struct {
	Version       int                   `json:"version"`
	OperationID   string                `json:"operationId"`
	PlanID        string                `json:"planId"`
	RootID        string                `json:"rootId"`
	GitID         string                `json:"gitId"`
	Branch        string                `json:"branch"`
	Remote        string                `json:"remote"`
	Target        string                `json:"target"`
	LocalOID      string                `json:"localOid"`
	RemoteOID     string                `json:"remoteOid"`
	BaseOID       string                `json:"baseOid"`
	LocalTree     string                `json:"localTree"`
	IndexTree     string                `json:"indexTree"`
	ResultTree    string                `json:"resultTree"`
	MidTree       string                `json:"midTree,omitempty"`
	Phase         string                `json:"phase"`
	Message       string                `json:"message"`
	Paths         []string              `json:"paths"`
	ResultFiles   []journalResultFile   `json:"resultFiles"`
	PathVersions  []journalPathVersions `json:"pathVersions,omitempty"`
	Backups       []backupEntry         `json:"backups"`
	Checksums     map[string]string     `json:"checksums,omitempty"`
	MidChecksums  map[string]string     `json:"midChecksums,omitempty"`
	ResultDigests map[string]string     `json:"resultDigests,omitempty"`
	UpdatedAt     string                `json:"updatedAt"`
}

const (
	journalPrepared    = "prepared"
	journalBackedUp    = "backed_up"
	journalMergeStart  = "merge_started"
	journalApplying    = "applying"
	journalFilesDone   = "files_applied"
	journalStaging     = "staging"
	journalIndexDone   = "index_staged"
	journalTreeChecked = "tree_verified"
	journalCommitting  = "committing"
	journalCommitted   = "committed"
)

var errMergeCrash = errors.New("merge test interruption")

func mergeMessage(branch, remote, target string) string {
	short := target
	if idx := strings.LastIndex(target, "/"); idx >= 0 && idx+1 < len(target) {
		short = target[idx+1:]
	}
	return fmt.Sprintf("Слияние ветки %s с %s/%s", branch, remote, short)
}

func (r *Repository) mergeJournalPath() ([]string, error) {
	if _, err := openProfileSubdir(r.home, false); err != nil {
		return nil, err
	}
	return []string{mergeDirName, "journal.json"}, nil
}

func (r *Repository) readJournal() (*mergeJournal, error) {
	dir, err := openProfileSubdir(r.home, false, mergeDirName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Join(ErrBackup, err)
	}
	defer dir.Close()
	file, info, err := dir.OpenFile("journal.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info.Links != 1 || info.Size > 4<<20 || info.Size < 0 {
		return nil, ErrMergeUnsafe
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4<<20+1))
	if err != nil || len(raw) > 4<<20 {
		return nil, ErrMergeUnsafe
	}
	var journal mergeJournal
	if err := json.Unmarshal(raw, &journal); err != nil || journal.Version != 1 || !validOpaqueID(journal.OperationID) {
		return nil, ErrMergeUnsafe
	}
	return &journal, nil
}

func (r *Repository) writeJournal(journal *mergeJournal) error {
	journal.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	raw, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return err
	}
	dir, err := openProfileSubdir(r.home, true, mergeDirName)
	if err != nil {
		return errors.Join(ErrBackup, err)
	}
	defer dir.Close()
	temp := ".tmp-journal-" + uuid.NewString()[:8]
	file, err := dir.CreateFile(temp)
	if err != nil {
		return errors.Join(ErrBackup, err)
	}
	_, writeErr := file.Write(raw)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		_ = dir.Remove(temp)
		return errors.Join(ErrBackup, err)
	}
	if _, statErr := dir.Stat("journal.json"); errors.Is(statErr, fs.ErrNotExist) {
		err = dir.Publish(temp, "journal.json")
	} else if statErr != nil {
		err = statErr
	} else {
		backup := ".tmp-journal-old-" + uuid.NewString()[:8]
		err = dir.Replace("journal.json", temp, backup)
		if err == nil {
			_ = dir.Remove(backup)
		}
	}
	if err != nil {
		_ = dir.Remove(temp)
		return errors.Join(ErrBackup, err)
	}
	return nil
}

func (r *Repository) removeJournal() error {
	dir, err := openProfileSubdir(r.home, false, mergeDirName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	err = dir.Remove("journal.json")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// mergePhase is called after the journal has recorded the new phase and before
// the corresponding irreversible action. Tests can inject an interruption.
func (r *Repository) mergePhase(journal *mergeJournal, phase string) error {
	journal.Phase = phase
	if err := r.writeJournal(journal); err != nil {
		return err
	}
	if r.mergeHook != nil {
		if err := r.mergeHook(phase); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) revParse(ctx context.Context, spec string) (string, bool, error) {
	raw, err := r.run(ctx, 1024, "rev-parse", "-q", "--verify", spec)
	if err != nil {
		if errors.Is(err, ErrRejected) {
			return "", false, nil
		}
		return "", false, err
	}
	value := strings.TrimSpace(string(raw))
	if !oid(value) {
		return "", false, nil
	}
	return value, true, nil
}

func (r *Repository) commitInfo(ctx context.Context, commit string) (tree string, parents []string, err error) {
	raw, err := r.run(ctx, 8<<10, "show", "-s", "--format=%T %P", commit, "--")
	if err != nil {
		return "", nil, err
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 || !oid(fields[0]) {
		return "", nil, ErrRepository
	}
	for _, parent := range fields[1:] {
		if !oid(parent) {
			return "", nil, ErrRepository
		}
		parents = append(parents, parent)
	}
	return fields[0], parents, nil
}

func (r *Repository) gitShowFile(ctx context.Context, commit, name string, limit int64) ([]byte, error) {
	raw, err := r.run(ctx, 32<<10, "ls-tree", "-z", commit, "--", name)
	if err != nil || len(raw) == 0 {
		if err == nil {
			return nil, fs.ErrNotExist
		}
		return nil, err
	}
	header, filename, ok := strings.Cut(strings.TrimSuffix(string(raw), "\x00"), "\t")
	fields := strings.Fields(header)
	if !ok || filename != name || len(fields) != 3 || fields[1] != "blob" || !regularMode(fields[0]) || !oid(fields[2]) {
		return nil, vault.ErrUnsupported
	}
	return r.run(ctx, limit, "cat-file", "blob", fields[2])
}

func (r *Repository) hashBlob(ctx context.Context, raw []byte) (string, error) {
	out, err := r.command(ctx, false, 1024, raw, "hash-object", "-w", "--no-filters", "--stdin")
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(out))
	if !oid(value) {
		return "", ErrRepository
	}
	return value, nil
}

func (r *Repository) buildResultTree(ctx context.Context, localOID, gitID string, result map[string]planBlob, order []string) (string, error) {
	dir, err := os.MkdirTemp(r.home, "merge-tree-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	env := append(r.environment(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	run := func(args ...string) ([]byte, error) {
		return r.processWithEnv(ctx, gitID, false, MaxDiff, nil, env, args...)
	}
	if _, err := run("read-tree", localOID); err != nil {
		return "", err
	}
	for _, name := range order {
		blob := result[name]
		if !blob.exists {
			if _, err := run("update-index", "--force-remove", "--", name); err != nil {
				return "", err
			}
			continue
		}
		info := blob.mode + "," + blob.oid + "," + name
		if _, err := run("update-index", "--add", "--cacheinfo", info); err != nil {
			return "", err
		}
	}
	raw, err := run("write-tree")
	if err != nil {
		return "", err
	}
	tree := strings.TrimSpace(string(raw))
	if !oid(tree) {
		return "", ErrRepository
	}
	return tree, nil
}

func verifyMergeContent(ctx context.Context, reader io.Reader, expected string) error {
	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx, reader}); err != nil {
		return err
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != expected {
		return ErrMergeUnsafe
	}
	return ctx.Err()
}

func (r *Repository) writeWorktreeFile(ctx context.Context, name string, raw []byte, expected string) error {
	if !safePath(name) {
		return platform.ErrBoundary
	}
	root, err := r.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	parent := path.Dir(name)
	base := path.Base(name)
	if parent != "." {
		for _, part := range strings.Split(parent, "/") {
			info, statErr := root.Stat(part)
			if errors.Is(statErr, fs.ErrNotExist) {
				if err := root.CreateDir(part); err != nil && !errors.Is(err, fs.ErrExist) {
					return err
				}
			} else if statErr != nil {
				return statErr
			} else if !info.Directory {
				return platform.ErrBoundary
			}
			if err := root.Descend(part, ""); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	temp := ".atlas-save-" + uuid.NewString()
	file, err := root.CreateFile(temp)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(raw)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		_ = root.Remove(temp)
		return err
	}
	defer root.Remove(temp)
	if expected == "-" {
		// Exclusive publication also rejects a concurrent creation.
		if err := root.Publish(temp, base); err != nil {
			return err
		}
	} else {
		current, _, err := root.OpenFile(base)
		if err != nil {
			return err
		}
		if err := errors.Join(verifyMergeContent(ctx, current, expected), current.Close()); err != nil {
			return err
		}
		backup := ".atlas-old-" + uuid.NewString()
		if err := root.Replace(base, temp, backup); err != nil {
			return err
		}
		// ReplaceFile can displace an edit made after the last read. Keep
		// that version in the directory and block committing on mismatch.
		if err := root.RemoveVerified(backup, func(reader io.Reader) error {
			return verifyMergeContent(ctx, reader, expected)
		}); err != nil {
			return errors.Join(ErrMergeUnsafe, err)
		}
	}
	verify, err := r.workBytes(name, int64(len(raw))+1)
	if err != nil || len(verify) != len(raw) || backupDigest(verify) != backupDigest(raw) {
		return errors.Join(ErrMergeUnsafe, err)
	}
	return nil
}

func (r *Repository) removeWorktreeFile(ctx context.Context, name, expected string) error {
	if !safePath(name) {
		return platform.ErrBoundary
	}
	root, err := r.openRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	parent := path.Dir(name)
	if parent != "." {
		for _, part := range strings.Split(parent, "/") {
			if err := root.Descend(part, ""); err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
		}
	}
	return root.RemoveVerified(path.Base(name), func(reader io.Reader) error {
		return verifyMergeContent(ctx, reader, expected)
	})
}

func (r *Repository) writeWorktreeResults(ctx context.Context, files map[string]planBlob, journal *mergeJournal) error {
	expected := journal.MidChecksums
	if expected == nil {
		expected = journal.Checksums
	}
	for _, name := range journal.Paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		blob := files[name]
		actual, err := r.fingerprint(ctx, []string{name})
		if err != nil {
			return err
		}
		// A resumed operation can already have published part of the result.
		if (!blob.exists && actual[name] == "-") || (blob.exists && actual[name] == journal.ResultDigests[name]) {
			continue
		}
		if actual[name] != expected[name] {
			return ErrMergeUnsafe
		}
		if !blob.exists {
			if err := r.removeWorktreeFile(ctx, name, expected[name]); err != nil {
				return err
			}
			continue
		}
		raw := blob.raw
		if raw == nil && blob.oid != "" {
			var err error
			raw, err = r.run(ctx, MaxDiff, "cat-file", "blob", blob.oid)
			if err != nil {
				return err
			}
		}
		if err := r.writeWorktreeFile(ctx, name, raw, expected[name]); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) stageMergeIndex(ctx context.Context, gitID string, plan *mergePlan) error {
	order := make([]string, 0, len(plan.files))
	for _, file := range plan.files {
		order = append(order, file.path)
		blob := plan.resultFiles[file.path]
		if !blob.exists {
			if _, err := r.run(ctx, MaxDiff, "update-index", "--force-remove", "--", file.path); err != nil {
				return err
			}
			continue
		}
		info := blob.mode + "," + blob.oid + "," + file.path
		if _, err := r.run(ctx, MaxDiff, "update-index", "--add", "--cacheinfo", info); err != nil {
			return err
		}
	}
	tree, err := r.tree(ctx)
	if err != nil {
		return err
	}
	if tree != plan.resultTree {
		return ErrMergeUnsafe
	}
	return nil
}

func (r *Repository) verifyResultWorktree(ctx context.Context, plan *mergePlan) error {
	for _, file := range plan.files {
		blob := plan.resultFiles[file.path]
		raw, err := r.workBytes(file.path, MaxDiff)
		if !blob.exists {
			if err == nil {
				return ErrStale
			}
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
		if err != nil || backupDigest(raw) != backupDigest(blob.raw) {
			return errors.Join(ErrStale, err)
		}
	}
	return nil
}

func (r *Repository) verifyMergeParents(ctx context.Context, head, tree, local, remote string) error {
	actualTree, parents, err := r.commitInfo(ctx, head)
	if err != nil {
		return err
	}
	if actualTree != tree || len(parents) != 2 || parents[0] != local || parents[1] != remote {
		return ErrUncertain
	}
	return nil
}

func (r *Repository) checkConfirmState(ctx context.Context, plan *mergePlan, check DraftCheck, state Snapshot, target destination) error {
	if state.Branch != plan.Branch || state.Head != plan.LocalOID || state.Upstream == "" {
		return ErrStale
	}
	if state.Busy || len(state.Changes) != 0 {
		return ErrDirty
	}
	if target != plan.dest || target.oid != plan.RemoteOID {
		return ErrStale
	}
	if err := check(nil); err != nil {
		return err
	}
	indexTree, err := r.tree(ctx)
	if err != nil {
		return err
	}
	if indexTree != plan.indexTree {
		return ErrStale
	}
	paths := make([]string, 0, len(plan.files))
	for _, file := range plan.files {
		paths = append(paths, file.path)
	}
	actual, err := r.fingerprint(ctx, paths)
	if err != nil {
		return err
	}
	for _, name := range paths {
		if actual[name] != plan.checksums[name] {
			return ErrStale
		}
	}
	return nil
}

func (r *Repository) computeMergeResults(ctx context.Context, plan *mergePlan) error {
	order := make([]string, 0, len(plan.files))
	result := make(map[string]planBlob, len(plan.files))
	for _, file := range plan.files {
		blob, resolved := file.result()
		if !resolved {
			return ErrMergeUnresolved
		}
		if blob.exists {
			if blob.mode == "" {
				blob.mode = file.resultMode
			}
			if blob.mode == "" {
				blob.mode = "100644"
			}
			if !regularMode(blob.mode) {
				return ErrMergeBlocked
			}
			oidValue, err := r.hashBlob(ctx, blob.raw)
			if err != nil {
				return err
			}
			blob.oid = oidValue
			blob.text = displayText(blob.raw)
		}
		result[file.path] = blob
		order = append(order, file.path)
	}
	localTree, err := r.revParseTree(ctx, plan.LocalOID)
	if err != nil {
		return err
	}
	plan.localTree = localTree
	settings, err := r.Settings()
	if err != nil {
		return err
	}
	tree, err := r.buildResultTree(ctx, plan.LocalOID, settings.gitID, result, order)
	if err != nil {
		return err
	}
	plan.resultTree = tree
	plan.resultFiles = result
	plan.message = plan.Message
	if plan.message == "" {
		plan.message = mergeMessage(plan.Branch, plan.dest.remote, plan.dest.tracking)
		plan.Message = plan.message
	}
	return nil
}

func (r *Repository) revParseTree(ctx context.Context, commit string) (string, error) {
	tree, _, err := r.commitInfo(ctx, commit)
	return tree, err
}

func (r *Repository) buildBackupEntries(plan *mergePlan, opID string) (backupManifest, map[string][]byte) {
	manifest := backupManifest{
		Version: 1, OperationID: opID, PlanID: plan.ID, RootID: plan.rootID, Branch: plan.Branch,
		LocalOID: plan.LocalOID, RemoteOID: plan.RemoteOID, BaseOID: plan.BaseOID,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Entries: []backupEntry{},
	}
	contents := map[string][]byte{}
	seq := 0
	add := func(file *mergeFileState, side string, blob planBlob, result planBlob) {
		if !blob.exists {
			if len(file.blocks) == 0 {
				return
			}
			seq++
			manifest.Entries = append(manifest.Entries, backupEntry{
				ID: fmt.Sprintf("e%d", seq), Path: file.path, Side: side, Deleted: true,
			})
			return
		}
		if result.exists && backupDigest(blob.raw) == backupDigest(result.raw) && blob.mode == result.mode {
			return
		}
		seq++
		entry := backupEntry{
			ID: fmt.Sprintf("e%d", seq), Path: file.path, Side: side, OID: blob.oid,
			Size: int64(len(blob.raw)), SHA256: backupDigest(blob.raw),
			File: fmt.Sprintf("e%d.bin", seq), Revision: "sha256:" + backupDigest(blob.raw),
		}
		manifest.Entries = append(manifest.Entries, entry)
		contents[entry.ID] = blob.raw
	}
	for _, file := range plan.files {
		result := plan.resultFiles[file.path]
		add(file, "local", file.local, result)
		add(file, "remote", file.remote, result)
	}
	return manifest, contents
}

func (r *Repository) ConfirmMerge(ctx context.Context, planID string, generation int, check DraftCheck) (MergeResult, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return MergeResult{}, err
	}
	plan := r.merge
	if plan == nil || plan.ID != planID || plan.cancelled {
		return MergeResult{}, ErrStale
	}
	if plan.Blocked || plan.Truncated {
		return MergeResult{}, ErrMergeBlocked
	}
	if generation != plan.Generation {
		return MergeResult{}, ErrStale
	}
	if check == nil {
		check = func([]string) error { return nil }
	}
	// Refuse to start over an unfinished journal; the caller must reconcile it.
	if existing, err := r.readJournal(); err != nil {
		return MergeResult{}, err
	} else if existing != nil {
		return MergeResult{}, ErrMergeRecovery
	}
	state, err := r.readStatus(ctx)
	if err != nil {
		return MergeResult{}, err
	}
	settings, err := r.Settings()
	if err != nil || !settings.Remote {
		if err == nil {
			err = ErrRemote
		}
		return MergeResult{}, err
	}
	if state.Branch == "" {
		return MergeResult{}, ErrDetached
	}
	target, err := r.destination(ctx, state, "pull")
	if err != nil {
		return MergeResult{}, err
	}
	if err := r.checkConfirmState(ctx, plan, check, state, target); err != nil {
		return MergeResult{}, err
	}
	plan.rootID, plan.gitID = r.rootID, settings.gitID
	if err := r.computeMergeResults(ctx, plan); err != nil {
		return MergeResult{}, err
	}
	opID := plan.opID
	if opID == "" {
		opID = uuid.NewString()
		plan.opID = opID
	}
	manifest, contents := r.buildBackupEntries(plan, opID)
	journal := &mergeJournal{
		Version: 1, OperationID: opID, PlanID: plan.ID, RootID: r.rootID, GitID: settings.gitID,
		Branch: plan.Branch, Remote: plan.dest.remote, Target: plan.dest.tracking,
		LocalOID: plan.LocalOID, RemoteOID: plan.RemoteOID, BaseOID: plan.BaseOID,
		LocalTree: plan.localTree, IndexTree: plan.indexTree, ResultTree: plan.resultTree,
		Message: plan.message, Paths: make([]string, 0, len(plan.files)),
		Backups: manifest.Entries, Checksums: plan.checksums,
		ResultFiles:   make([]journalResultFile, 0, len(plan.files)),
		ResultDigests: map[string]string{},
	}
	for _, file := range plan.files {
		journal.Paths = append(journal.Paths, file.path)
		journal.PathVersions = append(journal.PathVersions, journalPathVersions{
			Path: file.path, Base: file.base.oid, Local: file.local.oid, Remote: file.remote.oid,
		})
		blob := plan.resultFiles[file.path]
		resultFile := journalResultFile{Path: file.path, Exists: blob.exists, Mode: blob.mode, OID: blob.oid}
		if blob.exists {
			resultFile.SHA256 = backupDigest(blob.raw)
			journal.ResultDigests[file.path] = resultFile.SHA256
		}
		journal.ResultFiles = append(journal.ResultFiles, resultFile)
	}
	if err := r.writeMergeBackups(ctx, manifest, contents); err != nil {
		return MergeResult{}, err
	}
	if err := r.mergePhase(journal, journalPrepared); err != nil {
		return MergeResult{}, err
	}
	if err := r.mergePhase(journal, journalBackedUp); err != nil {
		return MergeResult{}, err
	}
	return r.executeMerge(ctx, journal, plan, state, check)
}

// captureMergeState checks the worktree against Git's own merge output
// before trusting it as the baseline for any replacement or removal.
func (r *Repository) captureMergeState(ctx context.Context, journal *mergeJournal) error {
	mid, within, err := r.journalChangesWithinPaths(ctx, journal)
	if err != nil || !within || mid.Branch != journal.Branch || mid.Head != journal.LocalOID {
		return errors.Join(ErrMergeUnsafe, err)
	}
	checksums, err := r.fingerprint(ctx, journal.Paths)
	if err != nil {
		return errors.Join(ErrMergeUnsafe, err)
	}
	tree, err := r.tree(ctx)
	reference := tree
	if err != nil {
		// With unresolved index entries Git's ort strategy records the
		// initial worktree, including conflict markers, as AUTO_MERGE.
		var ok bool
		reference, ok, err = r.revParse(ctx, "AUTO_MERGE^{tree}")
		if err != nil || !ok {
			return errors.Join(ErrMergeUnsafe, err)
		}
		tree = ""
	}
	if _, err := r.run(ctx, MaxDiff, "diff", "--quiet", "--no-ext-diff", "--no-textconv", reference, "--"); err != nil {
		return errors.Join(ErrMergeUnsafe, err)
	}
	journal.MidChecksums, journal.MidTree = checksums, tree
	return r.writeJournal(journal)
}

func (r *Repository) applyMergeResult(ctx context.Context, journal *mergeJournal, plan *mergePlan) error {
	if err := r.mergePhase(journal, journalApplying); err != nil {
		return err
	}
	if err := r.writeWorktreeResults(ctx, plan.resultFiles, journal); err != nil {
		return err
	}
	if err := r.mergePhase(journal, journalFilesDone); err != nil {
		return err
	}
	if err := r.verifyResultWorktree(ctx, plan); err != nil {
		return err
	}
	if err := r.mergePhase(journal, journalStaging); err != nil {
		return err
	}
	if err := r.stageMergeIndex(ctx, journal.GitID, plan); err != nil {
		return err
	}
	if err := r.mergePhase(journal, journalIndexDone); err != nil {
		return err
	}
	if err := r.mergePhase(journal, journalTreeChecked); err != nil {
		return err
	}
	return nil
}

func (j *mergeJournal) beforeMerge() bool {
	return j.Phase == journalPrepared || j.Phase == journalBackedUp || j.Phase == journalMergeStart
}

func (r *Repository) executeMerge(ctx context.Context, journal *mergeJournal, plan *mergePlan, state Snapshot, check DraftCheck) (MergeResult, error) {
	finish := func(err error) (MergeResult, error) {
		if err != nil {
			if errors.Is(err, errMergeCrash) {
				return MergeResult{OperationID: journal.OperationID, Paths: journal.Paths}, err
			}
			// Reconcile actual state to classify known interruption vs uncertain.
			recovery, recErr := r.CheckMergeRecovery(context.WithoutCancel(ctx))
			if recErr == nil && recovery.State == "completed" {
				return MergeResult{Status: recovery.status(ctx, r), OID: recovery.ResultOID, Paths: journal.Paths, OperationID: journal.OperationID, Reconciled: true}, nil
			}
			if recErr != nil || recovery.State == "unsafe" || recovery.Unsafe {
				return MergeResult{Unsafe: true, OperationID: journal.OperationID}, errors.Join(err, ErrMergeUnsafe)
			}
			return MergeResult{OperationID: journal.OperationID, Paths: journal.Paths}, err
		}
		return MergeResult{}, nil
	}
	// merge_started records intent before the command. Only MERGE_HEAD
	// proves that Git actually started it.
	mergeOID, started, err := r.revParse(ctx, "MERGE_HEAD")
	if err != nil || state.Branch != journal.Branch || state.Head != journal.LocalOID ||
		(started && (mergeOID != journal.RemoteOID || journal.Phase == journalPrepared || journal.Phase == journalBackedUp)) {
		return finish(errors.Join(ErrMergeUnsafe, err))
	}
	if !started {
		if !journal.beforeMerge() {
			return finish(ErrMergeUnsafe)
		}
		if err := r.mergePhase(journal, journalMergeStart); err != nil {
			return finish(err)
		}
		current, err := r.readStatus(ctx)
		if err != nil || current.Branch != journal.Branch || current.Head != journal.LocalOID || current.Busy || len(current.Changes) != 0 {
			return finish(errors.Join(ErrMergeUnsafe, err))
		}
		if err := r.checkFiles(ctx, journal.Checksums, journal.Paths); err != nil {
			return finish(err)
		}
		if err := check(nil); err != nil {
			return finish(err)
		}
		_, commandErr := r.command(ctx, true, MaxDiff, nil, "-c", "submodule.recurse=false", "merge",
			"--no-commit", "--no-ff", "--no-edit", "--no-autostash", "--no-stat", journal.RemoteOID)
		head, headOK, err := r.revParse(ctx, "HEAD")
		if err != nil || !headOK || head != journal.LocalOID {
			return finish(errors.Join(ErrMergeUnsafe, err))
		}
		mergeHead, mergeOK, err := r.revParse(ctx, "MERGE_HEAD")
		if err != nil {
			return finish(err)
		}
		if !mergeOK || mergeHead != journal.RemoteOID {
			// The merge did not start or produced an unexpected state.
			if commandErr != nil {
				// Verify the repository is untouched before forgetting the journal.
				clean, cleanErr := r.readStatus(ctx)
				if cleanErr == nil && !clean.Busy && len(clean.Changes) == 0 && clean.Head == journal.LocalOID {
					_ = r.removeJournal()
					return MergeResult{}, commandErr
				}
			}
			return finish(ErrMergeUnsafe)
		}
		if err := r.captureMergeState(ctx, journal); err != nil {
			return finish(err)
		}
	}
	if err := r.applyMergeResult(ctx, journal, plan); err != nil {
		return finish(err)
	}
	// Re-verify parents and staged tree before committing.
	mergeHead, mergeOK, err := r.revParse(ctx, "MERGE_HEAD")
	if err != nil || !mergeOK || mergeHead != journal.RemoteOID {
		return finish(ErrMergeUnsafe)
	}
	tree, treeErr := r.tree(ctx)
	if treeErr != nil || tree != journal.ResultTree {
		return finish(ErrMergeUnsafe)
	}
	if err := r.mergePhase(journal, journalCommitting); err != nil {
		return finish(err)
	}
	_, commitErr := r.command(ctx, false, MaxDiff, []byte(journal.Message), "commit", "-F", "-", "--cleanup=verbatim")
	head, headOK, err := r.revParse(ctx, "HEAD")
	if err != nil {
		return finish(err)
	}
	if !headOK || head == journal.LocalOID {
		if commitErr == nil {
			commitErr = ErrUncertain
		}
		// A rejected commit (for example a failing hook) leaves a known,
		// reconciled interruption. Reconcile will classify it.
		return finish(commitErr)
	}
	if err := r.verifyMergeParents(ctx, head, journal.ResultTree, journal.LocalOID, journal.RemoteOID); err != nil {
		return finish(err)
	}
	if err := r.mergePhase(journal, journalCommitted); err != nil {
		return finish(err)
	}
	stateAfter, statusErr := r.readStatus(context.WithoutCancel(ctx))
	if statusErr != nil || stateAfter.Head != head || stateAfter.Busy {
		return MergeResult{Status: stateAfter, OID: head, OperationID: journal.OperationID, Unsafe: true}, errors.Join(ErrUncertain, statusErr)
	}
	// Normal completion: journal is no longer needed; backups remain.
	_ = r.removeJournal()
	r.merge = nil
	plan.cancelled = true
	return MergeResult{
		Status: stateAfter, OID: head, Paths: journal.Paths, OperationID: journal.OperationID, Reconciled: true,
	}, nil
}

func (m MergeRecovery) status(ctx context.Context, r *Repository) Snapshot {
	state, err := r.readStatus(ctx)
	if err != nil {
		return Snapshot{}
	}
	return state
}

func journalFiles(journal *mergeJournal) (map[string]planBlob, []string) {
	result := make(map[string]planBlob, len(journal.ResultFiles))
	paths := make([]string, 0, len(journal.ResultFiles))
	for _, file := range journal.ResultFiles {
		paths = append(paths, file.Path)
		result[file.Path] = planBlob{exists: file.Exists, mode: file.Mode, oid: file.OID}
	}
	return result, paths
}

func (r *Repository) journalResultBlobs(ctx context.Context, journal *mergeJournal) (map[string]planBlob, error) {
	result := make(map[string]planBlob, len(journal.ResultFiles))
	for _, file := range journal.ResultFiles {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !file.Exists {
			result[file.Path] = planBlob{exists: false}
			continue
		}
		raw, err := r.run(ctx, MaxDiff, "cat-file", "blob", file.OID)
		if err != nil {
			return nil, errors.Join(ErrMergeUnsafe, err)
		}
		if backupDigest(raw) != file.SHA256 {
			return nil, ErrMergeUnsafe
		}
		result[file.Path] = planBlob{exists: true, mode: file.Mode, oid: file.OID, raw: raw, text: displayText(raw)}
	}
	return result, nil
}

func (r *Repository) unmergedIndex(ctx context.Context) (map[string]map[int]string, bool) {
	raw, err := r.run(ctx, 4<<20, "ls-files", "-u", "-z")
	if err != nil {
		return nil, false
	}
	result := map[string]map[int]string{}
	for _, record := range strings.Split(string(raw), "\x00") {
		if record == "" {
			continue
		}
		header, name, ok := strings.Cut(record, "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || !oid(fields[1]) || len(fields[2]) != 1 || fields[2][0] < '1' || fields[2][0] > '3' {
			return nil, false
		}
		stage := int(fields[2][0] - '0')
		stages := result[name]
		if stages == nil {
			stages = map[int]string{}
			result[name] = stages
		}
		stages[stage] = fields[1]
	}
	return result, true
}

func (r *Repository) journalWorktreeKnown(ctx context.Context, journal *mergeJournal) bool {
	actual, err := r.fingerprint(ctx, journal.Paths)
	if err != nil {
		return false
	}
	resultExists := make(map[string]bool, len(journal.ResultFiles))
	for _, file := range journal.ResultFiles {
		resultExists[file.Path] = file.Exists
	}
	for _, name := range journal.Paths {
		value := actual[name]
		allowed := value == journal.Checksums[name]
		if !allowed && journal.MidChecksums != nil && value == journal.MidChecksums[name] {
			allowed = true
		}
		if !allowed && resultExists[name] && value == journal.ResultDigests[name] {
			allowed = true
		}
		if !allowed && !resultExists[name] && value == "-" {
			allowed = true
		}
		if !allowed {
			return false
		}
	}
	return true
}

func (r *Repository) journalIndexKnown(ctx context.Context, journal *mergeJournal) bool {
	unmerged, ok := r.unmergedIndex(ctx)
	if !ok {
		return false
	}
	if len(unmerged) > 0 {
		versions := make(map[string]journalPathVersions, len(journal.PathVersions))
		for _, item := range journal.PathVersions {
			versions[item.Path] = item
		}
		for name, stages := range unmerged {
			expected, known := versions[name]
			if !known {
				return false
			}
			for stage, oidValue := range stages {
				var want string
				switch stage {
				case 1:
					want = expected.Base
				case 2:
					want = expected.Local
				case 3:
					want = expected.Remote
				}
				if want == "" || want != oidValue {
					return false
				}
			}
		}
		return true
	}
	tree, err := r.tree(ctx)
	if err != nil {
		return false
	}
	if tree == journal.LocalTree || tree == journal.IndexTree || tree == journal.ResultTree {
		return true
	}
	return journal.MidTree != "" && tree == journal.MidTree
}

func (r *Repository) journalResultMatchesWorktree(ctx context.Context, journal *mergeJournal, files map[string]planBlob) bool {
	for _, file := range journal.ResultFiles {
		blob := files[file.Path]
		raw, err := r.workBytes(file.Path, MaxDiff)
		if !blob.exists {
			if err == nil {
				return false
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return false
			}
			continue
		}
		if err != nil || backupDigest(raw) != file.SHA256 {
			return false
		}
	}
	return true
}

func (r *Repository) journalOriginalMatchesWorktree(ctx context.Context, journal *mergeJournal) bool {
	for _, name := range journal.Paths {
		raw, err := r.workBytes(name, MaxDiff)
		headRaw, headErr := r.gitShowFile(ctx, journal.LocalOID, name, MaxDiff)
		if headErr != nil && !errors.Is(headErr, fs.ErrNotExist) {
			return false
		}
		if headErr != nil {
			if err == nil || !errors.Is(err, fs.ErrNotExist) {
				return false
			}
		} else if err != nil || backupDigest(raw) != backupDigest(headRaw) {
			return false
		}
	}
	return true
}

func (r *Repository) foreignGitMarker(ctx context.Context) bool {
	raw, err := r.run(ctx, 16<<10, "rev-parse", "--path-format=absolute",
		"--git-path", "CHERRY_PICK_HEAD", "--git-path", "REVERT_HEAD",
		"--git-path", "rebase-merge", "--git-path", "rebase-apply",
		"--git-path", "sequencer", "--git-path", "BISECT_LOG", "--git-path", "index.lock")
	if err != nil {
		return true
	}
	for name := range strings.SplitSeq(strings.TrimRight(string(raw), "\r\n"), "\n") {
		if _, statErr := os.Lstat(strings.TrimSuffix(name, "\r")); !errors.Is(statErr, fs.ErrNotExist) {
			return true
		}
	}
	return false
}

func (r *Repository) journalChangesWithinPaths(ctx context.Context, journal *mergeJournal) (Snapshot, bool, error) {
	state, err := r.readStatus(ctx)
	if err != nil {
		return Snapshot{}, false, err
	}
	if r.foreignGitMarker(ctx) {
		return state, false, nil
	}
	for _, change := range state.Changes {
		if !slices.Contains(journal.Paths, change.Path) && !slices.Contains(journal.Paths, change.OldPath) {
			return state, false, nil
		}
	}
	return state, true, nil
}

// CheckMergeRecovery reconciles a persisted merge journal with actual Git state.
// It never performs a blind reset or repeats a commit automatically.
func (r *Repository) CheckMergeRecovery(ctx context.Context) (MergeRecovery, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return MergeRecovery{}, err
	}
	journal, err := r.readJournal()
	if err != nil {
		return MergeRecovery{State: "unsafe", Unsafe: true, Paths: []string{}, Message: "Журнал слияния повреждён. Проверьте состояние Git вручную."}, nil
	}
	if journal == nil {
		return MergeRecovery{State: "none", Paths: []string{}}, nil
	}
	settings, err := r.Settings()
	if err != nil {
		return MergeRecovery{}, err
	}
	recovery := MergeRecovery{
		State: "unsafe", OperationID: journal.OperationID, PlanID: journal.PlanID, Branch: journal.Branch,
		LocalOID: journal.LocalOID, RemoteOID: journal.RemoteOID, ResultTree: journal.ResultTree,
		Phase: journal.Phase, Paths: slices.Clone(journal.Paths),
		Message: "Состояние слияния требует ручной проверки.",
	}
	if journal.RootID != r.rootID || journal.GitID != settings.gitID {
		recovery.Unsafe = true
		return recovery, nil
	}
	head, headOK, err := r.revParse(ctx, "HEAD")
	if err != nil {
		return recovery, nil
	}
	mergeHead, mergeOK, err := r.revParse(ctx, "MERGE_HEAD")
	if err != nil {
		return recovery, nil
	}
	if headOK && head != journal.LocalOID {
		tree, parents, infoErr := r.commitInfo(ctx, head)
		if infoErr == nil && tree == journal.ResultTree && len(parents) == 2 &&
			parents[0] == journal.LocalOID && parents[1] == journal.RemoteOID {
			recovery.State = "completed"
			recovery.ResultOID = head
			recovery.Reconciled = true
			recovery.Message = "Слияние уже завершено и подтверждено."
			_ = r.removeJournal()
			return recovery, nil
		}
		recovery.Unsafe = true
		recovery.Message = "HEAD изменился посторонним образом. Файлы сохранены, запись заблокирована до сверки."
		return recovery, nil
	}
	if !headOK || head != journal.LocalOID {
		recovery.Unsafe = true
		return recovery, nil
	}
	if mergeOK && mergeHead != journal.RemoteOID {
		recovery.Unsafe = true
		recovery.Message = "Обнаружено постороннее незавершённое слияние. Запись заблокирована."
		return recovery, nil
	}
	state, within, err := r.journalChangesWithinPaths(ctx, journal)
	if err != nil {
		return recovery, nil
	}
	if !within || state.Branch != journal.Branch {
		recovery.Unsafe = true
		recovery.Message = "Обнаружены изменения вне файлов операции. Файлы сохранены, запись заблокирована."
		return recovery, nil
	}
	// Completed commit that is not visible yet, or a commit in progress.
	if mergeOK && mergeHead == journal.RemoteOID {
		resultFiles, filesErr := r.journalResultBlobs(ctx, journal)
		if filesErr != nil || len(journal.ResultFiles) == 0 {
			recovery.Unsafe = true
			recovery.Message = "Не удалось подтвердить объекты результата слияния. Запись заблокирована."
			return recovery, nil
		}
		if !r.journalWorktreeKnown(ctx, journal) || !r.journalIndexKnown(ctx, journal) {
			recovery.Unsafe = true
			recovery.Message = "Промежуточные файлы или индекс не совпадают с ожидаемыми версиями. Запись заблокирована."
			return recovery, nil
		}
		if r.journalResultMatchesWorktree(ctx, journal, resultFiles) {
			indexTree, treeErr := r.tree(ctx)
			if treeErr == nil && indexTree == journal.ResultTree {
				recovery.State = "interrupted"
				recovery.CanContinue = true
				recovery.CanCancel = true
				recovery.Message = "Слияние прервано после подготовки результата. Можно продолжить с последней проверенной фазы или отменить."
				if journal.Phase == journalCommitting {
					recovery.Message = "Коммит слияния не завершён (возможно, отклонён hook). Проверьте причину и продолжить подтверждённо или отменить."
				}
				return recovery, nil
			}
		}
		recovery.State = "interrupted"
		recovery.CanContinue = true
		recovery.CanCancel = true
		recovery.Message = "Слияние прервано до применения результата. Можно продолжить или отменить."
		return recovery, nil
	}
	// No MERGE_HEAD: interrupted before starting the merge, or after abort.
	if journal.beforeMerge() {
		if state.Busy || len(state.Changes) != 0 || r.checkFiles(ctx, journal.Checksums, journal.Paths) != nil {
			recovery.Unsafe = true
			return recovery, nil
		}
		recovery.State = "interrupted"
		recovery.CanContinue = true
		recovery.CanCancel = true
		recovery.Message = "Операция слияния прервана до начала изменения файлов. Копии сохранены."
		return recovery, nil
	}
	recovery.Unsafe = true
	recovery.Message = "Состояние слияния не совпадает с журналом. Запись заблокирована до ручной сверки."
	return recovery, nil
}

// ResumeMerge continues or cancels an interrupted merge after explicit confirmation.
func (r *Repository) ResumeMerge(ctx context.Context, operationID, action string, check DraftCheck) (MergeResult, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return MergeResult{}, err
	}
	if action != "continue" && action != "cancel" {
		return MergeResult{}, vault.ErrOperation
	}
	if check == nil {
		check = func([]string) error { return nil }
	}
	recovery, err := r.CheckMergeRecovery(ctx)
	if err != nil {
		return MergeResult{}, err
	}
	if recovery.State == "none" || recovery.OperationID != operationID {
		return MergeResult{}, ErrStale
	}
	if recovery.State == "completed" {
		return MergeResult{Status: recovery.status(ctx, r), OID: recovery.ResultOID, Paths: recovery.Paths, OperationID: operationID, Reconciled: true}, nil
	}
	if recovery.State != "interrupted" || recovery.Unsafe {
		return MergeResult{Unsafe: true}, ErrMergeUnsafe
	}
	journal, err := r.readJournal()
	if err != nil || journal == nil || journal.OperationID != operationID {
		return MergeResult{}, ErrStale
	}
	if action == "cancel" {
		if !recovery.CanCancel {
			return MergeResult{}, ErrMergeUnsafe
		}
		if err := check(nil); err != nil {
			return MergeResult{}, err
		}
		mergeHead, mergeOK, err := r.revParse(ctx, "MERGE_HEAD")
		if err != nil {
			return MergeResult{}, err
		}
		if journal.Phase != journalPrepared && journal.Phase != journalBackedUp {
			if mergeOK && mergeHead == journal.RemoteOID {
				if _, abortErr := r.command(ctx, false, MaxDiff, nil, "merge", "--abort"); abortErr != nil {
					return MergeResult{Unsafe: true, OperationID: operationID}, errors.Join(ErrMergeUnsafe, abortErr)
				}
			}
		}
		state, err := r.readStatus(context.WithoutCancel(ctx))
		if err != nil || state.Busy || len(state.Changes) != 0 || state.Head != journal.LocalOID {
			return MergeResult{Unsafe: true, OperationID: operationID}, ErrMergeUnsafe
		}
		tree, err := r.tree(ctx)
		if err != nil {
			return MergeResult{Unsafe: true, OperationID: operationID}, ErrMergeUnsafe
		}
		localTree, err := r.revParseTree(ctx, journal.LocalOID)
		if err != nil || tree != localTree {
			return MergeResult{Status: state, Unsafe: true, OperationID: operationID}, ErrMergeUnsafe
		}
		if err := r.removeJournal(); err != nil {
			return MergeResult{}, err
		}
		return MergeResult{Status: state, OperationID: operationID, Paths: journal.Paths, Reconciled: true}, nil
	}
	// continue
	if !recovery.CanContinue {
		return MergeResult{}, ErrMergeUnsafe
	}
	if err := check(nil); err != nil {
		return MergeResult{}, err
	}
	resultFiles, err := r.journalResultBlobs(ctx, journal)
	if err != nil {
		return MergeResult{Unsafe: true, OperationID: operationID}, err
	}
	// Rebuild an in-memory plan view for executeMerge without needing old UI state.
	plan := &mergePlan{
		MergePlan: MergePlan{ID: journal.PlanID, Branch: journal.Branch, LocalOID: journal.LocalOID, RemoteOID: journal.RemoteOID},
		rootID:    journal.RootID, gitID: journal.GitID, resultTree: journal.ResultTree,
		resultFiles: resultFiles, checksums: journal.Checksums, opID: journal.OperationID,
	}
	for _, file := range journal.ResultFiles {
		plan.files = append(plan.files, &mergeFileState{path: file.Path})
	}
	state, err := r.readStatus(ctx)
	if err != nil {
		return MergeResult{}, err
	}
	result, err := r.executeMerge(ctx, journal, plan, state, check)
	if err != nil {
		return result, err
	}
	result.Reconciled = true
	return result, nil
}
