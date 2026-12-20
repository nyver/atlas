package exporter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"atlas/internal/platform"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type destination struct {
	ID             string
	Kind           string // file, folder
	ParentPath     string
	ParentIdentity string
	TargetName     string
}

type destinationRecord struct {
	destination
	FilePath string // for file destinations
}

func validDestinationName(name string) bool {
	if name == "" || name == "." || name == ".." || name != strings.TrimSpace(name) ||
		strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") ||
		strings.ContainsAny(name, `<>:"/\|?*`) || !utf8.ValidString(name) || len(utf16.Encode([]rune(name))) > 255 {
		return false
	}
	for _, character := range name {
		if character < 32 {
			return false
		}
	}
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	stem = strings.TrimRight(stem, " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	runes := []rune(stem)
	return !(len(runes) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) &&
		strings.ContainsRune("0123456789¹²³", runes[3]))
}

// RegisterFileDestination validates a Save dialog result once and keeps the
// path in the Go process; the bridge only sees the opaque destination ID.
func (s *Service) RegisterFileDestination(target string) (string, DestinationView, error) {
	cleaned := filepath.Clean(target)
	if !filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, `\\`) || len(filepath.VolumeName(cleaned)) != 2 {
		return "", DestinationView{}, platform.ErrBoundary
	}
	name := filepath.Base(cleaned)
	parentPath := filepath.Dir(cleaned)
	if !validDestinationName(name) {
		return "", DestinationView{}, vault.ErrName
	}
	if vault.Overlaps(parentPath, s.opts.Root) || vault.Overlaps(parentPath, s.opts.ProfileDir) ||
		vault.Overlaps(cleaned, s.opts.Root) || vault.Overlaps(cleaned, s.opts.ProfileDir) {
		return "", DestinationView{}, platform.ErrBoundary
	}
	parent, err := platform.OpenDirectory(parentPath)
	if err != nil {
		return "", DestinationView{}, err
	}
	identity := parent.Info.ID
	parent.Close()
	id := uuid.NewString()
	record := destinationRecord{destination: destination{ID: id, Kind: "file", ParentPath: parentPath,
		ParentIdentity: identity, TargetName: name}, FilePath: cleaned}
	s.mu.Lock()
	s.destinations[id] = record
	s.mu.Unlock()
	return id, DestinationView{Kind: "file", Path: cleaned, Name: name, Directory: parentPath}, nil
}

// RegisterFolderDestination validates the parent folder chosen by the author.
// The final site directory name is derived from the selection when a plan is
// prepared and never comes from the browser.
func (s *Service) RegisterFolderDestination(parentPath string) (string, DestinationView, error) {
	cleaned := filepath.Clean(parentPath)
	if !filepath.IsAbs(cleaned) || strings.HasPrefix(cleaned, `\\`) || len(filepath.VolumeName(cleaned)) != 2 {
		return "", DestinationView{}, platform.ErrBoundary
	}
	if vault.Overlaps(cleaned, s.opts.Root) || vault.Overlaps(cleaned, s.opts.ProfileDir) ||
		strings.EqualFold(cleaned, s.opts.Root) || strings.EqualFold(cleaned, s.opts.ProfileDir) {
		return "", DestinationView{}, platform.ErrBoundary
	}
	parent, err := platform.OpenDirectory(cleaned)
	if err != nil {
		return "", DestinationView{}, err
	}
	identity := parent.Info.ID
	parent.Close()
	id := uuid.NewString()
	record := destinationRecord{destination: destination{ID: id, Kind: "folder", ParentPath: cleaned, ParentIdentity: identity}}
	s.mu.Lock()
	s.destinations[id] = record
	s.mu.Unlock()
	return id, DestinationView{Kind: "folder", Directory: cleaned}, nil
}

func (s *Service) destinationFor(id string) (destinationRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.destinations[id]
	return record, ok
}

func validateParent(ctx context.Context, root, profile string, record destinationRecord) (*platform.Directory, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if record.ParentPath == "" {
		return nil, ErrDestinationChanged
	}
	if (root != "" && vault.Overlaps(record.ParentPath, root)) || (profile != "" && vault.Overlaps(record.ParentPath, profile)) {
		return nil, platform.ErrBoundary
	}
	parent, err := platform.OpenDirectory(record.ParentPath)
	if err != nil {
		return nil, ErrDestinationChanged
	}
	if !parent.Info.Directory || parent.Info.ID != record.ParentIdentity {
		parent.Close()
		return nil, ErrDestinationChanged
	}
	return parent, nil
}

