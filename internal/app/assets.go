package app

import (
	"encoding/base64"
	"path/filepath"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

type ImportRequest struct {
	SessionRef
	FromID    string `json:"fromId"`
	Base64    string `json:"base64"`
	Confirmed bool   `json:"confirmed"`
}

type ImportResponse struct {
	Cancelled  bool              `json:"cancelled"`
	Attachment *vault.Attachment `json:"attachment,omitempty"`
}

type AssetRequest struct {
	FileRequest
	Revision string `json:"revision"`
}

type VisualRequest struct {
	LinkRequest
	Wiki bool `json:"wiki"`
}

func (a *App) ResolveVisual(req VisualRequest) Result[vault.Node] {
	return within(a, req.SessionRef, func(s *active) (vault.Node, error) {
		return s.vault.ResolveVisual(req.FromID, req.Target, req.Wiki)
	})
}

type CopyRequest struct {
	SessionRef
	Text string `json:"text"`
}

func (a *App) ImportImage(req ImportRequest) Result[ImportResponse] {
	if !req.Confirmed || len(req.Base64) > base64.StdEncoding.EncodedLen(vault.MaxImage) {
		return result(ImportResponse{}, vault.ErrOperation)
	}
	var selected string
	if req.Base64 == "" {
		if check := within(a, req.SessionRef, func(*active) (Done, error) { return Done{}, nil }); !check.OK {
			return Result[ImportResponse]{Error: check.Error}
		}
		a.dialogMu.Lock()
		name, err := a.dialogs.ChooseImage()
		a.dialogMu.Unlock()
		if err != nil {
			return result(ImportResponse{}, errDialog)
		}
		if name == "" {
			return result(ImportResponse{Cancelled: true}, nil)
		}
		selected = name
	}
	return within(a, req.SessionRef, func(s *active) (ImportResponse, error) {
		if err := s.allowVaultWrite(); err != nil {
			return ImportResponse{}, err
		}
		var data []byte
		var err error
		sourceName := "clipboard"
		if selected != "" {
			data, err = vault.PickedImage(selected)
			sourceName = filepath.Base(selected)
		} else {
			data, err = base64.StdEncoding.DecodeString(req.Base64)
		}
		if err != nil {
			return ImportResponse{}, err
		}
		operationID := uuid.NewString()
		attachment, err := s.vault.ImportAttachment(s.ctx, vault.AttachmentImportInput{
			FromID: req.FromID, OperationID: operationID, SourceName: sourceName, Data: data, ForceImage: true,
		})
		if err == nil {
			s.invalidateAttachmentScanLocked()
			a.applyAttachmentEffect(s, operationID, attachment.Path)
		}
		return ImportResponse{Attachment: &attachment}, err
	})
}

func (a *App) ReadAsset(req AssetRequest) Result[vault.Asset] {
	return within(a, req.SessionRef, func(s *active) (vault.Asset, error) { return s.vault.ReadAsset(req.FileID, req.Revision) })
}

func (a *App) SaveCopy(req CopyRequest) Result[Done] {
	if check := within(a, req.SessionRef, func(*active) (Done, error) { return Done{}, nil }); !check.OK {
		return check
	}
	if len(req.Text) > vault.MaxText {
		return result(Done{}, vault.ErrExceeded)
	}
	a.dialogMu.Lock()
	name, err := a.dialogs.SaveCopy()
	a.dialogMu.Unlock()
	if err != nil {
		return result(Done{}, errDialog)
	}
	if name == "" {
		return result(Done{Cancelled: true}, nil)
	}
	return within(a, req.SessionRef, func(s *active) (Done, error) { return Done{}, vault.SaveCopy(s.ctx, name, req.Text) })
}
