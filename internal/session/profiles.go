package session

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

var (
	ErrProfiles = errors.New("profile catalogue damaged")
	ErrRebind   = errors.New("root identity changed")
	ErrManaged  = errors.New("service directory overlap")
)

type Recent struct {
	VaultID       string    `json:"vaultId"`
	Name          string    `json:"name"`
	LastOpened    time.Time `json:"lastOpened"`
	ForgetPending bool      `json:"forgetPending,omitempty"`
}

type profile struct {
	Recent
	Path     string `json:"path"`
	Identity string `json:"identity"`
}

type catalogue struct {
	Version  int       `json:"schemaVersion"`
	Profiles []profile `json:"profiles"`
}

type Profiles struct {
	Home string
}

func (p Profiles) read() (catalogue, error) {
	var data catalogue
	err := vault.ReadJSON(filepath.Join(p.Home, "profiles.json"), &data)
	if errors.Is(err, fs.ErrNotExist) {
		return catalogue{Version: 1}, nil
	}
	if err != nil || data.Version != 1 {
		return catalogue{}, ErrProfiles
	}
	for _, entry := range data.Profiles {
		id, err := uuid.Parse(entry.VaultID)
		if err != nil || id.String() != entry.VaultID || id == uuid.Nil || entry.Identity == "" || !filepath.IsAbs(entry.Path) {
			return catalogue{}, ErrProfiles
		}
	}
	return data, nil
}

func (p Profiles) Recent() ([]Recent, error) {
	result := []Recent{}
	data, err := p.read()
	if err != nil {
		return nil, err
	}
	for _, entry := range data.Profiles {
		recent := entry.Recent
		recent.ForgetPending = p.forgetPending(recent.VaultID)
		result = append(result, recent)
	}
	slices.SortFunc(result, func(a, b Recent) int { return b.LastOpened.Compare(a.LastOpened) })
	return result, nil
}

func (p Profiles) OpenRecent(id string) (*vault.Workspace, Recent, error) {
	data, err := p.read()
	if err != nil {
		return nil, Recent{}, err
	}
	for _, entry := range data.Profiles {
		if entry.VaultID != id {
			continue
		}
		if p.forgetPending(id) {
			return nil, Recent{}, ErrForgetPending
		}
		return p.open(entry.Path, false, false, data)
	}
	return nil, Recent{}, fs.ErrNotExist
}

func (p Profiles) Choose(root string, rebind, resetCatalogue bool) (*vault.Workspace, Recent, error) {
	if vault.Overlaps(root, p.Home) {
		return nil, Recent{}, ErrManaged
	}
	data, err := p.read()
	if err != nil {
		if !resetCatalogue || !errors.Is(err, ErrProfiles) {
			return nil, Recent{}, err
		}
		data = catalogue{Version: 1}
	}
	return p.open(root, rebind, err != nil, data)
}

func backupCatalogue(home string) error {
	filename := filepath.Join(home, "profiles.json")
	return os.Rename(filename, filename+".damaged-"+uuid.NewString())
}

func (p Profiles) open(root string, rebind, resetCatalogue bool, data catalogue) (*vault.Workspace, Recent, error) {
	if vault.Overlaps(root, p.Home) {
		return nil, Recent{}, ErrManaged
	}
	id := uuid.NewString()
	w, err := vault.Open(root, id, filepath.Join(p.Home, "vaults", id))
	if err != nil {
		return nil, Recent{}, err
	}
	if vault.Overlaps(w.RootPath, p.Home) {
		return nil, Recent{}, ErrManaged
	}
	index := slices.IndexFunc(data.Profiles, func(entry profile) bool {
		return strings.EqualFold(entry.Path, w.RootPath)
	})
	entry := profile{Path: w.RootPath, Identity: w.RootIdentity}
	entry.Name = filepath.Base(w.RootPath)
	entry.VaultID = id
	entry.LastOpened = time.Now().UTC()
	if index >= 0 {
		old := data.Profiles[index]
		if p.forgetPending(old.VaultID) {
			return nil, Recent{}, ErrForgetPending
		}
		if old.Identity != w.RootIdentity && !rebind {
			return nil, Recent{}, ErrRebind
		}
		if old.Identity == w.RootIdentity {
			entry.VaultID = old.VaultID
		}
		data.Profiles[index] = entry
	} else {
		data.Profiles = append(data.Profiles, entry)
	}
	if resetCatalogue {
		// Preserve the damaged catalogue for manual recovery of older profiles.
		if err := backupCatalogue(p.Home); err != nil {
			return nil, Recent{}, err
		}
	}
	if err := vault.WriteJSON(filepath.Join(p.Home, "profiles.json"), data); err != nil {
		return nil, Recent{}, err
	}
	w.VaultID = entry.VaultID
	w.DataDir = filepath.Join(p.Home, "vaults", entry.VaultID)
	return w, entry.Recent, nil
}
