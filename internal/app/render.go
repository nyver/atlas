package app

import (
	"context"
	"encoding/base64"
	"errors"
	"math"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"atlas/internal/document"
	"atlas/internal/render"
	"atlas/internal/vault"
)

type PreviewRequest struct {
	FileRequest
	JobID      string  `json:"jobId"`
	Engine     string  `json:"engine"`
	Source     string  `json:"source"`
	SourceHash string  `json:"sourceHash"`
	Revision   string  `json:"revision"`
	FirstLine  int     `json:"firstLine"`
	EditSeq    int     `json:"editSeq"`
	Theme      string  `json:"theme"`
	Scale      float64 `json:"scale"`
	Dirty      bool    `json:"dirty"`
}

type PreviewResponse struct {
	JobID      string       `json:"jobId"`
	SourceHash string       `json:"sourceHash"`
	EditSeq    int          `json:"editSeq"`
	Line       int          `json:"line"`
	Asset      *vault.Asset `json:"asset,omitempty"`
	Diagnostic *Failure     `json:"diagnostic,omitempty"`
}

type previewSource struct {
	text, revision string
	cache          *render.Cache
	root           string
	tools          render.Tools
}

func (a *App) RenderDiagram(req PreviewRequest) Result[PreviewResponse] {
	if !validOpaqueID(req.JobID) || !validOpaqueID(req.FileID) || req.EditSeq < 0 || req.FirstLine < 0 || req.FirstLine > vault.MaxText ||
		(req.Theme != "default" && req.Theme != "dark") || math.IsNaN(req.Scale) || req.Scale < 0.5 || req.Scale > 3 ||
		(req.Engine != "svg" && req.Engine != "mermaid" && req.Engine != "plantuml") {
		return result(PreviewResponse{}, vault.ErrOperation)
	}
	if len(req.Source) > render.MaxSource {
		return result(PreviewResponse{}, render.ErrLimit)
	}
	input := within(a, req.SessionRef, func(s *active) (previewSource, error) {
		return preparePreview(s, req)
	})
	if !input.OK {
		return Result[PreviewResponse]{Error: input.Error}
	}
	current := *input.Value
	source := req.Source
	diskSource := req.Engine == "svg" || (req.FirstLine == 0 && !req.Dirty && source == "")
	if diskSource {
		source = current.text
	}
	if req.Engine != "svg" {
		source = strings.ReplaceAll(strings.ReplaceAll(source, "\r\n", "\n"), "\r", "\n")
		if len(source) > render.MaxSource {
			return result(PreviewResponse{}, render.ErrLimit)
		}
	}
	if !utf8.ValidString(source) {
		return result(PreviewResponse{}, vault.ErrUnsupported)
	}
	sourceHash := render.SourceHash(source)
	if req.SourceHash != "" && sourceHash != req.SourceHash {
		return result(PreviewResponse{}, vault.ErrOperation)
	}
	response := PreviewResponse{JobID: req.JobID, SourceHash: sourceHash, EditSeq: req.EditSeq}
	var diagnostic error
	var saved bool
	preview := a.runPreview(req.SessionRef, req.JobID, req.Engine, func(ctx context.Context) (render.Picture, error) {
		saved = diskSource || (!req.Dirty && req.FirstLine == 0 && source == current.text) ||
			(!req.Dirty && req.FirstLine > 0 && document.DiagramFenceMatches(current.text, source, req.Engine, req.FirstLine))
		picture, err := generatePreview(ctx, req, current, source, sourceHash, saved)
		if ctx.Err() == nil && err != nil {
			diagnostic = err
			return render.Picture{}, nil
		}
		return picture, err
	})
	if !preview.OK {
		return Result[PreviewResponse]{Error: preview.Error}
	}
	return within(a, req.SessionRef, func(s *active) (PreviewResponse, error) {
		if saved || req.Engine == "plantuml" {
			recheck := req
			if saved {
				recheck.Revision = current.revision
			}
			fresh, err := preparePreview(s, recheck)
			if err != nil {
				return PreviewResponse{}, err
			}
			if fresh.tools != current.tools {
				return PreviewResponse{}, errChanged
			}
		}
		if diagnostic != nil {
			_ = s.log.write(renderModule, renderOutcome(diagnostic), 0, s.renders.Pending(), 0)
			failure := failureFor(diagnostic)
			response.Diagnostic = &failure
			var details render.Diagnostic
			if errors.As(diagnostic, &details) && details.Line > 0 {
				response.Line = details.Line + max(0, req.FirstLine-1)
			}
			return response, nil
		}
		picture := *preview.Value
		response.Asset = &vault.Asset{MIME: "image/png", Base64: base64.StdEncoding.EncodeToString(picture.PNG), Width: picture.Width,
			Height: picture.Height, Revision: current.revision}
		return response, nil
	})
}

func preparePreview(s *active, req PreviewRequest) (previewSource, error) {
	input := previewSource{cache: s.previews, root: s.vault.RootPath}
	node, err := s.vault.Registered(req.FileID)
	if err != nil {
		return input, err
	}
	if req.Engine == "svg" {
		if !strings.EqualFold(path.Ext(node.Path), ".svg") || req.Source != "" || req.FirstLine != 0 || req.Dirty {
			return input, vault.ErrOperation
		}
		data, revision, err := s.vault.ReadSVG(req.FileID, req.Revision)
		input.text, input.revision = string(data), revision
		return input, err
	}
	if req.FirstLine == 0 && vault.DiagramEngine(node.Path) != req.Engine || req.FirstLine > 0 && node.Kind != "note" {
		return input, vault.ErrOperation
	}
	doc, err := s.vault.Read(req.FileID)
	if err != nil {
		return input, err
	}
	if doc.FileID != req.FileID || (req.Revision != "" && doc.Revision != req.Revision) {
		return input, vault.ErrConflict
	}
	input.text, input.revision = doc.Text, doc.Revision
	if req.Engine == "plantuml" {
		input.tools, err = render.ReadTools(s.vault.DataDir)
	}
	return input, err
}

