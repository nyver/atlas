package render

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

func BrowserVersion(engine string) (string, error) {
	version, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	if err != nil || version == "" {
		return "", ErrEngine
	}
	if engine == "mermaid" {
		return "12.4.1|" + version, nil
	}
	return version, nil
}

const (
	BrowserMode    = "--atlas-render-worker"
	workerHost     = "atlas-preview.invalid"
	workerPage     = "https://" + workerHost + "/index.html"
	maxMessage     = ((MaxPNG + 2) / 3 * 4) + 4096
	MaxPDF         = 25 << 20
	maxPDFEnvelope = 34 << 20
	workerCSP      = "default-src 'none'; script-src 'self'; worker-src 'self'; style-src 'unsafe-inline'; img-src blob:; " +
		"connect-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'"
)

type browserRequest struct {
	ID     string  `json:"id"`
	Engine string  `json:"engine"`
	Source string  `json:"source"`
	Theme  string  `json:"theme"`
	Scale  float64 `json:"scale"`
}

type browserReply struct {
	ID    string `json:"id"`
	Code  string `json:"code"`
	Line  int    `json:"line"`
	PNG   string `json:"png"`
	Pages int    `json:"pages,omitempty"`
}

func Browser(ctx context.Context, engine, source, theme string, scale float64) (Picture, error) {
	if (engine != "svg" && engine != "mermaid") || scale < 0.5 || scale > 3 || len(source) == 0 {
		return Picture{}, ErrSyntax
	}
	if len(source) > 5<<20 || (engine == "mermaid" && len(source) > MaxSource) {
		return Picture{}, ErrLimit
	}
	reply, err := callBrowser(ctx, browserRequest{"atlas-preview", engine, source, theme, scale})
	if err != nil {
		return Picture{}, err
	}
	return decodeBrowserReply(reply, source)
}

type pdfRequestPayload struct {
	Data string `json:"data"`
	Page int    `json:"page"`
}

func buildPDFPayload(data []byte, page int) ([]byte, error) {
	if page < 1 {
		return nil, ErrPage
	}
	if len(data) == 0 {
		return nil, ErrFormat
	}
	if len(data) > MaxPDF {
		return nil, ErrLimit
	}
	payload, err := json.Marshal(pdfRequestPayload{Data: base64.StdEncoding.EncodeToString(data), Page: page})
	if err != nil || len(payload) > maxPDFEnvelope {
		return nil, ErrLimit
	}
	return payload, nil
}

// PDFPage renders exactly one page of a local PDF in the isolated browser
// worker. Bytes never pass through the main WebView and no path is sent.
func PDFPage(ctx context.Context, data []byte, page int) (Picture, int, error) {
	payload, err := buildPDFPayload(data, page)
	if err != nil {
		return Picture{}, 0, err
	}
	reply, err := callBrowser(ctx, browserRequest{"atlas-pdf", "pdf", string(payload), "default", 1})
	if err != nil {
		return Picture{}, 0, err
	}
	return decodePDFReply(reply)
}

func decodePDFReply(reply browserReply) (Picture, int, error) {
	pages := reply.Pages
	switch reply.Code {
	case "password":
		return Picture{}, pages, ErrPassword
	case "format":
		return Picture{}, pages, ErrFormat
	case "page":
		if pages < 1 {
			pages = 0
		}
		return Picture{}, pages, ErrPage
	case "limit":
		return Picture{}, pages, ErrLimit
	case "":
		if len(reply.PNG) > base64.StdEncoding.EncodedLen(MaxPNG) {
			return Picture{}, pages, ErrLimit
		}
		raw, err := base64.StdEncoding.Strict().DecodeString(reply.PNG)
		if err != nil {
			return Picture{}, pages, ErrEngine
		}
		picture, err := checkedPNG(raw)
		if err != nil {
			return Picture{}, pages, err
		}
		if pages < 1 {
			pages = 1
		}
		return picture, pages, nil
	default:
		return Picture{}, pages, ErrEngine
	}
}

