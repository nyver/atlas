package platform

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PROC_THREAD_ATTRIBUTE_JOB_LIST attaches the child before its first instruction.
var ErrProcessLimit = errors.New("process output limit exceeded")

const jobListAttribute = 0x0002000D

type ProcessOutput struct {
	Stdout, Stderr []byte
	ExitCode       uint32
}

func RunProcess(ctx context.Context, exe, dir string, args, extraEnv []string, input []byte, stdoutLimit, stderrLimit int64) (ProcessOutput, error) {
	var output ProcessOutput
	if err := ctx.Err(); err != nil {
		return output, err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return output, err
	}
	defer windows.CloseHandle(job)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return output, err
	}
	var parent [3]*os.File
	var child [3]*os.File
	for i := range parent {
		r, w, err := os.Pipe()
		if err != nil {
			return output, err
		}
		defer r.Close()
		defer w.Close()
		parent[i], child[i] = r, w
		if i == 0 {
			parent[i], child[i] = w, r
		}
	}
	process, err := startChild(job, child, exe, dir, args, extraEnv)
	if err != nil {
		return output, err
	}
	defer windows.CloseHandle(process)
	for _, pipe := range child {
		_ = pipe.Close()
	}
	stopDone := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = windows.TerminateJobObject(job, 1)
		close(stopDone)
	})
	defer func() {
		if !stop() {
			<-stopDone
		}
	}()

	written := make(chan error, 1)
	go func() {
		_, err := parent[0].Write(input)
		written <- errors.Join(err, parent[0].Close())
	}()
	type readResult struct {
		data []byte
		err  error
	}
	read := func(pipe *os.File, limit int64) <-chan readResult {
		result := make(chan readResult, 1)
		go func() {
			data, err := io.ReadAll(io.LimitReader(pipe, limit+1))
			if int64(len(data)) > limit {
				err = ErrProcessLimit
				_ = windows.TerminateJobObject(job, 1)
			}
			result <- readResult{data, err}
		}()
		return result
	}
	stdout, stderr := read(parent[1], stdoutLimit), read(parent[2], stderrLimit)
	_, waitErr := windows.WaitForSingleObject(process, windows.INFINITE)
	// Close inherited pipes even when a descendant outlives the immediate child.
	_ = windows.TerminateJobObject(job, 1)
	out, diagnostic, inputErr := <-stdout, <-stderr, <-written
	waitForJob(job)
	if err := ctx.Err(); err != nil {
		return output, err
	}
	if err := errors.Join(waitErr, out.err, diagnostic.err); err != nil {
		return output, err
	}
	if err := windows.GetExitCodeProcess(process, &output.ExitCode); err != nil {
		return output, err
	}
	if inputErr != nil && output.ExitCode == 0 {
		return output, inputErr
	}
	output.Stdout, output.Stderr = out.data, diagnostic.data
	return output, nil
}

func waitForJob(job windows.Handle) {
	// JOB_OBJECT_BASIC_ACCOUNTING_INFORMATION from Win32.
	var accounting struct {
		totalUser, totalKernel, periodUser, periodKernel int64
		pageFaults, total, active, terminated            uint32
	}
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation,
			uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
		if err != nil || accounting.active == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func startChild(job windows.Handle, child [3]*os.File, exe, dir string, args, extraEnv []string) (windows.Handle, error) {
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
	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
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
	variables := append([]string{"SystemRoot=" + winDir, "WINDIR=" + winDir}, extraEnv...)
	for _, key := range []string{"TEMP=", "TMP="} {
		if !slices.ContainsFunc(extraEnv, func(value string) bool { return strings.HasPrefix(strings.ToUpper(value), key) }) {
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
	const flags = windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW
	if err := windows.CreateProcess(path, command, nil, nil, true, flags, &env[0], current, &info.StartupInfo, &pi); err != nil {
		return 0, err
	}
	_ = windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}
