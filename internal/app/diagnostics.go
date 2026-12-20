package app

import (
	"encoding/json"
	"errors"
	"strings"

	"atlas/internal/index"
	"atlas/internal/render"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type DiagnosticEngine struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	State   string `json:"state"`
	Source  string `json:"source,omitempty"`
}

type DiagnosticSnapshot struct {
	Application   string              `json:"application"`
	Engines       []DiagnosticEngine  `json:"engines"`
	Index         index.Diagnostics   `json:"index"`
	Assistant     DiagnosticAssistant `json:"assistant"`
	CacheBytes    int64               `json:"cacheBytes"`
	RenderPending int                 `json:"renderPending"`
	Warnings      []string            `json:"warnings"`
}

// DiagnosticAssistant intentionally carries only health and counts. Chat text,
// source snippets, provider keys and operation bytes never enter diagnostics.
type DiagnosticAssistant struct {
	Available bool   `json:"available"`
	State     string `json:"state"`
	Chats     int    `json:"chats"`
}

type DiagnosticRequest struct {
	SessionRef
	IncludePaths bool `json:"includePaths"`
}

type DiagnosticReport struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type DiagnosticSaveRequest struct {
	SessionRef
	ID string `json:"id"`
}

type diagnosticPicker interface {
	SaveDiagnostics() (string, error)
}

func SetBuildVersions(a *App, application, sqlite string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.version, a.sqliteVersion = application, sqlite
}

func (a *App) Diagnostics(ref SessionRef) Result[DiagnosticSnapshot] {
	settings := a.RendererSettings(ref)
	if !settings.OK {
		return Result[DiagnosticSnapshot]{Error: settings.Error}
	}
	return within(a, ref, func(s *active) (DiagnosticSnapshot, error) {
		return a.diagnostics(s, *settings.Value), nil
	})
}

func (a *App) diagnostics(s *active, settings RendererSettings) DiagnosticSnapshot {
	engine := func(name, version string, present bool) DiagnosticEngine {
		state := "unavailable"
		if present {
			state = "unverified"
			if version != "" {
				state = "available"
			}
		}
		return DiagnosticEngine{Name: name, Version: version, State: state}
	}
	browser, browserErr := render.BrowserVersion("mermaid")
	mermaid, webview, _ := strings.Cut(browser, "|")
	plantEngine := func(name, version string) DiagnosticEngine {
		value := engine(name, version, settings.Available && version != "")
		value.Source = settings.Mode
		return value
	}
	repository, _ := s.git.Settings()
	snapshot := DiagnosticSnapshot{Application: a.version, RenderPending: s.renders.Pending(), Warnings: []string{},
		Engines: []DiagnosticEngine{
			engine("SQLite FTS5", a.sqliteVersion, s.index != nil),
			engine("WebView2", webview, browserErr == nil),
			engine("Mermaid", mermaid, browserErr == nil),
			engine("Git", "", repository.Available),
			plantEngine("Java", settings.JavaVersion),
			plantEngine("PlantUML", settings.Version),
			plantEngine("Graphviz", settings.GraphvizVersion),
		},
	}
	snapshot.Assistant = DiagnosticAssistant{State: "unavailable"}
	if s.assistant != nil {
		status, _ := s.assistant.HistoryStatus()
		snapshot.Assistant.Available = status.Available
		snapshot.Assistant.Chats = status.Chats
		if status.Available {
			snapshot.Assistant.State = "available"
		}
	}
	snapshot.Index.Issues = []index.DiagnosticIssue{}
	if s.index != nil {
		var err error
		snapshot.Index, err = s.index.Diagnostics(s.ctx)
		if err != nil {
			snapshot.Warnings = append(snapshot.Warnings, failureFor(err).Code)
		}
	} else {
		snapshot.Index.Code = "INDEX_UNAVAILABLE"
	}
	if settings.Unavailable {
		snapshot.Warnings = append(snapshot.Warnings, "RENDER_CONFIG")
	} else if settings.Problem != "" && settings.Mode == render.Bundled {
		snapshot.Warnings = append(snapshot.Warnings, "RENDER_BUNDLE")
	}
	var err error
	snapshot.CacheBytes, err = s.previews.DiskBytes()
	if err != nil {
		snapshot.Warnings = append(snapshot.Warnings, "CACHE_UNAVAILABLE")
	}
	return snapshot
}

func (a *App) PrepareDiagnosticReport(req DiagnosticRequest) Result[DiagnosticReport] {
	settings := a.RendererSettings(req.SessionRef)
	if !settings.OK {
		return Result[DiagnosticReport]{Error: settings.Error}
	}
	return within(a, req.SessionRef, func(s *active) (DiagnosticReport, error) {
		snapshot := a.diagnostics(s, *settings.Value)
		if !req.IncludePaths {
			for i := range snapshot.Index.Issues {
				snapshot.Index.Issues[i].Path = ""
			}
		}
		payload, err := json.MarshalIndent(snapshot, "", "  ")
		if err != nil {
			return DiagnosticReport{}, err
		}
		s.report = DiagnosticReport{ID: uuid.NewString(), Text: string(payload) + "\n"}
		return s.report, nil
	})
}

func (a *App) SaveDiagnosticReport(req DiagnosticSaveRequest) Result[Done] {
	a.dialogMu.Lock()
	defer a.dialogMu.Unlock()
	readReport := func(s *active) (DiagnosticReport, error) {
		if req.ID == "" || s.report.ID != req.ID {
			return DiagnosticReport{}, vault.ErrOperation
		}
		return s.report, nil
	}
	checked := within(a, req.SessionRef, readReport)
	if !checked.OK {
		return Result[Done]{Error: checked.Error}
	}
	picker, ok := a.dialogs.(diagnosticPicker)
	if !ok {
		return result(Done{}, errDialog)
	}
	path, err := picker.SaveDiagnostics()
	if err != nil {
		return result(Done{}, errDialog)
	}
	if path == "" {
		return result(Done{Cancelled: true}, nil)
	}
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		report, err := readReport(s)
		if err != nil {
			return Done{}, err
		}
		if vault.Overlaps(path, a.profiles.Home) {
			return Done{}, vault.ErrOperation
		}
		err = vault.SaveDiagnosticReport(s.ctx, path, report.Text)
		if err == nil {
			s.report = DiagnosticReport{}
		}
		return Done{}, err
	})
}

func indexOutcome(status index.Status) diagnosticOutcome {
	switch status.Code {
	case "":
		return diagnosticOK
	case "INDEX_CORRUPT":
		return diagnosticCorrupt
	case "INDEX_BUSY":
		return diagnosticBusy
	case "CANCELLED":
		return diagnosticCancelled
	default:
		return diagnosticFailed
	}
}

func renderOutcome(err error) diagnosticOutcome {
	if errors.Is(err, render.ErrCancelled) {
		return diagnosticCancelled
	}
	if errors.Is(err, render.ErrBusy) {
		return diagnosticBusy
	}
	if err != nil {
		return diagnosticFailed
	}
	return diagnosticOK
}
