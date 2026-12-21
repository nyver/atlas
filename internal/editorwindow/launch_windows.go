//go:build windows

package editorwindow

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// PROC_THREAD_ATTRIBUTE_JOB_LIST attaches the child before its first instruction.
	jobListAttribute = 0x0002000D
	// stopGrace lets a cooperative child exit and publish its final state
	// before the process is terminated.
	stopGrace = 2 * time.Second
	// handshakeTimeout bounds the parent wait for the child ready frame.
	handshakeTimeout = 30 * time.Second
)

type Process struct {
	windowID string
	token    string
	input    *os.File
	output   *os.File

	job     windows.Handle
	process windows.Handle

	queue  chan Message
	stopCh chan struct{}
	done   chan struct{}
	frames chan frameResult

	mu       sync.Mutex
	stopped  bool
	readErr  error
	writeErr error
	evidence []byte

	stderrMu  sync.Mutex
	stderrEnd []byte

	wg         sync.WaitGroup
	stopOnce   sync.Once
	processErr atomic.Value
}

type frameResult struct {
	message Message
	err     error
}

// Start launches the child editor window without a shell, with the fixed mode
// argument and inherited bounded pipes. It performs the hello/ready handshake
// and verifies that the child is bound to the expected window and token.
func Start(ctx context.Context, executable string, hello Hello) (*Process, error) {
	if !validHello(hello) {
		return nil, ErrBadProtocol
	}
	exe, err := verifyExecutable(executable)
	if err != nil {
		return nil, err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}
	var parent, child [3]*os.File
	closePipes := func() {
		for i := range parent {
			if parent[i] != nil {
				_ = parent[i].Close()
			}
			if child[i] != nil {
				_ = child[i].Close()
			}
		}
	}
	for i := range parent {
		r, w, err := os.Pipe()
		if err != nil {
			closePipes()
			_ = windows.CloseHandle(job)
			return nil, err
		}
		parent[i], child[i] = r, w
		if i == 0 {
			parent[i], child[i] = w, r
		}
	}
	process, err := startChildProcess(job, child, exe)
	if err != nil {
		closePipes()
		_ = windows.CloseHandle(job)
		return nil, err
	}
	for i := range child {
		_ = child[i].Close()
		child[i] = nil
	}
	p := &Process{
		windowID: hello.WindowID, token: hello.Token,
		input: parent[0], output: parent[1],
		job: job, process: process,
		queue: make(chan Message, MaxQueue), stopCh: make(chan struct{}), done: make(chan struct{}),
		frames: make(chan frameResult, 1),
	}
	parent[0], parent[1] = nil, nil
	stderrPipe := parent[2]
	parent[2] = nil

	p.wg.Add(4)
	go p.writeLoop()
	go p.readLoop()
	go p.stderrLoop(stderrPipe)
	go p.waitLoop()

	if err := p.Send(ctx, Message{Type: "hello", WindowID: hello.WindowID, Hello: &hello}); err != nil {
		p.Stop()
		return nil, err
	}
	readyCtx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	ready, err := p.Receive(readyCtx)
	if err != nil {
		p.Stop()
		return nil, err
	}
	if ready.Type != "ready" || ready.Ready == nil || ready.Ready.Token != hello.Token || ready.Ready.WindowID != hello.WindowID {
		p.Stop()
		return nil, ErrBadProtocol
	}
	return p, nil
}

func verifyExecutable(executable string) (string, error) {
	if strings.TrimSpace(executable) == "" || strings.ContainsRune(executable, 0) {
		return "", ErrBadProtocol
	}
	absolute, err := filepath.Abs(executable)
	if err != nil || !filepath.IsAbs(absolute) {
		return "", ErrBadProtocol
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", ErrBadProtocol
	}
	return absolute, nil
}

func startChildProcess(job windows.Handle, child [3]*os.File, exe string) (windows.Handle, error) {
	attr, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return 0, err
	}
	defer attr.Delete()
	var handles [3]windows.Handle
	for i, f := range child {
		handles[i] = windows.Handle(f.Fd())
		if err := windows.SetHandleInformation(handles[i], windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return 0, err
		}
	}
	if err := attr.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles[0]), unsafe.Sizeof(handles)); err != nil {
		return 0, err
	}
	if err := attr.Update(jobListAttribute, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return 0, err
	}
	path, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return 0, err
	}
	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{exe, Mode}))
	if err != nil {
		return 0, err
	}
	dir, err := filepath.Abs(filepath.Dir(exe))
	if err != nil {
		return 0, err
	}
	current, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	winDir, err := windows.GetWindowsDirectory()
	if err != nil {
		return 0, err
	}
	variables := []string{"SystemRoot=" + winDir, "WINDIR=" + winDir}
	for _, key := range []string{"TEMP", "TMP", "LOCALAPPDATA", "APPDATA", "USERPROFILE", "PATH"} {
		if value, ok := os.LookupEnv(key); ok && value != "" {
			variables = append(variables, key+"="+value)
		}
	}
	for _, key := range []string{"TEMP=", "TMP="} {
		if !slices.ContainsFunc(variables, func(value string) bool { return strings.HasPrefix(strings.ToUpper(value), key) }) {
			variables = append(variables, key+dir)
		}
	}
	slices.SortFunc(variables, func(a, b string) int { return strings.Compare(strings.ToUpper(a), strings.ToUpper(b)) })
	env := utf16.Encode([]rune(strings.Join(variables, "\x00") + "\x00\x00"))
	info := windows.StartupInfoEx{ProcThreadAttributeList: attr.List()}
	info.Cb = uint32(unsafe.Sizeof(info))
	info.Flags = windows.STARTF_USESTDHANDLES
	info.StdInput, info.StdOutput, info.StdErr = handles[0], handles[1], handles[2]
	var pi windows.ProcessInformation
	const flags = windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT
	if err := windows.CreateProcess(path, command, nil, nil, true, flags, &env[0], current, &info.StartupInfo, &pi); err != nil {
		return 0, err
	}
	_ = windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

