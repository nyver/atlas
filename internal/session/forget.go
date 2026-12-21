package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"atlas/internal/gitversion"
	"atlas/internal/platform"
	"atlas/internal/vault"
)

var (
	ErrForgetPending = errors.New("profile cleanup pending")
	ErrForgetStale   = errors.New("profile cleanup preview changed")
)

type ForgetPreview struct {
	VaultID          string   `json:"vaultId"`
	Name             string   `json:"name"`
	Drafts           []string `json:"drafts"`
	Recovery         []string `json:"recovery"`
	HistoryEvents    int      `json:"historyEvents"`
	HistoryBytes     int64    `json:"historyBytes"`
	AssistantHistory bool     `json:"assistantHistory"`
	GitMergeCopies   int      `json:"gitMergeCopies"`
	Unreadable       int      `json:"unreadable"`
	ForgetPending    bool     `json:"forgetPending"`
	FilesRemain      bool     `json:"filesRemain"`
}

type ForgetPlan struct {
	Preview  ForgetPreview
	entry    profile
	objectID string
	recovery [32]byte
}

type ForgetResult struct {
	Complete  bool     `json:"complete"`
	Remaining []string `json:"remaining"`
}

type forgetMarker struct {
	ObjectID string `json:"objectId"`
}

func markerName(id string) string { return "forget-" + id + ".json" }

func (p Profiles) forgetPending(id string) bool {
	_, err := os.Lstat(filepath.Join(p.Home, markerName(id)))
	return !errors.Is(err, fs.ErrNotExist)
}

func (p Profiles) PreviewForget(ctx context.Context, id string) (ForgetPlan, error) {
	home, err := platform.OpenDirectory(p.Home)
	if err != nil {
		return ForgetPlan{}, err
	}
	defer home.Close()
	data, err := p.read()
	if err != nil {
		return ForgetPlan{}, err
	}
	return p.inspectForget(ctx, data, id)
}

func (p Profiles) inspectForget(ctx context.Context, data catalogue, id string) (ForgetPlan, error) {
	at := slices.IndexFunc(data.Profiles, func(entry profile) bool { return entry.VaultID == id })
	if at < 0 {
		return ForgetPlan{}, fs.ErrNotExist
	}
	for _, entry := range data.Profiles {
		if vault.Overlaps(entry.Path, p.Home) {
			return ForgetPlan{}, platform.ErrBoundary
		}
	}
	entry := data.Profiles[at]
	plan := ForgetPlan{entry: entry, Preview: ForgetPreview{
		VaultID: id, Name: entry.Name, Drafts: []string{}, Recovery: []string{}, ForgetPending: p.forgetPending(id),
	}}
	root := filepath.Join(p.Home, "vaults", id)
	directory, err := platform.OpenDirectory(root)
	if err == nil {
		defer directory.Close()
		plan.objectID = directory.Info.ID
		plan.Preview.FilesRemain = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ForgetPlan{}, err
	}
	if plan.Preview.ForgetPending {
		var marker forgetMarker
		if err := readForgetMarker(p.Home, id, &marker); err != nil {
			return ForgetPlan{}, err
		}
		if plan.objectID != "" && plan.objectID != marker.ObjectID {
			return ForgetPlan{}, platform.ErrBoundary
		}
	}
	hash := sha256.New()
	if directory != nil {
		for _, kind := range []string{"drafts", "recovery"} {
			if err := scanRecovery(ctx, root, kind, json.NewEncoder(hash), &plan.Preview); err != nil {
				return ForgetPlan{}, err
			}
		}
		if err := scanHistory(ctx, root, json.NewEncoder(hash), &plan.Preview); err != nil {
			return ForgetPlan{}, err
		}
		encoder := json.NewEncoder(hash)
		for _, name := range []string{"assistant.sqlite", "assistant.sqlite-wal", "assistant.sqlite-shm", "assistant.sqlite-journal"} {
			info, err := directory.Stat(name)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return ForgetPlan{}, err
			}
			if info.Directory || info.Links != 1 {
				return ForgetPlan{}, platform.ErrBoundary
			}
			plan.Preview.AssistantHistory = true
			if err := encoder.Encode(struct {
				Kind     string
				Name     string
				Size     int64
				Modified int64
			}{"assistant", name, info.Size, info.Modified}); err != nil {
				return ForgetPlan{}, err
			}
		}
		mergeOps, mergeUnreadable := gitversion.CountMergeBackups(root)
		plan.Preview.GitMergeCopies = mergeOps
		plan.Preview.Unreadable += mergeUnreadable
		if err := encoder.Encode(struct {
			Kind       string
			Operations int
			Unreadable int
		}{"git-merges", mergeOps, mergeUnreadable}); err != nil {
			return ForgetPlan{}, err
		}
	}
	copy(plan.recovery[:], hash.Sum(nil))
	return plan, nil
}