func generatePreview(ctx context.Context, req PreviewRequest, current previewSource, source, sourceHash string, saved bool) (render.Picture, error) {
	var version string
	var err error
	if req.Engine == "plantuml" {
		current.tools, err = render.ResolveTools(ctx, current.root, current.tools)
		if err != nil {
			return render.Picture{}, err
		}
		version, err = render.PlantVersion(ctx, current.root, current.tools)
	} else {
		version, err = render.BrowserVersion(req.Engine)
	}
	if err != nil {
		return render.Picture{}, err
	}
	key := render.CacheKey(req.Engine, version, sourceHash, req.Theme, req.Scale)
	if cached, ok := current.cache.Get(key, saved); ok {
		return cached, nil
	}
	var picture render.Picture
	if req.Engine == "plantuml" {
		picture, err = render.PlantUML(ctx, current.root, current.tools, source)
		if err == nil {
			// Check that the selected runtime still matches the cache identity.
			if current.tools.SelectedMode() == render.Bundled {
				_, err = render.ResolveTools(ctx, current.root, current.tools)
			} else {
				var fresh string
				fresh, err = render.PlantVersion(ctx, current.root, current.tools)
				if err == nil && fresh != version {
					err = errChanged
				}
			}
		}
	} else {
		picture, err = render.Browser(ctx, req.Engine, source, req.Theme, req.Scale)
	}
	if err == nil {
		current.cache.Put(ctx, key, saved, picture)
	}
	return picture, err
}

type SnippetRequest struct {
	SessionRef
	JobID  string  `json:"jobId"`
	Engine string  `json:"engine"`
	Source string  `json:"source"`
	Scale  float64 `json:"scale"`
}

// RenderSnippet renders a diagram that is not part of any vault file, such as a
// mermaid block inside an assistant answer. The picture is cached only in
// memory because the source has no stable revision to key the disk cache by.
func (a *App) RenderSnippet(req SnippetRequest) Result[PreviewResponse] {
	source := strings.ReplaceAll(strings.ReplaceAll(req.Source, "\r\n", "\n"), "\r", "\n")
	scale := req.Scale
	if scale == 0 {
		scale = 1
	}
	if !validOpaqueID(req.JobID) || req.Engine != "mermaid" || source == "" ||
		math.IsNaN(scale) || scale < 0.5 || scale > 3 {
		return result(PreviewResponse{}, vault.ErrOperation)
	}
	if len(source) > render.MaxSource {
		return result(PreviewResponse{}, render.ErrLimit)
	}
	if !utf8.ValidString(source) {
		return result(PreviewResponse{}, vault.ErrUnsupported)
	}
	cache := within(a, req.SessionRef, func(s *active) (*render.Cache, error) { return s.previews, nil })
	if !cache.OK {
		return Result[PreviewResponse]{Error: cache.Error}
	}
	sourceHash := render.SourceHash(source)
	response := PreviewResponse{JobID: req.JobID, SourceHash: sourceHash}
	var diagnostic error
	preview := a.runPreview(req.SessionRef, req.JobID, req.Engine, func(ctx context.Context) (render.Picture, error) {
		version, err := render.BrowserVersion(req.Engine)
		if err != nil {
			return render.Picture{}, err
		}
		key := render.CacheKey(req.Engine, version, sourceHash, "default", scale)
		if cached, ok := (*cache.Value).Get(key, false); ok {
			return cached, nil
		}
		picture, err := render.Browser(ctx, req.Engine, source, "default", scale)
		if err == nil {
			(*cache.Value).Put(ctx, key, false, picture)
		}
		if ctx.Err() == nil && err != nil {
			diagnostic = err
			return render.Picture{}, nil
		}
		return picture, err
	})
	if !preview.OK {
		return Result[PreviewResponse]{Error: preview.Error}
	}
	return within(a, req.SessionRef, func(s *active) (PreviewResponse, error) {
		if diagnostic != nil {
			_ = s.log.write(renderModule, renderOutcome(diagnostic), 0, s.renders.Pending(), 0)
			failure := failureFor(diagnostic)
			response.Diagnostic = &failure
			var details render.Diagnostic
			if errors.As(diagnostic, &details) && details.Line > 0 {
				response.Line = details.Line
			}
			return response, nil
		}
		picture := *preview.Value
		response.Asset = &vault.Asset{MIME: "image/png", Base64: base64.StdEncoding.EncodeToString(picture.PNG),
			Width: picture.Width, Height: picture.Height}
		return response, nil
	})
}

func (a *App) CancelPreview(req JobRequest) Result[Done] {
	if !validOpaqueID(req.JobID) {
		return result(Done{}, vault.ErrOperation)
	}
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		s.renders.Cancel(req.JobID)
		return Done{}, nil
	})
}

func (a *App) runPreview(ref SessionRef, id, engine string, run func(context.Context) (render.Picture, error)) Result[render.Picture] {
	started := time.Now()
	queue := within(a, ref, func(s *active) (*render.Queue, error) { return s.renders, nil })
	if !queue.OK {
		return Result[render.Picture]{Error: queue.Error}
	}
	picture, err := (*queue.Value).Run(id, engine, run)
	return within(a, ref, func(s *active) (render.Picture, error) {
		if err != nil {
			_ = s.log.write(renderModule, renderOutcome(err), time.Since(started), s.renders.Pending(), 0)
		}
		return picture, err
	})
}