func isExistError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, fs.ErrExist) || os.IsExist(err) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "already exists") || strings.Contains(message, "file exists")
}

func hashFileAt(parent *platform.Directory, name string, maxBytes int64) ([]byte, string, platform.Info, error) {
	file, meta, err := parent.OpenFile(name)
	if err != nil {
		return nil, "", meta, err
	}
	if meta.Directory || meta.Links != 1 || meta.Size < 0 || meta.Size > maxBytes {
		_ = file.Close()
		if meta.Size > maxBytes {
			return nil, "", meta, vault.ErrExceeded
		}
		return nil, "", meta, platform.ErrBoundary
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxBytes+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return nil, "", meta, err
	}
	if int64(len(data)) > maxBytes || int64(len(data)) != meta.Size {
		return nil, "", meta, vault.ErrConflict
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]), meta, nil
}

func callPublishHook(hook func(string, string) error, phase, target string) error {
	if hook == nil {
		return nil
	}
	return hook(phase, target)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func cleanupTempFile(parent *platform.Directory, temp, identity string) {
	if identity == "" {
		return
	}
	current, err := parent.Stat(temp)
	if err != nil || current.ID != identity || current.Directory {
		return
	}
	_ = parent.Remove(temp)
}

func targetFileMatches(parent *platform.Directory, name string, expected []byte, expectedHash string) bool {
	data, hash, _, err := hashFileAt(parent, name, int64(len(expected))+1)
	return err == nil && len(data) == len(expected) && hash == expectedHash
}

func publishFile(ctx context.Context, root, profile string, record destinationRecord, data []byte, maxBytes int64, hook func(string, string) error) (WriteResult, error) {
	if int64(len(data)) > maxBytes {
		return WriteResult{}, ErrLimit
	}
	parent, err := validateParent(ctx, root, profile, record)
	if err != nil {
		return WriteResult{}, err
	}
	defer parent.Close()
	name := record.TargetName
	if !validDestinationName(name) || (record.Kind == "file" && filepath.Base(record.FilePath) != name) {
		return WriteResult{}, vault.ErrName
	}
	if _, err := parent.Stat(name); err == nil {
		return WriteResult{}, fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return WriteResult{}, err
	}
	temp := ".atlas-export-" + uuid.NewString() + ".tmp"
	file, err := parent.CreateFile(temp)
	if err != nil {
		return WriteResult{}, err
	}
	tempInfo, statErr := parent.Stat(temp)
	if statErr != nil {
		_ = file.Close()
		return WriteResult{}, statErr
	}
	tempIdentity := tempInfo.ID
	cleanup := func() { cleanupTempFile(parent, temp, tempIdentity) }
	if err := ctx.Err(); err != nil {
		_ = file.Close()
		cleanup()
		return WriteResult{}, ErrCancelled
	}
	writeErr := func() error {
		written, err := file.Write(data)
		if err == nil && written != len(data) {
			err = io.ErrShortWrite
		}
		if err == nil {
			err = file.Sync()
		}
		return err
	}()
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		cleanup()
		return WriteResult{}, err
	}
	expectedHash := sha256Hex(data)
	verifiedData, verifiedHash, verifiedInfo, err := hashFileAt(parent, temp, int64(len(data))+1)
	if err != nil || verifiedInfo.ID != tempIdentity || len(verifiedData) != len(data) || verifiedHash != expectedHash {
		cleanup()
		if err != nil {
			return WriteResult{}, err
		}
		return WriteResult{}, vault.ErrUncertain
	}
	if err := callPublishHook(hook, "before-publish", "file:"+name); err != nil {
		cleanup()
		return WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		cleanup()
		return WriteResult{}, ErrCancelled
	}
	publishErr := parent.Publish(temp, name)
	if publishErr != nil && !isExistError(publishErr) {
		// The move may have completed despite an ambiguous failure. Compare the
		// actual target before deciding; never touch foreign data.
		if targetFileMatches(parent, name, data, verifiedHash) {
			publishErr = nil
		} else {
			cleanup()
			return WriteResult{Status: StateUncertain, Kind: "file", Path: filepath.Join(record.ParentPath, name),
				Message: "Проверьте итоговый файл: результат записи не подтверждён."}, ErrUncertainPublish
		}
	}
	if publishErr != nil {
		cleanup()
		return WriteResult{}, fs.ErrExist
	}
	finalData, finalHash, finalInfo, finalErr := hashFileAt(parent, name, int64(len(data))+1)
	if finalErr != nil || len(finalData) != len(data) || finalHash != verifiedHash || finalInfo.ID != tempIdentity {
		cleanup()
		return WriteResult{Status: StateUncertain, Kind: "file", Path: filepath.Join(record.ParentPath, name),
			Message: "Проверьте итоговый файл: результат записи не подтверждён."}, ErrUncertainPublish
	}
	if err := callPublishHook(hook, "after-publish", "file:"+filepath.Join(record.ParentPath, name)); err != nil {
		// A lost completion signal is reconciled by comparing the actual file.
		if targetFileMatches(parent, name, data, verifiedHash) {
			return WriteResult{Status: StateCompleted, Kind: "file", Path: filepath.Join(record.ParentPath, name),
				Files: 1, Bytes: int64(len(data)), SHA256: verifiedHash, Message: "Результат сверен по фактическому файлу."}, nil
		}
		return WriteResult{Status: StateUncertain, Kind: "file", Path: filepath.Join(record.ParentPath, name),
			Message: "Проверьте итоговый файл: результат записи не подтверждён."}, ErrUncertainPublish
	}
	return WriteResult{Status: StateCompleted, Kind: "file", Path: filepath.Join(record.ParentPath, name),
		Files: 1, Bytes: int64(len(data)), SHA256: verifiedHash}, nil
}

