package app

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"time"

	"atlas/internal/platform"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

const pickedTTL = 10 * time.Minute

type pickedAttachment struct {
	directory string
	name      string
	identity  string
	size      int64
	digest    string
	at        time.Time
}

type PickedFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type PickFilesResponse struct {
	Cancelled bool         `json:"cancelled"`
	Items     []PickedFile `json:"items"`
}

// ChooseAttachmentFiles returns short-lived identifiers bound to the current
// session. Absolute paths never cross the bridge; they stay in the Go process.
func (a *App) ChooseAttachmentFiles(ref SessionRef) Result[PickFilesResponse] {
	if check := within(a, ref, func(*active) (Done, error) { return Done{}, nil }); !check.OK {
		return Result[PickFilesResponse]{Error: check.Error}
	}
	a.dialogMu.Lock()
	names, err := a.dialogs.ChooseFiles()
	a.dialogMu.Unlock()
	if err != nil {
		return result(PickFilesResponse{}, errDialog)
	}
	if len(names) == 0 {
		return result(PickFilesResponse{Cancelled: true, Items: []PickedFile{}}, nil)
	}
	return within(a, ref, func(s *active) (PickFilesResponse, error) {
		if len(names) > 100 {
			return PickFilesResponse{}, vault.ErrExceeded
		}
		now := time.Now()
		for id, item := range s.picked {
			if now.Sub(item.at) > pickedTTL {
				delete(s.picked, id)
			}
		}
		items := make([]PickedFile, 0, len(names))
		for _, absolute := range names {
			picked, err := inspectPicked(absolute, now)
			if err != nil {
				return PickFilesResponse{}, err
			}
			id := uuid.NewString()
			if len(s.picked) >= 1000 {
				var oldestID string
				var oldest time.Time
				for key, item := range s.picked {
					if oldestID == "" || item.at.Before(oldest) {
						oldestID, oldest = key, item.at
					}
				}
				delete(s.picked, oldestID)
			}
			s.picked[id] = picked
			items = append(items, PickedFile{ID: id, Name: picked.name, Size: picked.size})
		}
		return PickFilesResponse{Items: items}, nil
	})
}

func inspectPicked(absolute string, now time.Time) (pickedAttachment, error) {
	cleaned := filepath.Clean(absolute)
	if !filepath.IsAbs(cleaned) || filepath.Base(cleaned) == "." || filepath.Base(cleaned) == ".." {
		return pickedAttachment{}, platform.ErrBoundary
	}
	dir, err := platform.OpenDirectory(filepath.Dir(cleaned))
	if err != nil {
		return pickedAttachment{}, err
	}
	defer dir.Close()
	name := filepath.Base(cleaned)
	file, meta, err := dir.OpenFile(name)
	if err != nil {
		return pickedAttachment{}, err
	}
	if meta.Directory || meta.Links != 1 || meta.Size < 0 || meta.Size > vault.MaxImage {
		_ = file.Close()
		if meta.Size > vault.MaxImage {
			return pickedAttachment{}, vault.ErrExceeded
		}
		return pickedAttachment{}, platform.ErrBoundary
	}
	hash := sha256.New()
	written, readErr := io.Copy(hash, io.LimitReader(file, vault.MaxImage+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return pickedAttachment{}, err
	}
	if written > vault.MaxImage || written != meta.Size {
		return pickedAttachment{}, vault.ErrConflict
	}
	current, err := dir.Stat(name)
	if err != nil || current.ID != meta.ID || current.Size != meta.Size || current.Directory || current.Links != 1 {
		return pickedAttachment{}, vault.ErrStaleNode
	}
	return pickedAttachment{directory: dir.Path, name: name, identity: meta.ID, size: meta.Size,
		digest: hex.EncodeToString(hash.Sum(nil)), at: now}, nil
}

func readPicked(s *active, id string) (string, []byte, error) {
	if id == "" {
		return "", nil, vault.ErrOperation
	}
	picked, ok := s.picked[id]
	if !ok || time.Since(picked.at) > pickedTTL {
		delete(s.picked, id)
		return "", nil, vault.ErrStaleNode
	}
	dir, err := platform.OpenDirectory(picked.directory)
	if err != nil {
		return "", nil, err
	}
	defer dir.Close()
	file, meta, err := dir.OpenFile(picked.name)
	if err != nil {
		return "", nil, err
	}
	if meta.Directory || meta.Links != 1 || meta.ID != picked.identity || meta.Size != picked.size {
		_ = file.Close()
		return "", nil, vault.ErrStaleNode
	}
	data, readErr := io.ReadAll(io.LimitReader(file, vault.MaxImage+1))
	closeErr := file.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return "", nil, err
	}
	if int64(len(data)) > vault.MaxImage {
		return "", nil, vault.ErrExceeded
	}
	if int64(len(data)) != picked.size {
		return "", nil, vault.ErrStaleNode
	}
	hash := sha256.Sum256(data)
	if hex.EncodeToString(hash[:]) != picked.digest {
		return "", nil, vault.ErrStaleNode
	}
	current, err := dir.Stat(picked.name)
	if err != nil || current.ID != picked.identity || current.Size != picked.size || current.Links != 1 {
		return "", nil, vault.ErrStaleNode
	}
	return picked.name, data, nil
}