func (p *Process) WindowID() string { return p.windowID }

func (p *Process) writeLoop() {
	defer p.wg.Done()
	for {
		select {
		case <-p.stopCh:
			return
		case message := <-p.queue:
			if err := WriteFrame(p.input, message); err != nil {
				p.mu.Lock()
				if p.writeErr == nil {
					p.writeErr = err
				}
				p.mu.Unlock()
				return
			}
		}
	}
}

func (p *Process) readLoop() {
	defer p.wg.Done()
	defer close(p.frames)
	for {
		message, err := ReadFrame(p.output)
		if err != nil {
			p.mu.Lock()
			p.readErr = err
			p.mu.Unlock()
			return
		}
		select {
		case p.frames <- frameResult{message: message}:
		case <-p.stopCh:
			return
		}
	}
}

func (p *Process) stderrLoop(pipe *os.File) {
	defer p.wg.Done()
	defer pipe.Close()
	buffer := make([]byte, 4096)
	var collected []byte
	for {
		n, err := pipe.Read(buffer)
		if n > 0 {
			collected = append(collected, buffer[:n]...)
			if len(collected) > 64<<10 {
				collected = collected[len(collected)-(64<<10):]
			}
		}
		if err != nil {
			p.stderrMu.Lock()
			p.stderrEnd = collected
			p.stderrMu.Unlock()
			return
		}
	}
}

func (p *Process) waitLoop() {
	defer p.wg.Done()
	_, err := windows.WaitForSingleObject(p.process, windows.INFINITE)
	if err != nil {
		p.processErr.Store(err)
	}
	close(p.done)
}

// Send queues a narrow message without blocking the caller when the bounded
// queue is full. The parent window binding is enforced before queuing.
func (p *Process) Send(ctx context.Context, message Message) error {
	if message.WindowID == "" {
		message.WindowID = p.windowID
	}
	if message.WindowID != p.windowID {
		return ErrForeignID
	}
	if message.Type != "hello" && message.Type != "close" {
		switch message.Type {
		case "change":
			if message.Change != nil {
				message.Change.WindowID = p.windowID
			}
		case "snapshot":
			if message.Snapshot != nil {
				message.Snapshot.WindowID = p.windowID
			}
		}
	}
	p.mu.Lock()
	stopped := p.stopped
	p.mu.Unlock()
	if stopped {
		return ErrClosed
	}
	select {
	case <-p.done:
		return ErrClosed
	case <-p.stopCh:
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	case p.queue <- message:
		return nil
	default:
		return ErrQueueFull
	}
}

// Receive returns the next frame from the child or a channel error. It is safe
// to cancel a wait through the context; the frame remains available for the
// next call.
func (p *Process) Receive(ctx context.Context) (Message, error) {
	for {
		p.mu.Lock()
		writeErr := p.writeErr
		p.mu.Unlock()
		if writeErr != nil {
			return Message{}, writeErr
		}
		select {
		case <-ctx.Done():
			return Message{}, ctx.Err()
		case <-p.stopCh:
			return Message{}, ErrClosed
		case result, ok := <-p.frames:
			if !ok {
				p.mu.Lock()
				readErr := p.readErr
				p.mu.Unlock()
				if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
					return Message{}, ErrClosed
				}
				if readErr != nil {
					return Message{}, readErr
				}
				return Message{}, ErrClosed
			}
			if result.err != nil {
				return Message{}, result.err
			}
			return result.message, nil
		}
	}
}

func (p *Process) Stderr() string {
	p.stderrMu.Lock()
	defer p.stderrMu.Unlock()
	return string(p.stderrEnd)
}

func (p *Process) Done() <-chan struct{} { return p.done }

// Stop closes the parent channel, waits briefly for a cooperative child exit,
// then terminates the process job and waits for all channel goroutines. It is
// safe to call more than once.
func (p *Process) Stop() {
	p.stopOnce.Do(func() {
		p.mu.Lock()
		p.stopped = true
		p.mu.Unlock()
		close(p.stopCh)
		_ = p.input.Close()
		var exited bool
		select {
		case <-p.done:
			exited = true
		case <-time.After(stopGrace):
		}
		if !exited {
			_ = windows.TerminateJobObject(p.job, 1)
			<-p.done
		}
		_ = windows.CloseHandle(p.job)
		_ = p.output.Close()
		p.wg.Wait()
		_ = windows.CloseHandle(p.process)
	})
}
