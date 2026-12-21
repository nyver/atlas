//go:build atlas_native_test && production

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"atlas/internal/testutil"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	winoptions "github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

type NativeAutoCommitAudit struct {
	ctx  context.Context
	root string
	done chan string
}

func (a *NativeAutoCommitAudit) StageOther() error {
	cmd := exec.CommandContext(a.ctx, "git.exe", "--literal-pathspecs", "-C", a.root, "add", "--", "Другая.md")
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("stage test file: %w: %s", err, output)
	}
	return nil
}

func (a *NativeAutoCommitAudit) Finish(failure string) {
	select {
	case a.done <- failure:
	default:
	}
}

func TestAutoCommitWebView(t *testing.T) {
	if _, err := exec.LookPath("git.exe"); err != nil {
		t.Skip("Git for Windows unavailable")
	}
	goruntime.LockOSThread()
	defer goruntime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()

	root, home := t.TempDir(), testutil.TempProfile(t)
	const note = "00 Проект.md"
	writeGitFixture(t, root, note, "# Проект\n")
	writeGitFixture(t, root, "Другая.md", "Другая заметка\n")
	testGit(t, root, "init", "--initial-branch=main")
	gitIdentity(t, root)
	testGit(t, root, "add", "--", note)
	testGit(t, root, "commit", "-m", "initial")
	oldHead := testGit(t, root, "rev-parse", "HEAD")
	frontend := filepath.Join("..", "..", "frontend", "dist")
	if _, err := os.Stat(filepath.Join(frontend, "index.html")); err != nil {
		t.Fatal("build the frontend before running the native Git test")
	}
	driver, err := os.ReadFile(filepath.Join("testdata", "auto-commit-native.js"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	a := New(ctx, home, &testDialogs{directory: root}, false)
	defer Shutdown(a)
	audit := &NativeAutoCommitAudit{ctx: ctx, root: root, done: make(chan string, 1)}
	var start sync.Once
	finished := make(chan error, 1)
	err = wails.Run(&options.App{
		Title: "Атлас · Проверка автокоммита", Width: 1400, Height: 920,
		AssetServer: &assetserver.Options{Assets: os.DirFS(frontend)},
		Bind:        []interface{}{a, audit},
		Windows:     &winoptions.Options{WebviewUserDataPath: filepath.Join(home, "webview")},
		OnStartup: func(wailsContext context.Context) {
			go func() {
				select {
				case failure := <-audit.done:
					if failure != "" {
						finished <- fmt.Errorf("native auto-commit scenario: %s", failure)
					} else {
						finished <- nil
					}
				case <-ctx.Done():
					finished <- ctx.Err()
				}
				runtime.Quit(wailsContext)
			}()
		},
		OnDomReady: func(wailsContext context.Context) {
			start.Do(func() { runtime.WindowExecJS(wailsContext, string(driver)) })
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	parent := testGit(t, root, "rev-parse", "HEAD^")
	message := testGit(t, root, "log", "-1", "--format=%s")
	paths := testGit(t, root, "show", "--format=", "--name-only", "-z", "HEAD")
	if parent != oldHead || message != "Авто "+note || paths != note+"\x00" {
		t.Fatalf("unexpected commit parent %s, message %q or paths %q", parent, message, paths)
	}
	state := testGit(t, root, "status", "--porcelain=v1", "-z")
	// testGit trims leading whitespace from the first porcelain record.
	if state != "M "+note+"\x00A  Другая.md\x00" {
		t.Fatalf("unexpected status %q", state)
	}
	if committed := testGit(t, root, "show", "HEAD:"+note); !strings.Contains(committed, "Первая правка") || strings.Contains(committed, "Вторая правка") {
		t.Fatal("unexpected committed content")
	}
	if disk, err := os.ReadFile(filepath.Join(root, note)); err != nil || !strings.Contains(string(disk), "Вторая правка") {
		t.Fatal("staged protection prevented the note from being saved")
	}
}
