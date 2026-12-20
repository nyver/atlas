package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

const (
	privacyVersion     = 1
	maxPrivateFolders  = 1000
	privacyFileName    = "privacy.json"
	privacyProblemGone = "missing"
	privacyProblemSwap = "changed"
)

var (
	ErrPrivacy         = errors.New("privacy settings invalid")
	ErrPrivacyReview   = errors.New("privacy settings require review")
	ErrPrivacyRevision = errors.New("privacy settings revision conflict")
)

// PrivacyEntry is one private folder stored in the vault profile. The stored
// identity pins the exact directory that was selected by the author; a
// different directory at the same path requires an explicit review.
type PrivacyEntry struct {
	Path       string `json:"path"`
	Identity   string `json:"identity,omitempty"`
	Available  bool   `json:"available"`
	Problem    string `json:"problem,omitempty"`
	FileExists bool   `json:"-"`
}

// PrivacyState is the verified view of a profile's private folders.
type PrivacyState struct {
	Revision    string         `json:"revision"`
	Folders     []PrivacyEntry `json:"folders"`
	NeedsReview bool           `json:"needsReview"`
	Configured  bool           `json:"configured"`
}

type privacyRule struct {
	Path     string `json:"path"`
	Identity string `json:"identity"`
}

type privacyFile struct {
	Version  int           `json:"schemaVersion"`
	Revision string        `json:"revision"`
	Folders  []privacyRule `json:"folders"`
}

func privacyPathValid(relative string) bool {
	if relative == "" || relative == "." || len(relative) > 1024 || path.Clean(relative) != relative ||
		strings.HasPrefix(relative, "/") || strings.ContainsAny(relative, "\\\x00:") {
		return false
	}
	for _, part := range strings.Split(relative, "/") {
		if part == "" || part == "." || part == ".." || !allowedName(part) {
			return false
		}
	}
	return true
}

func privacyKey(relative string) string { return strings.ToLower(path.Clean(relative)) }

// Covers reports whether relative is inside one of the stored private
// folders. Matching is component-wise and case-insensitive, so "Личное/Архив"
// covers its subtree while "Личноесть" remains public.
func (s PrivacyState) Covers(relative string) bool {
	if relative == "" || relative == "." {
		return false
	}
	key := privacyKey(relative)
	for _, entry := range s.Folders {
		root := privacyKey(entry.Path)
		if key == root || strings.HasPrefix(key, root+"/") {
			return true
		}
	}
	return false
}

// Fingerprint captures everything that must stay unchanged between plan
// preparation and publication.
func (s PrivacyState) Fingerprint() string {
	entries := append([]PrivacyEntry(nil), s.Folders...)
	sort.SliceStable(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Path) < strings.ToLower(entries[j].Path)
	})
	data, _ := json.Marshal(struct {
		Version     int
		Revision    string
		NeedsReview bool
		Folders     []PrivacyEntry
	}{privacyVersion, s.Revision, s.NeedsReview, entries})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func clonePrivacy(s PrivacyState) PrivacyState {
	out := s
	out.Folders = slices.Clone(s.Folders)
	if out.Folders == nil {
		out.Folders = []PrivacyEntry{}
	}
	return out
}

func readPrivacyFile(home string) (privacyFile, error) {
	var data privacyFile
	err := ReadJSON(filepath.Join(home, privacyFileName), &data)
	if errors.Is(err, fs.ErrNotExist) {
		return privacyFile{Version: privacyVersion, Folders: []privacyRule{}}, nil
	}
	if err != nil || data.Version != privacyVersion || len(data.Folders) > maxPrivateFolders {
		return privacyFile{}, ErrPrivacy
	}
	seen := make(map[string]struct{}, len(data.Folders))
	for _, rule := range data.Folders {
		if !privacyPathValid(rule.Path) || rule.Identity == "" || strings.ContainsAny(rule.Identity, " \t\r\n") || len(rule.Identity) > 256 {
			return privacyFile{}, ErrPrivacy
		}
		key := privacyKey(rule.Path)
		if _, exists := seen[key]; exists {
			return privacyFile{}, ErrPrivacy
		}
		seen[key] = struct{}{}
	}
	if data.Folders == nil {
		data.Folders = []privacyRule{}
	}
	return data, nil
}

