package app

import (
	"context"

	"atlas/internal/render"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type RendererSettings struct {
	Java            string `json:"java"`
	JAR             string `json:"jar"`
	Graphviz        string `json:"graphviz"`
	Version         string `json:"version"`
	Unavailable     bool   `json:"unavailable"`
	Mode            string `json:"mode"`
	JavaVersion     string `json:"javaVersion"`
	GraphvizVersion string `json:"graphvizVersion"`
	Available       bool   `json:"available"`
	Problem         string `json:"problem"`
}

type ToolRequest struct {
	SessionRef
	Kind  string `json:"kind"`
	Clear bool   `json:"clear"`
}

type RendererModeRequest struct {
	SessionRef
	Mode string `json:"mode"`
}

type rendererPicker interface {
	ChooseRenderTool(kind string) (string, error)
}

func (a *App) RendererSettings(ref SessionRef) Result[RendererSettings] {
	type setup struct {
		root  string
		ctx   context.Context
		tools render.Tools
	}
	current := within(a, ref, func(s *active) (setup, error) {
		tools, err := render.ReadTools(s.vault.DataDir)
		return setup{s.vault.RootPath, s.ctx, tools}, err
	})
	if !current.OK {
		if current.Error.Code == "RENDER_CONFIG" {
			return result(RendererSettings{Unavailable: true}, nil)
		}
		return Result[RendererSettings]{Error: current.Error}
	}
	config := current.Value.tools
	settings := RendererSettings{Java: config.Java, JAR: config.JAR, Graphviz: config.Graphviz, Mode: config.SelectedMode()}
	ctx, cancel := context.WithTimeout(current.Value.ctx, render.Timeout)
	defer cancel()
	effective, err := render.ResolveTools(ctx, current.Value.root, config)
	if err == nil {
		_, err = render.PlantVersion(ctx, current.Value.root, effective)
	}
	if err == nil {
		settings.Available = true
		settings.Version, settings.JavaVersion, settings.GraphvizVersion = effective.JARVersion, effective.JavaVersion, effective.GraphvizVersion
	} else {
		settings.Problem = failureFor(err).Message
	}
	return within(a, ref, func(s *active) (RendererSettings, error) {
		fresh, err := render.ReadTools(s.vault.DataDir)
		if err != nil {
			return RendererSettings{}, err
		}
		if fresh != config {
			return RendererSettings{}, errChanged
		}
		return settings, nil
	})
}

func (a *App) SetRendererMode(req RendererModeRequest) Result[RendererSettings] {
	if req.Mode != render.Bundled && req.Mode != render.External {
		return result(RendererSettings{}, vault.ErrOperation)
	}
	changed := within(a, req.SessionRef, func(s *active) (Done, error) {
		tools, err := render.ReadTools(s.vault.DataDir)
		if err != nil {
			return Done{}, err
		}
		tools.Mode = req.Mode
		return Done{}, render.WriteTools(s.vault.DataDir, tools)
	})
	if !changed.OK {
		return Result[RendererSettings]{Error: changed.Error}
	}
	return a.RendererSettings(req.SessionRef)
}

func (a *App) ChooseRendererTool(req ToolRequest) Result[RendererSettings] {
	if req.Kind != "java" && req.Kind != "jar" && req.Kind != "graphviz" {
		return result(RendererSettings{}, vault.ErrOperation)
	}
	var selected string
	current := within(a, req.SessionRef, func(s *active) (render.Tools, error) {
		return render.ReadTools(s.vault.DataDir)
	})
	if !current.OK {
		return Result[RendererSettings]{Error: current.Error}
	}
	if !req.Clear {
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
	changed := within(a, req.SessionRef, func(s *active) (Done, error) {
		tools, err := render.ReadTools(s.vault.DataDir)
		if err != nil {
			return Done{}, err
		}
		if tools != *current.Value {
			return Done{}, errChanged
		}
		if selected != "" {
			selected, err = render.ToolPath(s.vault.RootPath, selected, req.Kind)
			if err != nil {
				return Done{}, err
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
		tools.Mode = render.External
		tools.JARVersion, tools.JARHash = "", ""
		tools.JavaVersion, tools.GraphvizVersion = "", ""
		return Done{}, render.WriteTools(s.vault.DataDir, tools)
	})
	if !changed.OK {
		return Result[RendererSettings]{Error: changed.Error}
	}
	return a.RendererSettings(req.SessionRef)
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
		effective, err := render.ResolveTools(ctx, current.Value.root, current.Value.tools)
		if err != nil {
			return render.Picture{}, err
		}
		verified, err = render.VerifyTools(ctx, current.Value.root, effective)
		return render.Picture{}, err
	})
	if !checked.OK {
		return Result[RendererSettings]{Error: checked.Error}
	}
	changed := within(a, ref, func(s *active) (Done, error) {
		tools, err := render.ReadTools(s.vault.DataDir)
		if err != nil {
			return Done{}, err
		}
		if tools != current.Value.tools {
			return Done{}, errChanged
		}
		if tools.SelectedMode() == render.Bundled {
			return Done{}, nil
		}
		return Done{}, render.WriteTools(s.vault.DataDir, verified)
	})
	if !changed.OK {
		return Result[RendererSettings]{Error: changed.Error}
	}
	return a.RendererSettings(ref)
}
