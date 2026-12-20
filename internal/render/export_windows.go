//go:build windows

package render

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/google/uuid"
	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

const (
	ExportWorkerMode = "--atlas-export-worker"
	MaxExportHTML    = 64 << 20
	MaxExportPDF     = 64 << 20
	exportWorkerHost = "atlas-export.invalid"
	exportWorkerPage = "https://" + exportWorkerHost + "/index.html"
	maxExportRequest = MaxExportHTML + 1<<20
	maxExportReply   = (MaxExportPDF+2)/3*4 + 64<<10
)

var (
	exportMetaCSPPattern = regexp.MustCompile(`(?is)<meta\b[^>]*http-equiv=["']Content-Security-Policy["'][^>]*>`)
	exportInjectedHash   = func() string {
		sum := sha256.Sum256([]byte(exportInjectedScript))
		return base64.StdEncoding.EncodeToString(sum[:])
	}()
	exportWorkerCSP = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src 'none'; script-src 'sha256-" +
		exportInjectedHash + "'; connect-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'"
)

var ErrExportPrint = errors.New("system print dialog unavailable")

type exportWorkerRequest struct {
	ID   string `json:"id"`
	Mode string `json:"mode"` // pdf or print
	HTML string `json:"html"`
}

type exportWorkerReply struct {
	ID         string `json:"id"`
	Code       string `json:"code"` // "", engine, limit, unavailable
	PDF        string `json:"pdf,omitempty"`
	PrintState string `json:"printState,omitempty"`
}

// ExportPDF converts the isolated print HTML to PDF bytes in a separate
// offscreen WebView2 process. No path is passed and the page has no network or
// Wails access.
func ExportPDF(ctx context.Context, html []byte) ([]byte, error) {
	if len(html) == 0 || len(html) > MaxExportHTML {
		return nil, ErrLimit
	}
	callCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	reply, err := callExportWorker(callCtx, "pdf", html)
	if err != nil {
		return nil, err
	}
	if reply.Code != "" {
		return nil, ErrEngine
	}
	if len(reply.PDF) > base64.StdEncoding.EncodedLen(MaxExportPDF) {
		return nil, ErrLimit
	}
	data, err := base64.StdEncoding.Strict().DecodeString(reply.PDF)
	if err != nil || len(data) < 5 || string(data[:5]) != "%PDF-" || len(data) > MaxExportPDF {
		return nil, ErrEngine
	}
	return data, nil
}

// ShowPrintDialog hands the print HTML to an isolated WebView2 window and asks
// the system print dialog to open. The result is only a hand-off confirmation;
// it never claims that physical printing succeeded.
func ShowPrintDialog(ctx context.Context, html []byte) (string, error) {
	if len(html) == 0 || len(html) > MaxExportHTML {
		return "", ErrLimit
	}
	reply, err := callExportWorker(ctx, "print", html)
	if err != nil {
		return "", err
	}
	if reply.Code != "" || reply.PrintState == "" {
		return "", ErrExportPrint
	}
	return reply.PrintState, nil
}

func callExportWorker(ctx context.Context, mode string, html []byte) (exportWorkerReply, error) {
	exe, err := os.Executable()
	if err != nil {
		return exportWorkerReply{}, err
	}
	return callExportWorkerFrom(ctx, exe, mode, html)
}

func callExportWorkerFrom(ctx context.Context, exe, mode string, html []byte) (exportWorkerReply, error) {
	dir, err := os.MkdirTemp("", "atlas-export-")
	if err != nil {
		return exportWorkerReply{}, err
	}
	defer removeRunDir(dir)
	request := exportWorkerRequest{ID: uuid.NewString(), Mode: mode, HTML: string(html)}
	input, err := json.Marshal(request)
	if err != nil {
		return exportWorkerReply{}, err
	}
	if len(input) > maxExportRequest {
		return exportWorkerReply{}, ErrLimit
	}
	child, err := runChild(ctx, exe, dir, []string{ExportWorkerMode}, nil, input, maxExportReply, 64<<10)
	if err != nil {
		return exportWorkerReply{}, err
	}
	var reply exportWorkerReply
	if child.exitCode != 0 || json.Unmarshal(child.stdout, &reply) != nil || reply.ID != request.ID {
		detail := strings.TrimSpace(string(child.stderr))
		if len(detail) > 4096 {
			detail = detail[:4096]
		}
		if detail != "" {
			return exportWorkerReply{}, fmt.Errorf("%w: exit=%d stderr=%s", ErrEngine, child.exitCode, detail)
		}
		return exportWorkerReply{}, ErrEngine
	}
	return reply, nil
}