func decodeBrowserReply(reply browserReply, source string) (Picture, error) {
	switch reply.Code {
	case "syntax":
		line := reply.Line
		if line < 0 || line > strings.Count(source, "\n")+1 {
			line = 0
		}
		return Picture{}, Diagnostic{ErrSyntax, line}
	case "svg":
		return Picture{}, ErrSVG
	case "limit":
		return Picture{}, ErrLimit
	case "":
		if len(reply.PNG) > base64.StdEncoding.EncodedLen(MaxPNG) {
			return Picture{}, ErrLimit
		}
		raw, err := base64.StdEncoding.Strict().DecodeString(reply.PNG)
		if err != nil {
			return Picture{}, ErrEngine
		}
		return checkedPNG(raw)
	default:
		return Picture{}, ErrEngine
	}
}

func callBrowser(ctx context.Context, req browserRequest) (browserReply, error) {
	exe, err := os.Executable()
	if err != nil {
		return browserReply{}, err
	}
	return callBrowserFrom(ctx, exe, req)
}

func callBrowserFrom(ctx context.Context, exe string, req browserRequest) (browserReply, error) {
	var result browserReply
	dir, err := os.MkdirTemp("", "atlas-render-")
	if err != nil {
		return result, err
	}
	defer removeRunDir(dir)
	input, err := json.Marshal(req)
	if err != nil {
		return result, err
	}
	child, err := runChild(ctx, exe, dir, []string{BrowserMode}, nil, input, maxMessage, 64<<10)
	if err != nil {
		return result, err
	}
	if child.exitCode != 0 || json.Unmarshal(child.stdout, &result) != nil || result.ID != req.ID {
		return browserReply{}, ErrEngine
	}
	return result, nil
}

type windowMessage struct {
	window  uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x, y    int32
	private uint32
}

var user32 = windows.NewLazySystemDLL("user32.dll")

// RunBrowserWorker runs on the separate process's main STA thread. It handles a
// single request and returns once its response is written to the inherited pipe.
func RunBrowserWorker(assets fs.FS) error {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, maxPDFEnvelope+1))
	var request browserRequest
	if err != nil || len(raw) > maxPDFEnvelope || json.Unmarshal(raw, &request) != nil || request.ID == "" {
		return ErrEngine
	}
	base, err := os.Getwd()
	if err != nil {
		return err
	}
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, winErr := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0x00CF0000,
		0, 0, 800, 600, 0, 0, 0, 0)
	if hwnd == 0 {
		return winErr
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	quit := user32.NewProc("PostQuitMessage")
	view := edge.NewChromium()
	view.DataPath = filepath.Join(base, "profile")
	view.SetErrorCallback(func(error) {})
	view.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	view.AdditionalBrowserArgs = []string{"--disable-background-networking", "--no-proxy-server"}
	var output string
	started := false
	view.ProcessFailedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2ProcessFailedEventArgs) { quit.Call(1) }
	view.MessageCallback = func(message string, sender *edge.ICoreWebView2, args *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		origin, err := args.GetSource()
		if err != nil || origin != workerPage || len(message) > maxMessage {
			quit.Call(1)
			return
		}
		if !started && message == "ready" {
			started = true
			if sender.PostWebMessageAsString(string(raw)) != nil {
				quit.Call(1)
			}
			return
		}
		if started {
			output = message
		}
		quit.Call(0)
	}
	view.WebResourceRequestedCallback = func(req *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
		address, err := req.GetUri()
		method, methodErr := req.GetMethod()
		var data []byte
		status, reason, mime := 403, "Forbidden", "text/plain"
		if err == nil && methodErr == nil && method == "GET" {
			if name, contentType := workerAsset(address); name != "" {
				if value, readErr := fs.ReadFile(assets, name); readErr == nil {
					data, status, reason, mime = value, 200, "OK", contentType
				}
			}
		}
		headers := "Content-Type: " + mime + "\r\nCache-Control: no-store\r\nX-Content-Type-Options: nosniff\r\nContent-Security-Policy: " + workerCSP
		response, err := view.Environment().CreateWebResourceResponse(nil, status, reason, headers)
		if err != nil {
			// Fail closed. The callback must not let an unhandled request proceed.
			os.Exit(1)
		}
		defer response.Release()
		if response.PutByteContent(data) != nil || args.PutResponse(response) != nil {
			os.Exit(1)
		}
	}
	if !view.Embed(hwnd) {
		return ErrEngine
	}
	settings, err := view.GetSettings()
	if err != nil {
		return err
	}
	if err := errors.Join(settings.PutAreHostObjectsAllowed(false), settings.PutAreDevToolsEnabled(false),
		settings.PutAreDefaultScriptDialogsEnabled(false), settings.PutIsBuiltInErrorPageEnabled(false)); err != nil {
		return err
	}
	web, err := view.GetController().GetCoreWebView2()
	if err != nil {
		return err
	}
	if err := protectNavigation(web); err != nil {
		return err
	}
	if err := web.AddWebResourceRequestedFilter("*", edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL); err != nil {
		return err
	}
	view.Navigate(workerPage)
	var message windowMessage
	get, translate, dispatch := user32.NewProc("GetMessageW"), user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
	for {
		r, _, _ := get.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		translate.Call(uintptr(unsafe.Pointer(&message)))
		dispatch.Call(uintptr(unsafe.Pointer(&message)))
	}
	if output == "" {
		return ErrEngine
	}
	_, err = io.WriteString(os.Stdout, output)
	return err
}

