package app

import (
	"context"
	"errors"

	"atlas/internal/render"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type RendererSettings struct {
	Java        string `json:"java"`
	JAR         string `json:"jar"`
	Graphviz    string `json:"graphviz"`
	Version     string `json:"version"`
	Unavailable bool   `json:"unavailable"`
}

type ToolRequest struct {
	SessionRef
	Kind  string `json:"kind"`
	Clear bool   `json:"clear"`
}

type rendererPicker interface {
	ChooseRenderTool(kind string) (string, error)
}

func rendererSettings(tools render.Tools) RendererSettings {
	return RendererSettings{Java: tools.Java, JAR: tools.JAR, Graphviz: tools.Graphviz, Version: tools.JARVersion}
}

func (a *App) RendererSettings(ref SessionRef) Result[RendererSettings] {
	return within(a, ref, func(s *active) (RendererSettings, error) {
		tools, err := render.ReadTools(s.vault.DataDir)
		if errors.Is(err, render.ErrConfig) {
			return RendererSettings{Unavailable: true}, nil
		}
		return rendererSettings(tools), err
	})
}

func (a *App) ChooseRendererTool(req ToolRequest) Result[RendererSettings] {
	if req.Kind != "java" && req.Kind != "jar" && req.Kind != "graphviz" {
		return result(RendererSettings{}, vault.ErrOperation)
	}
	var selected string
	if !req.Clear {
		if current := a.RendererSettings(req.SessionRef); !current.OK || current.Value.Unavailable {
			return current
		}
		picker, ok := a.dialogs.(rendererPicker)
		if !ok {
			return result(RendererSettings{}, errDialog)
		}
		a.dialogMu.Lock()
		path, err := picker.ChooseRenderTool(req.Kind)
		a.dialogMu.Unlock()
		if err != nil {
			return result(RendererSettings{}, errDialog)
		}
		if path == "" {
			return a.RendererSettings(req.SessionRef)
		}
		selected = path
	}
	return within(a, req.SessionRef, func(s *active) (RendererSettings, error) {
		tools, err := render.ReadTools(s.vault.DataDir)
		if err != nil {
			return RendererSettings{}, err
		}
		if selected != "" {
			selected, err = render.ToolPath(s.vault.RootPath, selected, req.Kind)
			if err != nil {
				return RendererSettings{}, err
			}
		}
		switch req.Kind {
		case "java":
			tools.Java = selected
		case "jar":
			tools.JAR = selected
		case "graphviz":
			tools.Graphviz = selected
		}
		tools.JARVersion, tools.JARHash = "", ""
		tools.JavaVersion, tools.GraphvizVersion = "", ""
		return rendererSettings(tools), render.WriteTools(s.vault.DataDir, tools)
	})
}

func (a *App) VerifyRendererTools(ref SessionRef) Result[RendererSettings] {
	type setup struct {
		root  string
		tools render.Tools
	}
	current := within(a, ref, func(s *active) (setup, error) {
		tools, err := render.ReadTools(s.vault.DataDir)
		return setup{s.vault.RootPath, tools}, err
	})
	if !current.OK {
		return Result[RendererSettings]{Error: current.Error}
	}
	var verified render.Tools
	checked := a.runPreview(ref, uuid.NewString(), "plantuml", func(ctx context.Context) (render.Picture, error) {
		var err error
		verified, err = render.VerifyTools(ctx, current.Value.root, current.Value.tools)
		return render.Picture{}, err
	})
	if !checked.OK {
		return Result[RendererSettings]{Error: checked.Error}
	}
	return within(a, ref, func(s *active) (RendererSettings, error) {
		tools, err := render.ReadTools(s.vault.DataDir)
		if err != nil {
			return RendererSettings{}, err
		}
		if tools != current.Value.tools {
			return RendererSettings{}, errChanged
		}
		return rendererSettings(verified), render.WriteTools(s.vault.DataDir, verified)
	})
}
