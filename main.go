package main

import (
	"context"
	"embed"
	"os"
	"path/filepath"
	"sync/atomic"

	"atlas/internal/app"
	"atlas/internal/index"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winoptions "github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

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

func (d *dialogs) SaveCopy() (string, error) {
	return runtime.SaveFileDialog(d.ctx, runtime.SaveDialogOptions{Title: "Сохранить копию",
		DefaultFilename: "Копия.md", Filters: []runtime.FileFilter{{DisplayName: "Markdown", Pattern: "*.md"}}})
}

func main() {
	base, err := os.UserCacheDir()
	if err != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	initialFolder, _ := os.Getwd()
	picker := &dialogs{initialFolder: initialFolder}
	_, probeErr := index.Probe(ctx, ":memory:")
	home := filepath.Join(base, "Atlas")
	facade := app.New(ctx, home, picker, probeErr == nil)
	_ = wails.Run(&options.App{
		Title: "Атлас", Width: 1440, Height: 940, MinWidth: 720, MinHeight: 540,
		AssetServer: &assetserver.Options{Assets: assets},
		Bind:        []interface{}{facade},
		Windows:     &winoptions.Options{WebviewUserDataPath: filepath.Join(home, "webview")},
		DragAndDrop: &options.DragAndDrop{DisableWebViewDrop: true},
		OnStartup: func(wailsContext context.Context) {
			picker.ctx = wailsContext
			app.SetIndexPublisher(facade, func(event index.Event) {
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
