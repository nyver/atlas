package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"atlas/internal/render"
	"atlas/internal/vault"
)

type PDFInfoRequest struct {
	SessionRef
	FileID string `json:"fileId"`
}

type PDFInfoResponse struct {
	FileID   string `json:"fileId"`
	Path     string `json:"path"`
	Revision string `json:"revision"`
}

type PDFRequest struct {
	SessionRef
	FileID   string `json:"fileId"`
	Revision string `json:"revision"`
	Page     int    `json:"page"`
	JobID    string `json:"jobId"`
}

type PDFResponse struct {
	JobID      string       `json:"jobId"`
	Revision   string       `json:"revision"`
	Page       int          `json:"page"`
	Pages      int          `json:"pages"`
	Asset      *vault.Asset `json:"asset,omitempty"`
	Diagnostic *Failure     `json:"diagnostic,omitempty"`
}

func validPDFRevision(value string) bool {
	if !strings.HasPrefix(value, "sha256:") || len(value) != 71 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value[7:])
	return err == nil
}

func validatePDFHeader(data []byte) error {
	if len(data) < 5 || !bytes.HasPrefix(data, []byte("%PDF-")) {
		return render.ErrFormat
	}
	return nil
}

func (a *App) PreparePDF(req PDFInfoRequest) Result[PDFInfoResponse] {
	if !validOpaqueID(req.FileID) {
		return result(PDFInfoResponse{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (PDFInfoResponse, error) {
		node, err := s.vault.Registered(req.FileID)
		if err != nil {
			return PDFInfoResponse{}, err
		}
		data, rev, err := s.vault.ReadPDF(req.FileID, "")
		if err != nil {
			return PDFInfoResponse{}, err
		}
		if err := validatePDFHeader(data); err != nil {
			return PDFInfoResponse{}, err
		}
		return PDFInfoResponse{FileID: node.ID, Path: node.Path, Revision: rev}, nil
	})
}

func (a *App) RenderPDF(req PDFRequest) Result[PDFResponse] {
	if !validOpaqueID(req.JobID) || !validOpaqueID(req.FileID) || req.Page < 1 || req.Page > 100000 ||
		!validPDFRevision(req.Revision) {
		return result(PDFResponse{}, vault.ErrOperation)
	}
	type pdfSource struct {
		data     []byte
		revision string
		path     string
	}
	input := within(a, req.SessionRef, func(s *active) (pdfSource, error) {
		node, err := s.vault.Registered(req.FileID)
		if err != nil {
			return pdfSource{}, err
		}
		data, rev, err := s.vault.ReadPDF(req.FileID, req.Revision)
		if err != nil {
			return pdfSource{}, err
		}
		if err := validatePDFHeader(data); err != nil {
			return pdfSource{}, err
		}
		return pdfSource{data: data, revision: rev, path: node.Path}, nil
	})
	if !input.OK {
		return Result[PDFResponse]{Error: input.Error}
	}
	current := *input.Value
	response := PDFResponse{JobID: req.JobID, Revision: current.revision, Page: req.Page}
	var diagnostic error
	var pages int
	preview := a.runPreview(req.SessionRef, req.JobID, "pdf", func(ctx context.Context) (render.Picture, error) {
		picture, total, err := render.PDFPage(ctx, current.data, req.Page)
		pages = total
		if ctx.Err() == nil && err != nil {
			diagnostic = err
			return render.Picture{}, nil
		}
		return picture, err
	})
	if !preview.OK {
		return Result[PDFResponse]{Error: preview.Error}
	}
	return within(a, req.SessionRef, func(s *active) (PDFResponse, error) {
		if diagnostic != nil {
			_ = s.log.write(renderModule, renderOutcome(diagnostic), 0, s.renders.Pending(), 0)
			failure := failureFor(diagnostic)
			response.Pages = pages
			response.Diagnostic = &failure
			return response, nil
		}
		// Revalidate the object and its revision after rendering so a stale
		// picture can never be shown for a replaced PDF.
		if _, _, err := s.vault.ReadPDF(req.FileID, current.revision); err != nil {
			return PDFResponse{}, err
		}
		picture := *preview.Value
		response.Pages = pages
		response.Asset = &vault.Asset{MIME: "image/png", Base64: base64.StdEncoding.EncodeToString(picture.PNG),
			Width: picture.Width, Height: picture.Height, Revision: current.revision}
		return response, nil
	})
}

func (a *App) CancelPDF(req JobRequest) Result[Done] {
	if !validOpaqueID(req.JobID) {
		return result(Done{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		s.renders.Cancel(req.JobID)
		return Done{}, nil
	})
}