type siteManifestEntry struct {
	Size int64
	Hash string
}

// ensureTreeDir opens or creates the directory chain rootTemp/relative under
// parent. The returned close function releases all pinned handles.
func ensureTreeDir(parent *platform.Directory, rootTemp, relative string) (*platform.Directory, func(), error) {
	first, err := parent.OpenChild(rootTemp, "")
	if err != nil {
		return nil, nil, err
	}
	opened := []*platform.Directory{first}
	closeFn := func() {
		for i := len(opened) - 1; i >= 0; i-- {
			opened[i].Close()
		}
	}
	current := first
	if relative == "." || relative == "" {
		return current, closeFn, nil
	}
	for _, segment := range strings.Split(relative, "/") {
		if !validDestinationName(segment) || segment == "." || segment == ".." {
			closeFn()
			return nil, nil, vault.ErrName
		}
		next, err := current.OpenChild(segment, "")
		if errors.Is(err, fs.ErrNotExist) {
			if createErr := current.CreateDir(segment); createErr != nil && !isExistError(createErr) {
				closeFn()
				return nil, nil, createErr
			}
			next, err = current.OpenChild(segment, "")
		}
		if err != nil {
			closeFn()
			return nil, nil, err
		}
		opened = append(opened, next)
		current = next
	}
	return current, closeFn, nil
}

func writeTree(ctx context.Context, parent *platform.Directory, rootTemp string, files map[string][]byte, maxBytes int64) (map[string]siteManifestEntry, int64, error) {
	manifest := make(map[string]siteManifestEntry, len(files))
	names := make([]string, 0, len(files))
	for name := range files {
		if path.Clean(name) != name || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
			return nil, 0, vault.ErrName
		}
		names = append(names, name)
	}
	sort.Strings(names)
	var total int64
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, total, err
		}
		data := files[name]
		if int64(len(data)) > maxBytes {
			return nil, total, ErrLimit
		}
		dir, closeFn, err := ensureTreeDir(parent, rootTemp, path.Dir(name))
		if err != nil {
			return nil, total, err
		}
		file, err := dir.CreateFile(path.Base(name))
		if err != nil {
			closeFn()
			return nil, total, err
		}
		written, writeErr := file.Write(data)
		if writeErr == nil && written != len(data) {
			writeErr = io.ErrShortWrite
		}
		if writeErr == nil {
			writeErr = file.Sync()
		}
		closeErr := file.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			closeFn()
			return nil, total, err
		}
		verifyData, verifyHash, _, err := hashFileAt(dir, path.Base(name), int64(len(data))+1)
		closeFn()
		if err != nil || len(verifyData) != len(data) || verifyHash != sha256Hex(data) {
			if err != nil {
				return nil, total, err
			}
			return nil, total, vault.ErrUncertain
		}
		manifest[name] = siteManifestEntry{Size: int64(len(data)), Hash: verifyHash}
		total += int64(len(data))
	}
	return manifest, total, nil
}