func readForgetMarker(home, id string, marker *forgetMarker) error {
	directory, err := platform.OpenDirectory(home)
	if err != nil {
		return err
	}
	defer directory.Close()
	file, data, err := directory.OpenFile(markerName(id))
	if err != nil {
		return err
	}
	defer file.Close()
	if data.Links != 1 {
		return platform.ErrBoundary
	}
	decoder := json.NewDecoder(io.LimitReader(file, 1024))
	if err := decoder.Decode(marker); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return ErrForgetStale
	}
	return nil
}

func scanRecovery(ctx context.Context, root, kind string, records *json.Encoder, preview *ForgetPreview) error {
	directory, err := platform.OpenDirectory(filepath.Join(root, kind))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer directory.Close()
	entries, err := directory.Entries()
	if err != nil {
		return err
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	if err := records.Encode([2]string{kind, directory.Info.ID}); err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		file, object, err := directory.OpenFile(entry.Name())
		var content []byte
		const limit = 6*vault.MaxText + 65536
		if err == nil {
			if object.Links != 1 {
				_ = file.Close()
				return platform.ErrBoundary
			}
			content, err = io.ReadAll(io.LimitReader(file, limit+1))
			err = errors.Join(err, file.Close())
		} else if errors.Is(err, platform.ErrBoundary) {
			return err
		}
		valid := false
		if err == nil && len(content) <= limit {
			if path, ok := vault.RecoveryPath(preview.VaultID, kind, entry.Name(), content); ok {
				if kind == "drafts" {
					preview.Drafts = append(preview.Drafts, path)
				} else {
					preview.Recovery = append(preview.Recovery, path)
				}
				valid = true
			}
		}
		if !valid {
			preview.Unreadable++
		}
		state := struct {
			Name, ID string
			Modified time.Time
			Size     int64
			Hash     [32]byte
			Valid    bool
		}{entry.Name(), object.ID, info.ModTime(), info.Size(), sha256.Sum256(content), valid}
		if err := records.Encode(state); err != nil {
			return err
		}
	}
	return nil
}