type ResolveVaultPathRequest struct {
	SessionRef
	Path string `json:"path"`
}

func (a *App) ResolveVaultPath(req ResolveVaultPathRequest) Result[vault.Node] {
	return within(a, req.SessionRef, func(s *active) (vault.Node, error) {
		if req.Path == "" || len(req.Path) > 4096 || !vault.IndexPathAllowed(req.Path) {
			return vault.Node{}, vault.ErrOperation
		}
		return s.vault.Lookup(req.Path)
	})
}

type AttachmentPrepareRequest struct {
	SessionRef
	FromID      string `json:"fromId"`
	OperationID string `json:"operationId"`
	SourceName  string `json:"sourceName,omitempty"`
	PickedID    string `json:"pickedId,omitempty"`
}

func (a *App) PrepareAttachment(req AttachmentPrepareRequest) Result[vault.AttachmentPlan] {
	return within(a, req.SessionRef, func(s *active) (vault.AttachmentPlan, error) {
		if req.PickedID != "" {
			if req.SourceName != "" || req.FromID == "" || !validOpaqueID(req.OperationID) {
				return vault.AttachmentPlan{}, vault.ErrOperation
			}
			name, data, err := readPicked(s, req.PickedID)
			if err != nil {
				return vault.AttachmentPlan{}, err
			}
			return s.vault.PrepareAttachment(vault.AttachmentImportInput{
				FromID: req.FromID, OperationID: req.OperationID, SourceName: name, Data: data,
			})
		}
		return s.vault.PrepareAttachment(vault.AttachmentImportInput{
			FromID: req.FromID, OperationID: req.OperationID, SourceName: req.SourceName, Data: []byte{},
		})
	})
}

type AttachmentImportRequest struct {
	SessionRef
	FromID               string `json:"fromId"`
	OperationID          string `json:"operationId"`
	SourceName           string `json:"sourceName,omitempty"`
	Base64               string `json:"base64,omitempty"`
	PickedID             string `json:"pickedId,omitempty"`
	ExpectedNoteRevision string `json:"expectedNoteRevision,omitempty"`
	Confirmed            bool   `json:"confirmed"`
}

type AttachmentImportResponse struct {
	Cancelled  bool              `json:"cancelled"`
	Attachment *vault.Attachment `json:"attachment,omitempty"`
}