func verifyTree(parent *platform.Directory, rootName string, expected map[string]siteManifestEntry, maxBytes int64) bool {
	root, err := parent.OpenChild(rootName, "")
	if err != nil {
		return false
	}
	defer root.Close()
	seen := 0
	var walk func(dir *platform.Directory, relative string) bool
	walk = func(dir *platform.Directory, relative string) bool {
		entries, err := dir.Entries()
		if err != nil {
			return false
		}
		for _, entry := range entries {
			name := entry.Name()
			child := name
			if relative != "" {
				child = relative + "/" + name
			}
			info, err := dir.Stat(name)
			if err != nil {
				return false
			}
			if info.Directory {
				next, err := dir.OpenChild(name, info.ID)
				if err != nil {
					return false
				}
				ok := walk(next, child)
				next.Close()
				if !ok {
					return false
				}
				continue
			}
			want, ok := expected[child]
			if !ok || info.Links != 1 {
				return false
			}
			data, hash, _, err := hashFileAt(dir, name, maxBytes+1)
			if err != nil || int64(len(data)) != want.Size || hash != want.Hash {
				return false
			}
			seen++
		}
		return true
	}
	if !walk(root, "") {
		return false
	}
	return seen == len(expected)
}

func publishTree(ctx context.Context, root, profile string, record destinationRecord, files map[string][]byte, maxBytes int64, hook func(string, string) error) (WriteResult, error) {
	parent, err := validateParent(ctx, root, profile, record)
	if err != nil {
		return WriteResult{}, err
	}
	defer parent.Close()
	name := record.TargetName
	if !validDestinationName(name) {
		return WriteResult{}, vault.ErrName
	}
	if _, err := parent.Stat(name); err == nil {
		return WriteResult{}, fs.ErrExist
	} else if !errors.Is(err, fs.ErrNotExist) {
		return WriteResult{}, err
	}
	temp := ".atlas-export-" + uuid.NewString() + ".tmp"
	if err := parent.CreateDir(temp); err != nil {
		return WriteResult{}, err
	}
	tempInfo, err := parent.Stat(temp)
	if err != nil || !tempInfo.Directory {
		return WriteResult{}, vault.ErrUncertain
	}
	tempIdentity := tempInfo.ID
	removeOwnTemp := func() {
		current, statErr := parent.Stat(temp)
		if statErr == nil && current.ID == tempIdentity && current.Directory {
			_ = parent.RemoveTree(context.Background(), temp, tempIdentity)
		}
	}
	manifest, total, err := writeTree(ctx, parent, temp, files, maxBytes)
	if err != nil {
		removeOwnTemp()
		if errors.Is(err, context.Canceled) {
			return WriteResult{}, ErrCancelled
		}
		return WriteResult{}, err
	}
	if !verifyTree(parent, temp, manifest, maxBytes) {
		removeOwnTemp()
		return WriteResult{}, vault.ErrUncertain
	}
	if err := callPublishHook(hook, "before-publish", "folder:"+name); err != nil {
		removeOwnTemp()
		return WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		removeOwnTemp()
		return WriteResult{}, ErrCancelled
	}
	publishErr := parent.Publish(temp, name)
	if publishErr != nil && !isExistError(publishErr) {
		if verifyTree(parent, name, manifest, maxBytes) {
			publishErr = nil
		} else {
			removeOwnTemp()
			return WriteResult{Status: StateUncertain, Kind: "folder", Path: filepath.Join(record.ParentPath, name), Files: len(files), Bytes: total,
				Message: "Проверьте итоговый каталог: результат записи не подтверждён."}, ErrUncertainPublish
		}
	}
	if publishErr != nil {
		removeOwnTemp()
		return WriteResult{}, fs.ErrExist
	}
	if !verifyTree(parent, name, manifest, maxBytes) {
		removeOwnTemp()
		return WriteResult{Status: StateUncertain, Kind: "folder", Path: filepath.Join(record.ParentPath, name), Files: len(files), Bytes: total,
			Message: "Проверьте итоговый каталог: результат записи не подтверждён."}, ErrUncertainPublish
	}
	targetPath := filepath.Join(record.ParentPath, name)
	if err := callPublishHook(hook, "after-publish", "folder:"+targetPath); err != nil {
		if verifyTree(parent, name, manifest, maxBytes) {
			return WriteResult{Status: StateCompleted, Kind: "folder", Path: targetPath, Files: len(files), Bytes: total,
				Message: "Результат сверен по фактическому каталогу."}, nil
		}
		return WriteResult{Status: StateUncertain, Kind: "folder", Path: targetPath, Files: len(files), Bytes: total,
			Message: "Проверьте итоговый каталог: результат записи не подтверждён."}, ErrUncertainPublish
	}
	return WriteResult{Status: StateCompleted, Kind: "folder", Path: targetPath, Files: len(files), Bytes: total}, nil
}
