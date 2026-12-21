package main

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"atlas/internal/app"
	"atlas/internal/assistant"
	"atlas/internal/editorwindow"
	"atlas/internal/index"
	"atlas/internal/render"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winoptions "github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed wails.json
var applicationMetadata []byte

type workspaceAssets struct{ fs.FS }

func (a workspaceAssets) Open(name string) (fs.File, error) {
	if name == "render" || strings.HasPrefix(name, "render/") {
		return nil, fs.ErrNotExist
	}
	return a.FS.Open(name)
}

type dialogs struct {
	ctx           context.Context
	quit          atomic.Bool
	initialFolder string
}

func (d *dialogs) Exit() {
	d.quit.Store(true)
	runtime.Quit(d.ctx)
}

func (d *dialogs) ChooseDirectory() (string, error) {
	return runtime.OpenDirectoryDialog(d.ctx, runtime.OpenDialogOptions{Title: "Открыть папку базы", DefaultDirectory: d.initialFolder})
}

func (d *dialogs) ChooseImage() (string, error) {
	return runtime.OpenFileDialog(d.ctx, runtime.OpenDialogOptions{Title: "Вставить изображение",
		Filters: []runtime.FileFilter{{DisplayName: "Изображения", Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp"}}})
}

func (d *dialogs) ChooseFiles() ([]string, error) {
	return runtime.OpenMultipleFilesDialog(d.ctx, runtime.OpenDialogOptions{Title: "Вложить файлы"})
}

func (d *dialogs) ChooseRenderTool(kind string) (string, error) {
	name, pattern := "Java", "java.exe"
	switch kind {
	case "jar":
		name, pattern = "PlantUML JAR", "*.jar"
	case "graphviz":
		name, pattern = "Graphviz", "dot.exe"
	}
	return runtime.OpenFileDialog(d.ctx, runtime.OpenDialogOptions{Title: "Выбрать " + name,
		Filters: []runtime.FileFilter{{DisplayName: name, Pattern: pattern}}})
}

func (d *dialogs) SaveCopy() (string, error) {
	return runtime.SaveFileDialog(d.ctx, runtime.SaveDialogOptions{Title: "Сохранить копию",
		DefaultFilename: "Копия.md", Filters: []runtime.FileFilter{{DisplayName: "Markdown", Pattern: "*.md"}}})
}

func (d *dialogs) SaveDiagnostics() (string, error) {
	return runtime.SaveFileDialog(d.ctx, runtime.SaveDialogOptions{Title: "Сохранить отчёт диагностики",
		DefaultFilename: "Atlas-диагностика.json", Filters: []runtime.FileFilter{{DisplayName: "JSON", Pattern: "*.json"}}})
}

func (d *dialogs) SaveExportFile(format, defaultName string) (string, error) {
	title, pattern, name := "Сохранить автономный HTML", "*.html", "HTML"
	if format == "pdf" {
		title, pattern, name = "Сохранить PDF", "*.pdf", "PDF"
	}
	if defaultName == "" {
		defaultName = "note" + strings.TrimPrefix(pattern, "*")
	}
	return runtime.SaveFileDialog(d.ctx, runtime.SaveDialogOptions{Title: title, DefaultFilename: defaultName,
		Filters: []runtime.FileFilter{{DisplayName: name, Pattern: pattern}}})
}

func (d *dialogs) ChooseExportDirectory() (string, error) {
	return runtime.OpenDirectoryDialog(d.ctx, runtime.OpenDialogOptions{Title: "Выберите папку для сайта", DefaultDirectory: d.initialFolder})
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == editorwindow.Mode {
		bridge, err := editorwindow.ConnectChild()
		if err != nil {
			_, _ = os.Stderr.WriteString("editor window: " + err.Error() + "\n")
			os.Exit(1)
		}
		base, err := os.UserCacheDir()
		if err != nil {
			return
		}
		appAssets, err := fs.Sub(assets, "frontend/dist")
		if err != nil {
			return
		}
		info := bridge.Info()
		width, height := info.Width, info.Height
		if width < 480 {
			width = 960
		}
		if height < 360 {
			height = 760
		}
		facade := editorwindow.NewFacade(bridge)
		_, cancel := context.WithCancel(context.Background())
		defer cancel()
		err = wails.Run(&options.App{
			Title: "Атлас — " + info.Title, Width: width, Height: height, MinWidth: 480, MinHeight: 360,
			AssetServer: &assetserver.Options{Assets: workspaceAssets{appAssets}},
			Bind:        []interface{}{facade},
			Windows:     &winoptions.Options{WebviewUserDataPath: filepath.Join(base, "Atlas", "editor-windows", info.WindowID)},
			OnStartup: func(wailsContext context.Context) {
				editorwindow.SetPublisher(facade, func(topic string, payload any) {
					runtime.EventsEmit(wailsContext, topic, payload)
				})
				runtime.WindowSetPosition(wailsContext, info.X, info.Y)
				if info.Maximized {
					runtime.WindowMaximise(wailsContext)
				}
				if bridge.Closed() {
					runtime.Quit(wailsContext)
				}
			},
			OnBeforeClose: func(context.Context) bool {
				bridge.Close()
				return false
			},
			OnShutdown: func(context.Context) {
				bridge.Close()
				cancel()
			},
		})
		if err != nil {
			_, _ = os.Stderr.WriteString("editor window: " + err.Error() + "\n")
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == render.BrowserMode {
		worker, err := fs.Sub(assets, "frontend/dist/render")
		if err != nil || render.RunBrowserWorker(worker) != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == render.ExportWorkerMode {
		if err := render.RunExportWorker(); err != nil {
			_, _ = os.Stderr.WriteString("export worker: " + err.Error() + "\n")
			os.Exit(1)
		}
		return
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	initialFolder, _ := os.Getwd()
	picker := &dialogs{initialFolder: initialFolder}
	appAssets, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		return
	}
	sqliteVersion, probeErr := index.Probe(ctx, ":memory:")
	home := filepath.Join(base, "Atlas")
	facade := app.New(ctx, home, picker, probeErr == nil)
	var metadata struct {
		Info struct{ ProductVersion string }
	}
	_ = json.Unmarshal(applicationMetadata, &metadata)
	app.SetBuildVersions(facade, metadata.Info.ProductVersion, sqliteVersion)
	_ = wails.Run(&options.App{
		Title: "Атлас", Width: 1440, Height: 940, MinWidth: 720, MinHeight: 540,
		AssetServer: &assetserver.Options{Assets: workspaceAssets{appAssets}},
		Bind:        append([]interface{}{facade}, extraBindings()...),
		Windows:     &winoptions.Options{WebviewUserDataPath: filepath.Join(home, "webview")},
		// Keep external WebView drops enabled so the frontend can read DOM
		// File objects for attachments. The window-level dragover/drop guard
		// prevents the default navigation and Wails' path-based file drop is
		// intentionally left disabled.
		DragAndDrop: &options.DragAndDrop{DisableWebViewDrop: false, EnableFileDrop: false},
		OnStartup: func(wailsContext context.Context) {
			picker.ctx = wailsContext
			app.SetIndexPublisher(facade, func(event index.Event) {
				runtime.EventsEmit(wailsContext, event.Topic, event)
			})
			app.SetAnswerPublisher(facade, func(event assistant.Event) {
				runtime.EventsEmit(wailsContext, event.Topic, event)
			})
			app.SetAutoCommitPublisher(facade, func(event app.AutoCommitEvent) {
				runtime.EventsEmit(wailsContext, "git.autocommit", event)
			})
			app.SetAttachmentScanPublisher(facade, func(event app.AttachmentScanEvent) {
				runtime.EventsEmit(wailsContext, event.Topic, event)
			})
			app.SetHotkeyPublisher(facade, func(event app.CaptureHotkeyEvent) {
				runtime.WindowUnminimise(wailsContext)
				runtime.WindowShow(wailsContext)
				runtime.EventsEmit(wailsContext, "capture.hotkey", event)
			})
			app.SetEditorWindowPublisher(facade, func(event app.EditorWindowEvent) {
				runtime.EventsEmit(wailsContext, event.Topic, event)
			})
		},
		OnBeforeClose: func(wailsContext context.Context) bool {
			if picker.quit.Load() {
				return false
			}
			runtime.EventsEmit(wailsContext, "workspace.close")
			return true
		},
		OnShutdown: func(context.Context) {
			cancel()
			app.Shutdown(facade)
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "8a49d1e6-3102-4c64-aff9-7f6fb88ce317",
		},
	})
}