// Raw COM helpers avoid importing the generated go-webview2/pkg/webview2
// package, whose init registers hundreds of callbacks and is incompatible with
// the current Go runtime. The few interfaces needed here are queried by IID and
// called by their documented vtable slots.
type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

func comGUIDFromString(value string) *comGUID {
	cleaned := strings.NewReplacer("{", "", "}", "", "-", "").Replace(value)
	raw, err := hex.DecodeString(cleaned)
	if err != nil || len(raw) != 16 {
		return nil
	}
	guid := &comGUID{
		Data1: binary.BigEndian.Uint32(raw[0:4]),
		Data2: binary.BigEndian.Uint16(raw[4:6]),
		Data3: binary.BigEndian.Uint16(raw[6:8]),
	}
	copy(guid.Data4[:], raw[8:])
	return guid
}

// injectExportReadyScript adds Atlas' own bounded readiness script to the
// in-memory worker document only. The prepared HTML bytes stored in the export
// plan are never modified, and the worker CSP allows exactly this script hash.
func injectExportReadyScript(html []byte) []byte {
	tag := []byte("<script>" + exportInjectedScript + "</script>")
	lower := bytes.ToLower(html)
	if index := bytes.LastIndex(lower, []byte("</body>")); index >= 0 {
		out := make([]byte, 0, len(html)+len(tag))
		out = append(out, html[:index]...)
		out = append(out, tag...)
		out = append(out, html[index:]...)
		return out
	}
	return append(append([]byte{}, html...), tag...)
}

func comVtable(this unsafe.Pointer) unsafe.Pointer {
	return *(*unsafe.Pointer)(this)
}

func comMethod(this unsafe.Pointer, slot int) uintptr {
	vtable := comVtable(this)
	return *(*uintptr)(unsafe.Add(vtable, uintptr(slot)*unsafe.Sizeof(uintptr(0))))
}

func comQueryInterface(this unsafe.Pointer, iid *comGUID) (unsafe.Pointer, error) {
	var result unsafe.Pointer
	hr, _, _ := syscall.SyscallN(comMethod(this, 0), uintptr(this), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&result)))
	if int32(hr) < 0 || result == nil {
		return nil, ErrEngine
	}
	return result, nil
}

func comCall(this unsafe.Pointer, slot int, args ...uintptr) uintptr {
	callArgs := make([]uintptr, 0, len(args)+1)
	callArgs = append(callArgs, uintptr(this))
	callArgs = append(callArgs, args...)
	r1, _, _ := syscall.SyscallN(comMethod(this, slot), callArgs...)
	return r1
}

const (
	iidWebView2_7   = "{79c24d83-09a3-45ae-9418-487f32a58740}"
	iidWebView2_16  = "{0EB34DC9-9F91-41E1-8639-95CD5943906B}"
	iidEnvironment6 = "{e59ee362-acbd-4857-9a8e-d3644d9459a9}"

	vtblSlotPrintToPdf  = 80
	vtblSlotShowPrintUI = 114

	vtblSlotCreatePrintSettings     = 14
	vtblSlotPutPrintBackgrounds     = 20
	vtblSlotPutPrintHeaderAndFooter = 24

	vtblSlotHandlerQueryInterface = 0
	vtblSlotHandlerAddRef         = 1
	vtblSlotHandlerRelease        = 2
	vtblSlotHandlerInvoke         = 3

	htmlGuidQueryInterface = 0
)

var (
	printHandlerVtable = [4]uintptr{
		syscall.NewCallback(printHandlerQueryInterface),
		syscall.NewCallback(printHandlerAddRef),
		syscall.NewCallback(printHandlerRelease),
		syscall.NewCallback(printHandlerInvoke),
	}
)

type printHandler struct {
	vtbl   *[4]uintptr
	done   bool
	ok     bool
	failed bool
}

var currentPrintHandler *printHandler

func printHandlerQueryInterface(this, _, _ uintptr) uintptr { return 0 }
func printHandlerAddRef(this uintptr) uintptr               { return 1 }
func printHandlerRelease(this uintptr) uintptr              { return 1 }
func printHandlerInvoke(this, errorCode, result uintptr) uintptr {
	handler := currentPrintHandler
	if handler == nil {
		return 0
	}
	handler.done = true
	handler.ok = int32(errorCode) >= 0 && result != 0
	if !handler.ok {
		handler.failed = true
	}
	return 0
}