func workerAsset(address string) (string, string) {
	u, err := url.Parse(address)
	if err != nil || u.Host != workerHost || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.RawPath != "" {
		return "", ""
	}
	if u.Path == "/index.html" {
		return "index.html", "text/html; charset=utf-8"
	}
	if strings.HasPrefix(u.Path, "/assets/") && path.Dir(u.Path) == "/assets" &&
		(path.Ext(u.Path) == ".js" || path.Ext(u.Path) == ".mjs") {
		return strings.TrimPrefix(u.Path, "/"), "application/javascript"
	}
	return "", ""
}

type webEventHandler struct{ table *[4]uintptr }

func newWebEvent(invoke func(uintptr, uintptr, unsafe.Pointer) uintptr) webEventHandler {
	return webEventHandler{&[4]uintptr{
		syscall.NewCallback(func(_, _, _ uintptr) uintptr { return 0x80004002 }),
		syscall.NewCallback(func(_ uintptr) uintptr { return 1 }),
		syscall.NewCallback(func(_ uintptr) uintptr { return 1 }),
		syscall.NewCallback(invoke),
	}}
}

// These interface slots are from the fixed ICoreWebView2 ABI. The Go wrapper
// exposes resource interception but lacks these three event registrations.
var (
	navigationEvent = newWebEvent(func(_, _ uintptr, args unsafe.Pointer) uintptr {
		table := *(**[9]uintptr)(args)
		var uri *uint16
		code, _, _ := syscall.SyscallN(table[3], uintptr(args), uintptr(unsafe.Pointer(&uri)))
		if uri != nil {
			defer windows.CoTaskMemFree(unsafe.Pointer(uri))
		}
		if int32(code) < 0 || uri == nil {
			code, _, _ := syscall.SyscallN(table[8], uintptr(args), 1)
			return code
		}
		allowed := windows.UTF16PtrToString(uri)
		if allowed != workerPage && allowed != exportWorkerPage {
			code, _, _ := syscall.SyscallN(table[8], uintptr(args), 1)
			return code
		}
		return 0
	})
	frameEvent = newWebEvent(func(_, _ uintptr, args unsafe.Pointer) uintptr {
		table := *(**[9]uintptr)(args)
		code, _, _ := syscall.SyscallN(table[8], uintptr(args), 1)
		return code
	})
	windowEvent = newWebEvent(func(_, _ uintptr, args unsafe.Pointer) uintptr {
		table := *(**[8]uintptr)(args)
		code, _, _ := syscall.SyscallN(table[6], uintptr(args), 1)
		return code
	})
)

func protectNavigation(web *edge.ICoreWebView2) error {
	vtable := *(**[45]uintptr)(unsafe.Pointer(web))
	for _, event := range []struct {
		slot    int
		handler *webEventHandler
	}{{7, &navigationEvent}, {17, &frameEvent}, {44, &windowEvent}} {
		var token int64
		code, _, _ := syscall.SyscallN(vtable[event.slot], uintptr(unsafe.Pointer(web)), uintptr(unsafe.Pointer(event.handler)), uintptr(unsafe.Pointer(&token)))
		if int32(code) < 0 {
			return ErrEngine
		}
	}
	return nil
}
