package gitversion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"sort"
	"strings"

	"atlas/internal/platform"
	"atlas/internal/vault"
)

type backupEntry struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Side     string `json:"side"`
	OID      string `json:"oid"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	File     string `json:"file,omitempty"`
	Deleted  bool   `json:"deleted,omitempty"`
	Revision string `json:"revision,omitempty"`
}

type backupManifest struct {
	Version     int           `json:"version"`
	OperationID string        `json:"operationId"`
	PlanID      string        `json:"planId"`
	RootID      string        `json:"rootId"`
	Branch      string        `json:"branch"`
	LocalOID    string        `json:"localOid"`
	RemoteOID   string        `json:"remoteOid"`
	BaseOID     string        `json:"baseOid"`
	CreatedAt   string        `json:"createdAt"`
	Entries     []backupEntry `json:"entries"`
}

type MergeBackupEntry struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Side     string `json:"side"`
	OID      string `json:"oid"`
	Size     int64  `json:"size"`
	Exists   bool   `json:"exists"`
	Revision string `json:"revision,omitempty"`
}

type MergeBackupOperation struct {
	OperationID string             `json:"operationId"`
	PlanID      string             `json:"planId"`
	Branch      string             `json:"branch"`
	LocalOID    string             `json:"localOid"`
	RemoteOID   string             `json:"remoteOid"`
	BaseOID     string             `json:"baseOid"`
	CreatedAt   string             `json:"createdAt"`
	Entries     []MergeBackupEntry `json:"entries"`
}

const mergeDirName = "git-merges"

func backupDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// openProfileSubdir opens profileDir/git-merges[/name] using pinned, reparse-safe
// directory handles. Missing directories are created only when create is true.
func openProfileSubdir(profileDir string, create bool, names ...string) (*platform.Directory, error) {
	dir, err := platform.OpenDirectory(profileDir)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if name == "" {
			dir.Close()
			return nil, platform.ErrBoundary
		}
		_, statErr := dir.Stat(name)
		if errors.Is(statErr, fs.ErrNotExist) {
			if !create {
				dir.Close()
				return nil, fs.ErrNotExist
			}
			if err := dir.CreateDir(name); err != nil && !errors.Is(err, fs.ErrExist) {
				dir.Close()
				return nil, err
			}
		} else if statErr != nil {
			dir.Close()
			return nil, statErr
		}
		if err := dir.Descend(name, ""); err != nil {
			dir.Close()
			return nil, err
		}
	}
	return dir, nil
}

func writeVerifiedFile(dir *platform.Directory, name string, raw []byte) error {
	if existing, info, err := dir.OpenFile(name); err == nil {
		content, readErr := io.ReadAll(io.LimitReader(existing, int64(len(raw))+1))
		_ = existing.Close()
		if readErr != nil || info.Size != int64(len(raw)) || string(content) != string(raw) {
			return ErrBackup
		}
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	temp := ".tmp-" + sanitizeEntryName(name)
	file, err := dir.CreateFile(temp)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(raw)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		_ = dir.Remove(temp)
		return err
	}
	if err := dir.Publish(temp, name); err != nil {
		_ = dir.Remove(temp)
		return err
	}
	check, info, err := dir.OpenFile(name)
	if err != nil {
		return err
	}
	content, readErr := io.ReadAll(io.LimitReader(check, int64(len(raw))+1))
	_ = check.Close()
	if readErr != nil || info.Links != 1 || info.Size != int64(len(raw)) || string(content) != string(raw) {
		return ErrBackup
	}
	return nil
}

func sanitizeEntryName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "file"
	}
	return b.String()
}

func writeBackupManifest(dir *platform.Directory, manifest backupManifest) error {
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return writeVerifiedFile(dir, "manifest.json", raw)
}

func readBackupManifest(dir *platform.Directory) (backupManifest, error) {
	file, info, err := dir.OpenFile("manifest.json")
	if err != nil {
		return backupManifest{}, err
	}
	defer file.Close()
	if info.Links != 1 || info.Size > 4<<20 || info.Size < 0 {
		return backupManifest{}, ErrBackup
	}
	raw, err := io.ReadAll(io.LimitReader(file, 4<<20+1))
	if err != nil || len(raw) > 4<<20 {
		return backupManifest{}, ErrBackup
	}
	var manifest backupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil || manifest.Version != 1 ||
		!validOpaqueID(manifest.OperationID) || len(manifest.Entries) > 10000 {
		return backupManifest{}, ErrBackup
	}
	for _, entry := range manifest.Entries {
		if !validOpaqueID(entry.ID) || !safePath(entry.Path) || entry.Size < 0 ||
			(entry.Side != "local" && entry.Side != "remote") || len(entry.File) > 80 ||
			(entry.File != "" && (strings.ContainsAny(entry.File, `/\:`+"\x00") || strings.Contains(entry.File, ".."))) {
			return backupManifest{}, ErrBackup
		}
	}
	return manifest, nil
}

func validOpaqueID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

func (r *Repository) writeMergeBackups(ctx context.Context, manifest backupManifest, contents map[string][]byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !validOpaqueID(manifest.OperationID) || !validOpaqueID(manifest.PlanID) {
		return vault.ErrOperation
	}
	opDir, err := openProfileSubdir(r.home, true, mergeDirName, manifest.OperationID)
	if err != nil {
		return errors.Join(ErrBackup, err)
	}
	defer opDir.Close()
	existing, existingErr := readBackupManifest(opDir)
	if existingErr == nil {
		if !sameBackupManifest(existing, manifest) {
			return ErrBackup
		}
	} else if !errors.Is(existingErr, fs.ErrNotExist) {
		return errors.Join(ErrBackup, existingErr)
	}
	for _, entry := range manifest.Entries {
		if entry.Deleted {
			continue
		}
		raw, ok := contents[entry.ID]
		if !ok || int64(len(raw)) != entry.Size || backupDigest(raw) != entry.SHA256 {
			return ErrBackup
		}
		if err := writeVerifiedFile(opDir, entry.File, raw); err != nil {
			return errors.Join(ErrBackup, err)
		}
	}
	if existingErr != nil {
		if err := writeBackupManifest(opDir, manifest); err != nil {
			return errors.Join(ErrBackup, err)
		}
	}
	// Verify every referenced copy once more after the manifest is durable.
	for _, entry := range manifest.Entries {
		if entry.Deleted {
			continue
		}
		if err := verifyBackupEntry(opDir, entry); err != nil {
			return errors.Join(ErrBackup, err)
		}
	}
	return nil
}

func sameBackupManifest(a, b backupManifest) bool {
	left, err1 := json.Marshal(a)
	right, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(left) == string(right)
}

func verifyBackupEntry(dir *platform.Directory, entry backupEntry) error {
	if entry.Deleted {
		return nil
	}
	file, info, err := dir.OpenFile(entry.File)
	if err != nil {
		return err
	}
	defer file.Close()
	if info.Links != 1 || info.Size != entry.Size {
		return ErrBackup
	}
	raw, err := io.ReadAll(io.LimitReader(file, entry.Size+1))
	if err != nil || int64(len(raw)) != entry.Size || backupDigest(raw) != entry.SHA256 {
		return ErrBackup
	}
	return nil
}

func (r *Repository) readProfileBackupDir(operationID string) (*platform.Directory, error) {
	if !validOpaqueID(operationID) {
		return nil, vault.ErrOperation
	}
	return openProfileSubdir(r.home, false, mergeDirName, operationID)
}

// ListMergeBackups returns all verified backup operations stored in the profile.
func (r *Repository) ListMergeBackups(ctx context.Context) ([]MergeBackupOperation, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return nil, err
	}
	root, err := openProfileSubdir(r.home, false, mergeDirName)
	if errors.Is(err, fs.ErrNotExist) {
		return []MergeBackupOperation{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := root.Entries()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && validOpaqueID(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	result := make([]MergeBackupOperation, 0, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dir, err := root.OpenChild(name, "")
		if err != nil {
			continue
		}
		manifest, manifestErr := readBackupManifest(dir)
		if manifestErr != nil || manifest.OperationID != name {
			dir.Close()
			continue
		}
		operation := MergeBackupOperation{
			OperationID: manifest.OperationID, PlanID: manifest.PlanID, Branch: manifest.Branch,
			LocalOID: manifest.LocalOID, RemoteOID: manifest.RemoteOID, BaseOID: manifest.BaseOID,
			CreatedAt: manifest.CreatedAt, Entries: []MergeBackupEntry{},
		}
		for _, entry := range manifest.Entries {
			operation.Entries = append(operation.Entries, MergeBackupEntry{
				ID: entry.ID, Path: entry.Path, Side: entry.Side, OID: entry.OID,
				Size: entry.Size, Exists: !entry.Deleted, Revision: entry.Revision,
			})
		}
		result = append(result, operation)
		dir.Close()
	}
	sort.SliceStable(result, func(i, j int) bool {
		return result[i].CreatedAt > result[j].CreatedAt
	})
	return result, nil
}

func (r *Repository) ReadMergeBackup(ctx context.Context, operationID, entryID string) (backupManifest, backupEntry, []byte, error) {
	dir, err := r.readProfileBackupDir(operationID)
	if err != nil {
		return backupManifest{}, backupEntry{}, nil, err
	}
	defer dir.Close()
	manifest, err := readBackupManifest(dir)
	if err != nil {
		return backupManifest{}, backupEntry{}, nil, ErrBackup
	}
	for _, entry := range manifest.Entries {
		if err := ctx.Err(); err != nil {
			return backupManifest{}, backupEntry{}, nil, err
		}
		if entry.ID != entryID {
			continue
		}
		if entry.Deleted {
			return manifest, entry, nil, nil
		}
		if err := verifyBackupEntry(dir, entry); err != nil {
			return backupManifest{}, backupEntry{}, nil, errors.Join(ErrBackup, err)
		}
		file, info, err := dir.OpenFile(entry.File)
		if err != nil {
			return backupManifest{}, backupEntry{}, nil, ErrBackup
		}
		raw, readErr := io.ReadAll(io.LimitReader(file, entry.Size+1))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil || info.Links != 1 || int64(len(raw)) != entry.Size || backupDigest(raw) != entry.SHA256 {
			return backupManifest{}, backupEntry{}, nil, ErrBackup
		}
		return manifest, entry, raw, nil
	}
	return backupManifest{}, backupEntry{}, nil, ErrStale
}

// CountMergeBackups returns the number of backup operations in a profile.
// Corrupted manifests are counted as unreadable and still reported to cleanup.
func CountMergeBackups(profileDir string) (operations int, unreadable int) {
	root, err := openProfileSubdir(profileDir, false, mergeDirName)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0
	}
	if err != nil {
		return 0, 1
	}
	defer root.Close()
	entries, err := root.Entries()
	if err != nil {
		return 0, 1
	}
	for _, entry := range entries {
		if !entry.IsDir() || !validOpaqueID(entry.Name()) {
			continue
		}
		dir, err := root.OpenChild(entry.Name(), "")
		if err != nil {
			unreadable++
			continue
		}
		manifest, err := readBackupManifest(dir)
		dir.Close()
		if err != nil || manifest.OperationID != entry.Name() {
			unreadable++
			continue
		}
		operations++
	}
	return operations, unreadable
}

func removeTempEntry(dir *platform.Directory, name string) {
	_ = dir.Remove(name)
}

var _ = os.ErrNotExist
