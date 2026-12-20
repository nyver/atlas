package exporter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"atlas/internal/render"
)

// DefaultRenderer connects the export pipeline to the existing local diagram
// engines: Mermaid/SVG through the isolated WebView2 worker and PlantUML
// through the configured local Java runtime.
type DefaultRenderer struct {
	Root       string
	ProfileDir string
}

func NewDefaultRenderer(root, profile string) *DefaultRenderer {
	return &DefaultRenderer{Root: root, ProfileDir: profile}
}

func (r *DefaultRenderer) Identity(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	tools, err := render.ReadTools(r.ProfileDir)
	if err != nil {
		return "", err
	}
	browser, browserErr := render.BrowserVersion("mermaid")
	if browserErr != nil {
		browser = "unavailable"
	}
	payload := struct {
		Tools   render.Tools
		Browser string
	}{tools, browser}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (r *DefaultRenderer) Render(ctx context.Context, engine, source string) ([]byte, int, int, error) {
	callCtx, cancel := context.WithTimeout(ctx, render.Timeout)
	defer cancel()
	switch engine {
	case "mermaid", "svg":
		picture, err := render.Browser(callCtx, engine, source, "default", 1)
		if err != nil {
			return nil, 0, 0, err
		}
		return picture.PNG, picture.Width, picture.Height, nil
	case "plantuml":
		tools, err := render.ReadTools(r.ProfileDir)
		if err != nil {
			return nil, 0, 0, err
		}
		resolved, err := render.ResolveTools(callCtx, r.Root, tools)
		if err != nil {
			return nil, 0, 0, err
		}
		picture, err := render.PlantUML(callCtx, r.Root, resolved, source)
		if err != nil {
			return nil, 0, 0, err
		}
		return picture.PNG, picture.Width, picture.Height, nil
	default:
		return nil, 0, 0, render.ErrEngine
	}
}