func scanHistory(ctx context.Context, root string, records *json.Encoder, preview *ForgetPreview) error {
	directory, err := platform.OpenDirectory(filepath.Join(root, "history"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer directory.Close()
	if err := records.Encode([2]string{"history", directory.Info.ID}); err != nil {
		return err
	}
	var walk func(*platform.Directory, string) error
	walk = func(dir *platform.Directory, prefix string) error {
		entries, err := dir.Entries()
		if err != nil {
			return err
		}
		slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			relative := pathJoin(prefix, entry.Name())
			state := struct {
				Name       string
				Modified   time.Time
				Size       int64
				Hash       [32]byte
				Count      int
				Unreadable int
			}{Name: relative, Modified: info.ModTime(), Size: info.Size()}
			if info.IsDir() {
				child, err := platform.OpenDirectory(filepath.Join(directory.Path, filepath.FromSlash(relative)))
				if err != nil {
					return err
				}
				err = walk(child, relative)
				child.Close()
				if err != nil {
					return err
				}
				// Directory timestamps on Windows can lag behind the last child
				// removal, so only the stable tree shape participates in the hash.
				if err := records.Encode([2]string{"history-dir", relative}); err != nil {
					return err
				}
				continue
			}
			if entry.Name() == "manifest.json" {
				file, _, openErr := dir.OpenFile(entry.Name())
				var content []byte
				if openErr == nil {
					content, openErr = io.ReadAll(io.LimitReader(file, 6*vault.MaxText+65536))
					openErr = errors.Join(openErr, file.Close())
				}
				if openErr == nil {
					state.Hash = sha256.Sum256(content)
					var manifest struct {
						Version int `json:"schemaVersion"`
						Docs    []struct {
							Events []struct {
								Size int64 `json:"size"`
							} `json:"events"`
						} `json:"docs"`
					}
					if json.Unmarshal(content, &manifest) == nil && manifest.Version == 1 {
						for _, doc := range manifest.Docs {
							state.Count += len(doc.Events)
							for _, event := range doc.Events {
								preview.HistoryBytes += event.Size
							}
						}
						preview.HistoryEvents += state.Count
						state.Count = 0
					} else {
						state.Unreadable = 1
						preview.Unreadable++
					}
				} else {
					state.Unreadable = 1
					preview.Unreadable++
				}
			}
			if err := records.Encode(state); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(directory, "")
}

func pathJoin(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "/" + name
}

func (p Profiles) Forget(ctx context.Context, plan ForgetPlan, removeSecrets func(string) error) (ForgetResult, error) {
	home, err := platform.OpenDirectory(p.Home)
	if err != nil {
		return ForgetResult{}, err
	}
	defer home.Close()
	data, err := p.read()
	if err != nil {
		return ForgetResult{}, err
	}
	id := plan.entry.VaultID
	actual, err := p.inspectForget(ctx, data, id)
	if err != nil {
		return ForgetResult{}, err
	}
	if actual.entry != plan.entry || actual.objectID != plan.objectID || actual.recovery != plan.recovery ||
		actual.Preview.ForgetPending != plan.Preview.ForgetPending {
		return ForgetResult{}, ErrForgetStale
	}
	result := ForgetResult{Remaining: []string{}}
	marker := filepath.Join(p.Home, markerName(id))
	if !actual.Preview.ForgetPending {
		expected := forgetMarker{ObjectID: actual.objectID}
		if err := vault.WriteJSON(marker, expected); err != nil {
			var saved forgetMarker
			if readForgetMarker(p.Home, id, &saved) != nil || saved != expected {
				return result, err
			}
		}
	}
	if err := p.removeForgetTree(ctx, actual); err != nil {
		result.Remaining = append(result.Remaining, "files")
	}
	if err := removeSecrets(id); err != nil {
		result.Remaining = append(result.Remaining, "credentials")
	}
	if len(result.Remaining) != 0 {
		return result, nil
	}
	data.Profiles = slices.DeleteFunc(data.Profiles, func(entry profile) bool { return entry.VaultID == id })
	if err := vault.WriteJSON(filepath.Join(p.Home, "profiles.json"), data); err != nil {
		saved, readErr := p.read()
		if readErr != nil || slices.ContainsFunc(saved.Profiles, func(entry profile) bool { return entry.VaultID == id }) {
			result.Remaining = append(result.Remaining, "catalogue")
			return result, nil
		}
	}
	// A leftover marker for a removed ID is inert. New profiles use fresh IDs.
	_ = home.Remove(markerName(id))
	result.Complete = true
	return result, nil
}

func (p Profiles) removeForgetTree(ctx context.Context, plan ForgetPlan) error {
	parent, err := platform.OpenDirectory(filepath.Join(p.Home, "vaults"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer parent.Close()
	id := plan.entry.VaultID
	if plan.objectID != "" {
		err = parent.RemoveTree(ctx, id, plan.objectID)
	}
	_, checkErr := parent.Stat(id)
	if errors.Is(checkErr, fs.ErrNotExist) {
		return nil
	}
	return errors.Join(ErrForgetPending, err, checkErr)
}