func (w *Workspace) verifyPrivacy(data privacyFile) (PrivacyState, error) {
	return verifyPrivacyAt(w.RootPath, data)
}

func verifyPrivacyAt(root string, data privacyFile) (PrivacyState, error) {
	state := PrivacyState{Revision: data.Revision, Folders: []PrivacyEntry{}, Configured: data.Revision != ""}
	for _, rule := range data.Folders {
		entry := PrivacyEntry{Path: rule.Path, Identity: rule.Identity}
		location := filepath.Join(root, filepath.FromSlash(rule.Path))
		dir, err := platform.OpenDirectory(location)
		switch {
		case err == nil:
			entry.Available = dir.Info.Directory && dir.Info.ID == rule.Identity
			if !entry.Available {
				entry.Problem = privacyProblemSwap
			}
			dir.Close()
		case errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid):
			entry.Problem = privacyProblemGone
		default:
			// A replaced or reparse-point ancestor can no longer be opened as
			// the same verified directory; this also requires a review.
			entry.Problem = privacyProblemSwap
		}
		if !entry.Available {
			state.NeedsReview = true
		}
		state.Folders = append(state.Folders, entry)
	}
	return state, nil
}

// ReadPrivacyAt is the concurrency-safe form of ReadPrivacy for background
// tasks that must not touch the workspace's session registries.
func ReadPrivacyAt(root, home string) (PrivacyState, error) {
	data, err := readPrivacyFile(home)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	state, err := verifyPrivacyAt(root, data)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	return clonePrivacy(state), nil
}

// ReadPrivacy verifies every saved private folder against its pinned
// identity. A missing settings file is the valid empty profile state; a
// damaged or unknown-version file returns ErrPrivacy and is never overwritten
// implicitly.
func (w *Workspace) ReadPrivacy() (PrivacyState, error) {
	data, err := readPrivacyFile(w.DataDir)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	state, err := w.verifyPrivacy(data)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	return clonePrivacy(state), nil
}

func (w *Workspace) writePrivacy(current privacyFile, folders []privacyRule) (PrivacyState, error) {
	if folders == nil {
		folders = []privacyRule{}
	}
	next := privacyFile{Version: privacyVersion, Revision: uuid.NewString(), Folders: folders}
	if err := WriteJSON(filepath.Join(w.DataDir, privacyFileName), next); err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	state, err := w.verifyPrivacy(next)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	return clonePrivacy(state), nil
}

func samePrivacyRevision(current privacyFile, expected string) bool {
	return current.Revision == expected
}

// AddPrivateFolder adds the exact directory node to the profile exclusions.
// Re-adding the same path with the same identity is idempotent; a different
// directory at that path requires explicit rebind or removal first.
func (w *Workspace) AddPrivateFolder(folderID, expectedRevision string) (PrivacyState, error) {
	current, err := readPrivacyFile(w.DataDir)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	if !samePrivacyRevision(current, expectedRevision) {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrPrivacyRevision
	}
	node, err := w.node(folderID)
	if err != nil || node.Kind != "directory" {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrStaleNode
	}
	if node.Path == "." || !privacyPathValid(node.Path) {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrOperation
	}
	dir, err := w.directory(node.Path)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	identity := dir.Info.ID
	dir.Close()
	for _, rule := range current.Folders {
		if privacyKey(rule.Path) == privacyKey(node.Path) {
			if rule.Identity == identity {
				state, verifyErr := w.verifyPrivacy(current)
				return clonePrivacy(state), verifyErr
			}
			return PrivacyState{Folders: []PrivacyEntry{}}, ErrPrivacyReview
		}
	}
	if len(current.Folders) >= maxPrivateFolders {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrExceeded
	}
	folders := append(slices.Clone(current.Folders), privacyRule{Path: node.Path, Identity: identity})
	slices.SortFunc(folders, func(a, b privacyRule) int {
		return strings.Compare(privacyKey(a.Path), privacyKey(b.Path))
	})
	return w.writePrivacy(current, folders)
}