const exportInjectedScript = `(function () {
  function report(message) {
    try {
      var channel = window.chrome && window.chrome.webview;
      if (channel) channel.postMessage(JSON.stringify(message));
    } catch (error) {}
  }
  function ready() {
    var images = Array.prototype.slice.call(document.images || []);
    var waits = images.map(function (image) {
      if (image.complete) {
        if (typeof image.decode === "function") return image.decode().catch(function () {});
        return Promise.resolve();
      }
      return new Promise(function (resolve) {
        image.addEventListener("load", resolve, { once: true });
        image.addEventListener("error", resolve, { once: true });
      });
    });
    Promise.all(waits).then(function () {
      return document.fonts && document.fonts.ready ? document.fonts.ready : null;
    }).then(function () { report({ id: "ready" }); }, function () { report({ id: "ready" }); });
  }
  if (document.readyState === "complete") ready();
  else window.addEventListener("load", ready, { once: true });
})();`

// RunExportWorker runs on the separate process's main STA thread. It serves
// exactly one in-memory HTML document over a synthetic HTTPS origin, rejects
// every other request, waits for images and fonts, then produces a PDF or
// opens the system print dialog for a single request.
func RunExportWorker() error {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, maxExportRequest+1))
	var request exportWorkerRequest
	if err != nil || len(raw) > maxExportRequest || json.Unmarshal(raw, &request) != nil || request.ID == "" ||
		(request.Mode != "pdf" && request.Mode != "print") || len(request.HTML) == 0 || len(request.HTML) > MaxExportHTML {
		return ErrEngine
	}
	htmlBytes := injectExportReadyScript(exportMetaCSPPattern.ReplaceAll([]byte(request.HTML), nil))
	base, err := os.Getwd()
	if err != nil {
		return err
	}
	class, _ := windows.UTF16PtrFromString("STATIC")
	title, _ := windows.UTF16PtrFromString("Печать — Atlas")
	style := uintptr(0x00CF0000)
	if request.Mode == "print" {
		style = 0x10CF0000
	}
	hwnd, _, winErr := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), style,
		0, 0, 1100, 800, 0, 0, 0, 0)
	if hwnd == 0 {
		return winErr
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	view := edge.NewChromium()
	view.DataPath = filepath.Join(base, "profile")
	view.SetErrorCallback(func(error) {})
	view.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	view.AdditionalBrowserArgs = []string{"--disable-background-networking", "--no-proxy-server"}
	ready := make(chan struct{}, 1)
	engineFailed := make(chan error, 1)
	view.ProcessFailedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2ProcessFailedEventArgs) {
		select {
		case engineFailed <- fmt.Errorf("%w: process failed", ErrEngine):
		default:
		}
	}
	view.MessageCallback = func(message string, sender *edge.ICoreWebView2, args *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		origin, err := args.GetSource()
		if err != nil || origin != exportWorkerPage || len(message) > maxMessage {
			select {
			case engineFailed <- fmt.Errorf("%w: message rejected origin=%q len=%d err=%v", ErrEngine, origin, len(message), err):
			default:
			}
			return
		}
		var payload struct {
			ID string `json:"id"`
		}
		if json.Unmarshal([]byte(message), &payload) == nil && payload.ID == "ready" {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	}
	view.WebResourceRequestedCallback = func(req *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
		address, err := req.GetUri()
		method, methodErr := req.GetMethod()
		var data []byte
		status, reason, mime := 403, "Forbidden", "text/plain"
		if err == nil && methodErr == nil && method == "GET" && address == exportWorkerPage {
			data, status, reason, mime = htmlBytes, 200, "OK", "text/html; charset=utf-8"
		}
		headers := "Content-Type: " + mime + "\r\nCache-Control: no-store\r\nX-Content-Type-Options: nosniff\r\nContent-Security-Policy: " + exportWorkerCSP
		response, err := view.Environment().CreateWebResourceResponse(nil, status, reason, headers)
		if err != nil {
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
	controller := view.GetController()
	if controller == nil {
		return ErrEngine
	}
	edgeWeb, err := controller.GetCoreWebView2()
	if err != nil {
		return err
	}
	if err := protectNavigation(edgeWeb); err != nil {
		return fmt.Errorf("protect navigation: %w", err)
	}
	if err := edgeWeb.AddWebResourceRequestedFilter("*", edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL); err != nil {
		return fmt.Errorf("filter: %w", err)
	}
	view.Navigate(exportWorkerPage)

	webThis := unsafe.Pointer(edgeWeb)
	web7, err := comQueryInterface(webThis, comGUIDFromString(iidWebView2_7))
	if err != nil {
		return fmt.Errorf("query web7: %w", err)
	}
	web16, err := comQueryInterface(webThis, comGUIDFromString(iidWebView2_16))
	if err != nil {
		return fmt.Errorf("query web16: %w", err)
	}
	env6, err := comQueryInterface(unsafe.Pointer(view.Environment()), comGUIDFromString(iidEnvironment6))
	if err != nil {
		return fmt.Errorf("query env6: %w", err)
	}
	var printSettings unsafe.Pointer
	hr := comCall(env6, vtblSlotCreatePrintSettings, uintptr(unsafe.Pointer(&printSettings)))
	if int32(hr) < 0 || printSettings == nil {
		return fmt.Errorf("%w: create print settings hr=%x", ErrEngine, hr)
	}
	comCall(printSettings, vtblSlotPutPrintBackgrounds, uintptr(1))
	comCall(printSettings, vtblSlotPutPrintHeaderAndFooter, 0)

	var result exportWorkerReply
	result.ID = request.ID
	var pdfPath string
	var handler *printHandler
	started := false
	finished := false
	startExport := func() error {
		if started {
			return nil
		}
		started = true
		if request.Mode == "print" {
			hr := comCall(web16, vtblSlotShowPrintUI, 1) // SYSTEM dialog
			if int32(hr) < 0 {
				return ErrExportPrint
			}
			result.PrintState = "dialog_opened"
			finished = true
			return nil
		}
		pdfPath = filepath.Join(base, "document.pdf")
		pathPtr, err := windows.UTF16PtrFromString(pdfPath)
		if err != nil {
			return ErrEngine
		}
		handler = &printHandler{vtbl: &printHandlerVtable}
		currentPrintHandler = handler
		hr := comCall(web7, vtblSlotPrintToPdf, uintptr(unsafe.Pointer(pathPtr)), uintptr(unsafe.Pointer(printSettings)), uintptr(unsafe.Pointer(handler)))
		if int32(hr) < 0 {
			return ErrEngine
		}
		return nil
	}
	deadline := time.Now().Add(90 * time.Second)
	type message struct {
		window  uintptr
		message uint32
		wParam  uintptr
		lParam  uintptr
		time    uint32
		x, y    int32
		private uint32
	}
	var msg message
	peek := user32.NewProc("PeekMessageW")
	translate, dispatch := user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
	var engineError error
	for !finished {
		if time.Now().After(deadline) {
			engineError = ErrTimeout
			break
		}
		for {
			r, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
			if r == 0 {
				break
			}
			if msg.message == 0x0012 {
				finished = true
				break
			}
			translate.Call(uintptr(unsafe.Pointer(&msg)))
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
		if finished {
			break
		}
		if handler != nil && handler.done {
			if !handler.ok {
				engineError = fmt.Errorf("%w: print handler failed", ErrEngine)
				break
			}
			data, readErr := os.ReadFile(pdfPath)
			if readErr != nil || len(data) < 5 || string(data[:5]) != "%PDF-" || len(data) > MaxExportPDF {
				engineError = fmt.Errorf("%w: pdf read/format err=%v len=%d", ErrEngine, readErr, len(data))
				break
			}
			result.PDF = base64.StdEncoding.EncodeToString(data)
			finished = true
			break
		}
		select {
		case failed := <-engineFailed:
			engineError = failed
		case <-ready:
			if err := startExport(); err != nil {
				engineError = fmt.Errorf("%w: start export: %v", err, err)
			}
		default:
			time.Sleep(5 * time.Millisecond)
		}
		if engineError != nil {
			break
		}
	}
	if engineError != nil {
		if errors.Is(engineError, ErrTimeout) {
			return ErrTimeout
		}
		if errors.Is(engineError, ErrExportPrint) {
			result.Code = "unavailable"
		} else {
			result.Code = "engine"
		}
	}
	if pdfPath != "" {
		_ = os.Remove(pdfPath)
	}
	reply, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if len(reply) > maxExportReply {
		return ErrLimit
	}
	_, err = os.Stdout.Write(reply)
	return err
}
