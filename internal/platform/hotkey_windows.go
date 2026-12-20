package platform

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ErrHotkeyInvalid  = errors.New("invalid hotkey")
	ErrHotkeyConflict = errors.New("hotkey unavailable")
	ErrHotkeyClosed   = errors.New("hotkey handler closed")
)

const (
	modAlt      = 0x0001
	modControl  = 0x0002
	modShift    = 0x0004
	modWin      = 0x0008
	modNoRepeat = 0x4000

	wmHotkey      = 0x0312
	wmAppRequest  = 0x8001
	wmAppStop     = 0x8002
	pmNoRemove    = 0x0000
	hotkeySlotOne = 1
	hotkeySlotTwo = 2
)

type HotkeySpec struct {
	Modifiers uint32
	Key       uint32
	Text      string
}

func ParseHotkey(value string) (HotkeySpec, error) {
	parts := strings.Split(value, "+")
	if len(parts) < 2 {
		return HotkeySpec{}, ErrHotkeyInvalid
	}
	var modifiers uint32
	keyName := ""
	for index, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" {
			return HotkeySpec{}, ErrHotkeyInvalid
		}
		if index == len(parts)-1 {
			keyName = part
			break
		}
		var flag uint32
		switch strings.ToLower(part) {
		case "ctrl", "control":
			flag = modControl
		case "alt":
			flag = modAlt
		case "shift":
			flag = modShift
		case "win", "windows":
			flag = modWin
		default:
			return HotkeySpec{}, ErrHotkeyInvalid
		}
		if modifiers&flag != 0 {
			return HotkeySpec{}, ErrHotkeyInvalid
		}
		modifiers |= flag
	}
	if modifiers == 0 {
		return HotkeySpec{}, ErrHotkeyInvalid
	}
	key, canonicalKey, ok := parseHotkeyKey(keyName)
	if !ok {
		return HotkeySpec{}, ErrHotkeyInvalid
	}
	var names []string
	if modifiers&modControl != 0 {
		names = append(names, "Ctrl")
	}
	if modifiers&modAlt != 0 {
		names = append(names, "Alt")
	}
	if modifiers&modShift != 0 {
		names = append(names, "Shift")
	}
	if modifiers&modWin != 0 {
		names = append(names, "Win")
	}
	return HotkeySpec{Modifiers: modifiers, Key: key, Text: strings.Join(append(names, canonicalKey), "+")}, nil
}

func parseHotkeyKey(name string) (uint32, string, bool) {
	if len(name) == 1 {
		character := name[0]
		switch {
		case character >= 'a' && character <= 'z':
			return uint32(character - 'a' + 'A'), strings.ToUpper(name), true
		case character >= 'A' && character <= 'Z':
			return uint32(character), strings.ToUpper(name), true
		case character >= '0' && character <= '9':
			return uint32(character), name, true
		}
	}
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "F") {
		number, err := strconv.Atoi(upper[1:])
		if err == nil && number >= 1 && number <= 24 {
			return uint32(0x70 + number - 1), fmt.Sprintf("F%d", number), true
		}
	}
	return 0, "", false
}

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procPeekMessageW       = user32.NewProc("PeekMessageW")
	procPostThreadMessageW = user32.NewProc("PostThreadMessageW")
	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
)

type winMSG struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct {
		x int32
		y int32
	}
	private uint32
}

type hotkeyRequest struct {
	accelerator string
	reply       chan error
}

// Hotkey owns one locked OS thread with a message queue and changes
// registration on that same thread. A new combination is registered before the
// previous one is released, so a conflict preserves the working registration.
type Hotkey struct {
	requests  chan hotkeyRequest
	done      chan struct{}
	threadID  uint32
	closeOnce sync.Once
}

func StartHotkey(onPress func()) *Hotkey {
	h := &Hotkey{requests: make(chan hotkeyRequest, 4), done: make(chan struct{})}
	ready := make(chan uint32, 1)
	go h.loop(onPress, ready)
	h.threadID = <-ready
	return h
}

func (h *Hotkey) Set(accelerator string) error {
	select {
	case <-h.done:
		return ErrHotkeyClosed
	default:
	}
	reply := make(chan error, 1)
	select {
	case h.requests <- hotkeyRequest{accelerator: accelerator, reply: reply}:
	case <-h.done:
		return ErrHotkeyClosed
	}
	if ok, _, _ := procPostThreadMessageW.Call(uintptr(h.threadID), wmAppRequest, 0, 0); ok == 0 {
		select {
		case <-h.done:
			return ErrHotkeyClosed
		default:
			return ErrHotkeyConflict
		}
	}
	select {
	case err := <-reply:
		return err
	case <-h.done:
		return ErrHotkeyClosed
	}
}

func (h *Hotkey) Close() {
	h.closeOnce.Do(func() {
		if ok, _, _ := procPostThreadMessageW.Call(uintptr(h.threadID), wmAppStop, 0, 0); ok == 0 {
			// The queue may already be gone; the owner observes done below.
		}
	})
	<-h.done
}

func (h *Hotkey) loop(onPress func(), ready chan<- uint32) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	threadID := windows.GetCurrentThreadId()
	var message winMSG
	// Ensure the thread message queue exists before callers post requests.
	procPeekMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0, pmNoRemove)
	ready <- threadID
	defer close(h.done)

	active := false
	var activeID int32
	var activeSpec HotkeySpec
	defer func() {
		if active {
			procUnregisterHotKey.Call(0, uintptr(activeID))
		}
	}()
	handle := func(request hotkeyRequest) {
		if request.accelerator == "" {
			if !active {
				request.reply <- nil
				return
			}
			if ok, _, err := procUnregisterHotKey.Call(0, uintptr(activeID)); ok == 0 {
				if err != nil {
					request.reply <- fmt.Errorf("%w: %v", ErrHotkeyConflict, err)
				} else {
					request.reply <- ErrHotkeyConflict
				}
				return
			}
			active = false
			activeID = 0
			request.reply <- nil
			return
		}
		spec, err := ParseHotkey(request.accelerator)
		if err != nil {
			request.reply <- err
			return
		}
		if active && spec == activeSpec {
			request.reply <- nil
			return
		}
		candidate := int32(hotkeySlotOne)
		if active && activeID == hotkeySlotOne {
			candidate = hotkeySlotTwo
		}
		ok, _, callErr := procRegisterHotKey.Call(0, uintptr(candidate),
			uintptr(spec.Modifiers|modNoRepeat), uintptr(spec.Key))
		if ok == 0 {
			if callErr != nil {
				request.reply <- fmt.Errorf("%w: %v", ErrHotkeyConflict, callErr)
			} else {
				request.reply <- ErrHotkeyConflict
			}
			return
		}
		if active {
			if unregistered, _, _ := procUnregisterHotKey.Call(0, uintptr(activeID)); unregistered == 0 {
				procUnregisterHotKey.Call(0, uintptr(candidate))
				request.reply <- ErrHotkeyConflict
				return
			}
		}
		active, activeID, activeSpec = true, candidate, spec
		request.reply <- nil
	}
	drain := func() {
		for {
			select {
			case request := <-h.requests:
				handle(request)
			default:
				return
			}
		}
	}
	for {
		result, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		code := int32(uint32(result))
		if code <= 0 {
			return
		}
		switch message.message {
		case wmAppRequest:
			drain()
		case wmAppStop:
			drain()
			return
		case wmHotkey:
			if active && uintptr(activeID) == message.wParam && onPress != nil {
				onPress()
			}
		}
	}
}