// RemovePrivateFolder removes the rule with the literal stored path. The
// folder itself may be missing or replaced; removing a privacy rule never
// touches vault files.
func (w *Workspace) RemovePrivateFolder(relative, expectedRevision string) (PrivacyState, error) {
	current, err := readPrivacyFile(w.DataDir)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	if !samePrivacyRevision(current, expectedRevision) {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrPrivacyRevision
	}
	if !privacyPathValid(relative) {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrOperation
	}
	folders := make([]privacyRule, 0, len(current.Folders))
	changed := false
	for _, rule := range current.Folders {
		if privacyKey(rule.Path) == privacyKey(relative) {
			changed = true
			continue
		}
		folders = append(folders, rule)
	}
	if !changed {
		state, verifyErr := w.verifyPrivacy(current)
		return clonePrivacy(state), verifyErr
	}
	return w.writePrivacy(current, folders)
}

// RebindPrivateFolder explicitly reviews a saved rule whose folder identity
// changed, binding the rule to the directory currently at that path.
func (w *Workspace) RebindPrivateFolder(relative, expectedRevision string) (PrivacyState, error) {
	current, err := readPrivacyFile(w.DataDir)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	if !samePrivacyRevision(current, expectedRevision) {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrPrivacyRevision
	}
	if !privacyPathValid(relative) {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrOperation
	}
	index := slices.IndexFunc(current.Folders, func(rule privacyRule) bool {
		return privacyKey(rule.Path) == privacyKey(relative)
	})
	if index < 0 {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrOperation
	}
	dir, err := w.directory(current.Folders[index].Path)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	identity := dir.Info.ID
	dir.Close()
	folders := slices.Clone(current.Folders)
	folders[index].Identity = identity
	return w.writePrivacy(current, folders)
}

// ResetPrivacy is the explicit recovery for damaged settings or a request to
// review all rules. It preserves the damaged file under a backup name and
// writes a fresh empty versioned profile state.
func (w *Workspace) ResetPrivacy(confirm bool) (PrivacyState, error) {
	if !confirm {
		return PrivacyState{Folders: []PrivacyEntry{}}, ErrOperation
	}
	filename := filepath.Join(w.DataDir, privacyFileName)
	if _, err := os.Lstat(filename); err == nil {
		info, statErr := os.Lstat(filename)
		if statErr != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return PrivacyState{Folders: []PrivacyEntry{}}, ErrPrivacy
		}
		backup := filename + ".damaged-" + uuid.NewString()
		if err := os.Rename(filename, backup); err != nil {
			return PrivacyState{Folders: []PrivacyEntry{}}, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	next := privacyFile{Version: privacyVersion, Revision: uuid.NewString(), Folders: []privacyRule{}}
	if err := WriteJSON(filename, next); err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	state, err := w.verifyPrivacy(next)
	if err != nil {
		return PrivacyState{Folders: []PrivacyEntry{}}, err
	}
	return clonePrivacy(state), nil
}

// PrivacyRevision returns the stored revision without failing on damaged
// contents, for callers that need to offer an explicit reset.
func (w *Workspace) PrivacyRevision() (string, error) {
	data, err := readPrivacyFile(w.DataDir)
	if err != nil {
		return "", err
	}
	return data.Revision, nil
}

// PrivacyBlockingError converts a state with unavailable rules into the
// explicit review error. It is used by export planning before any content is
// read or rendered.
func PrivacyBlockingError(state PrivacyState) error {
	if state.NeedsReview {
		return ErrPrivacyReview
	}
	return nil
}

// RemovePrivacyFile is used by profile cleanup tests and lifecycle hooks. It
// removes only Atlas' own settings file and leaves the vault untouched.
func RemovePrivacyFile(home string) error {
	err := os.Remove(filepath.Join(home, privacyFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