func (a *App) ImportAttachment(req AttachmentImportRequest) Result[AttachmentImportResponse] {
	if !req.Confirmed || !validOpaqueID(req.OperationID) {
		return result(AttachmentImportResponse{}, vault.ErrOperation)
	}
	if len(req.Base64) > base64.StdEncoding.EncodedLen(vault.MaxImage) {
		return result(AttachmentImportResponse{}, vault.ErrExceeded)
	}
	if req.PickedID != "" && req.Base64 != "" {
		return result(AttachmentImportResponse{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (AttachmentImportResponse, error) {
		if !s.vault.HasOperation(req.OperationID) {
			if err := s.allowVaultWrite(); err != nil {
				return AttachmentImportResponse{}, err
			}
		}
		var sourceName string
		var data []byte
		if req.PickedID != "" {
			name, picked, err := readPicked(s, req.PickedID)
			if err != nil {
				return AttachmentImportResponse{}, err
			}
			sourceName, data = name, picked
		} else {
			decoded, err := base64.StdEncoding.DecodeString(req.Base64)
			if err != nil {
				return AttachmentImportResponse{}, vault.ErrOperation
			}
			if len(decoded) > vault.MaxImage {
				return AttachmentImportResponse{}, vault.ErrExceeded
			}
			sourceName, data = req.SourceName, decoded
		}
		attachment, err := s.vault.ImportAttachment(s.ctx, vault.AttachmentImportInput{
			FromID: req.FromID, OperationID: req.OperationID, SourceName: sourceName,
			ExpectedNoteRevision: req.ExpectedNoteRevision, Data: data,
		})
		if err == nil {
			s.invalidateAttachmentScanLocked()
			a.applyAttachmentEffect(s, req.OperationID, attachment.Path)
		}
		out := AttachmentImportResponse{}
		if attachment.Path != "" {
			copied := attachment
			out.Attachment = &copied
		}
		return out, err
	})
}

func (a *App) applyAttachmentEffect(s *active, operationID, path string) {
	if !a.markNoteEffect(s, operationID) {
		return
	}
	if s.index != nil {
		s.index.Notify(path)
	}
	a.scheduleVaultAutoCommit(s, path, path)
}

type AttachmentSettingsView struct {
	Settings vault.AttachmentSettings `json:"settings"`
	Example  string                   `json:"example"`
	Defaults vault.AttachmentSettings `json:"defaults"`
}

type AttachmentSettingsRequest struct {
	SessionRef
	Folder   string `json:"folder"`
	Template string `json:"template"`
}

type AttachmentSettingsPreviewRequest struct {
	SessionRef
	Folder     string `json:"folder"`
	Template   string `json:"template"`
	SourceName string `json:"sourceName,omitempty"`
}

type AttachmentSettingsPreview struct {
	Example string `json:"example"`
}

func attachmentSettingsView(settings vault.AttachmentSettings) AttachmentSettingsView {
	view := AttachmentSettingsView{Settings: settings, Defaults: vault.DefaultAttachmentSettings()}
	example, err := vault.ExampleAttachmentName(settings, "пример.png", time.Now(), "0123456789ab")
	if err == nil {
		view.Example = example
	}
	return view
}

func (a *App) AttachmentSettings(ref SessionRef) Result[AttachmentSettingsView] {
	return within(a, ref, func(s *active) (AttachmentSettingsView, error) {
		settings, err := vault.ReadAttachmentSettings(s.vault.DataDir)
		if err != nil {
			return AttachmentSettingsView{}, err
		}
		return attachmentSettingsView(settings), nil
	})
}

func (a *App) PreviewAttachmentSettings(req AttachmentSettingsPreviewRequest) Result[AttachmentSettingsPreview] {
	return within(a, req.SessionRef, func(s *active) (AttachmentSettingsPreview, error) {
		sourceName := req.SourceName
		if sourceName == "" {
			sourceName = "пример.png"
		}
		example, err := vault.ExampleAttachmentName(vault.AttachmentSettings{
			Folder: req.Folder, Template: req.Template, Folders: []string{vault.Attachments},
		}, sourceName, time.Now(), "0123456789ab")
		if err != nil {
			return AttachmentSettingsPreview{}, err
		}
		return AttachmentSettingsPreview{Example: example}, nil
	})
}

func (a *App) SetAttachmentSettings(req AttachmentSettingsRequest) Result[AttachmentSettingsView] {
	return within(a, req.SessionRef, func(s *active) (AttachmentSettingsView, error) {
		settings := vault.AttachmentSettings{Folder: req.Folder, Template: req.Template}
		previous, err := vault.ReadAttachmentSettings(s.vault.DataDir)
		if err != nil {
			return AttachmentSettingsView{}, err
		}
		settings.Folders = previous.Folders
		if err := vault.WriteAttachmentSettings(s.vault.DataDir, settings); err != nil {
			return AttachmentSettingsView{}, err
		}
		s.invalidateAttachmentScanLocked()
		updated, err := vault.ReadAttachmentSettings(s.vault.DataDir)
		if err != nil {
			return AttachmentSettingsView{}, err
		}
		return attachmentSettingsView(updated), nil
	})
}

func (a *App) ResetAttachmentSettings(ref SessionRef) Result[AttachmentSettingsView] {
	return within(a, ref, func(s *active) (AttachmentSettingsView, error) {
		settings, err := vault.ResetAttachmentSettings(s.vault.DataDir)
		if err != nil {
			return AttachmentSettingsView{}, err
		}
		s.invalidateAttachmentScanLocked()
		return attachmentSettingsView(settings), nil
	})
}
