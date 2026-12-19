package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
)

var (
	// ErrRecycle reports that the shell could not complete a recycle bin
	// operation. Callers must not silently fall back to permanent deletion.
	ErrRecycle = errors.New("recycle unavailable")
	// ErrRecycleItemNotFound means the deleted object is no longer in the
	// recycle bin (it was purged or restored by another program).
	ErrRecycleItemNotFound = errors.New("recycle item not found")
	// ErrRecycleTargetExists prevents overwriting an existing object on restore.
	ErrRecycleTargetExists = errors.New("recycle target exists")
)

const (
	// FOF_ALLOWUNDO | FOF_NO_UI (SILENT | NOCONFIRMATION | NOERRORUI | NOCONFIRMMKDIR) | FOF_SILENT.
	recycleFlags   = 0x0040 | 0x0004 | 0x0010 | 0x0400 | 0x0200
	restoreFlags   = 0x0004 | 0x0010 | 0x0400 | 0x0200
	shcontfAll     = 0x0020 | 0x0040 | 0x0080 // FOLDERS | NONFOLDERS | INCLUDEHIDDEN
	fileOperation  = "{3AD05575-8857-4850-9277-11B85BDB8E09}"
	iidFileOp      = "{947AAB5F-0A5C-4C13-B4D6-4BF7836FC9F8}"
	iidShellItem   = "{43826D1E-E718-42EE-BC55-A1E261C37BFE}"
	iidShellItem2  = "{7E9FB0D3-919F-4307-AB2E-9B1860310C93}"
	iidShellFolder = "{000214E6-0000-0000-C000-000000000046}"
	folderRecycle  = "{B7534046-3ECB-4C18-BE4E-64CD4CB7D6AC}"
	// IFileOperation vtable indices (IUnknown occupies 0..2).
	opSetFlags       = 5
	opMoveItem       = 14
	opDeleteItem     = 18
	opPerform        = 21
	opAnyAborted     = 22
	sfEnumObjects    = 4
	sfBindToObject   = 5
	enumNext         = 3
	itemGetFileTime  = 15
	itemGetString    = 17
	comReleaseMethod = 2
)

var (
	clsidFileOperation = ole.NewGUID(fileOperation)
	iidFileOperation   = ole.NewGUID(iidFileOp)
	iidIShellItem      = ole.NewGUID(iidShellItem)
	iidIShellItem2     = ole.NewGUID(iidShellItem2)
	iidIShellFolder    = ole.NewGUID(iidShellFolder)
	knownRecycleBin    = ole.NewGUID(folderRecycle)

	shell32                     = windows.NewLazySystemDLL("shell32.dll")
	procSHCreateItemFromParsing = shell32.NewProc("SHCreateItemFromParsingName")
	procSHCreateItemWithParent  = shell32.NewProc("SHCreateItemWithParent")
	procSHGetKnownFolderIDList  = shell32.NewProc("SHGetKnownFolderIDList")
	procSHGetDesktopFolder      = shell32.NewProc("SHGetDesktopFolder")

	pkeyItemNameDisplay    = propertyKey{guid: guid("{B725F130-47EF-101A-A5F1-02608C9EEBAC}"), pid: 10}
	pkeyItemPathDisplay    = propertyKey{guid: guid("{B725F130-47EF-101A-A5F1-02608C9EEBAC}"), pid: 7}
	pkeyRecycleDeletedFrom = propertyKey{guid: guid("{9B174B33-40FF-11D2-A27E-00C04FC30871}"), pid: 2}
	pkeyRecycleDateDeleted = propertyKey{guid: guid("{9B174B33-40FF-11D2-A27E-00C04FC30871}"), pid: 3}
)

type propertyKey struct {
	guid ole.GUID
	pid  uint32
}

func guid(value string) ole.GUID {
	parsed := ole.NewGUID(value)
	if parsed == nil {
		panic("invalid GUID: " + value)
	}
	return *parsed
}

// SendToRecycleBin moves an existing object to the Windows recycle bin through
// the shell's IFileOperation. The call never falls back to permanent deletion.
func SendToRecycleBin(path string) error {
	cleaned, err := LocalPath(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(cleaned); err != nil {
		return wrapRecycle(err)
	}
	return withRecycleCOM(func() error {
		operation, item, err := newFileOperation(cleaned, recycleFlags)
		if err != nil {
			return err
		}
		defer comRelease(operation)
		defer comRelease(item)
		if err := hresult(comInvoke(operation, opDeleteItem, comPointer(item), 0)); err != nil {
			return err
		}
		if err := performOperation(operation); err != nil {
			return err
		}
		if _, err := os.Lstat(cleaned); err == nil {
			return fmt.Errorf("%w: object remains on disk after shell deletion", ErrRecycle)
		}
		return nil
	})
}

// HasRecycleItem reports whether the recycle bin still contains an item
// matching originalPath and deletedAt.
func HasRecycleItem(originalPath string, deletedAt time.Time) (bool, error) {
	original, err := LocalPath(originalPath)
	if err != nil {
		return false, err
	}
	found := false
	err = withRecycleCOM(func() error {
		item, err := findRecycleItem(original, deletedAt)
		if err != nil {
			return err
		}
		if item != nil {
			comRelease(item)
			found = true
		}
		return nil
	})
	return found, err
}

// RestoreFromRecycleBin restores the newest recyclable object matching
// originalPath and deletedAt back to its original location.
func RestoreFromRecycleBin(originalPath string, deletedAt time.Time) error {
	return RestoreFromRecycleBinTo(originalPath, originalPath, deletedAt)
}

// RestoreFromRecycleBinTo restores the object matching originalPath to
// targetPath. It is used for safe recovery under a free derived name when the
// original path is already occupied.
func RestoreFromRecycleBinTo(originalPath, targetPath string, deletedAt time.Time) error {
	original, err := LocalPath(originalPath)
	if err != nil {
		return err
	}
	target, err := LocalPath(targetPath)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("%w: %s", ErrRecycleTargetExists, target)
	} else if !errors.Is(err, os.ErrNotExist) {
		return wrapRecycle(err)
	}
	if info, err := os.Stat(filepath.Dir(target)); err != nil || !info.IsDir() {
		if err == nil {
			err = fmt.Errorf("target parent is not a directory")
		}
		return wrapRecycle(err)
	}
	return withRecycleCOM(func() error {
		candidate, err := findRecycleItem(original, deletedAt)
		if err != nil {
			return err
		}
		if candidate == nil {
			return fmt.Errorf("%w: %s", ErrRecycleItemNotFound, original)
		}
		defer comRelease(candidate)

		operation, err := ole.CreateInstance(clsidFileOperation, iidFileOperation)
		if err != nil {
			return err
		}
		defer comRelease(operation)
		if err := hresult(comInvoke(operation, opSetFlags, restoreFlags)); err != nil {
			return err
		}
		destination, err := createShellItem(filepath.Dir(target))
		if err != nil {
			return err
		}
		defer comRelease(destination)
		name, err := windows.UTF16PtrFromString(filepath.Base(target))
		if err != nil {
			return err
		}
		if err := hresult(comInvoke(operation, opMoveItem, comPointer(candidate), comPointer(destination),
			uintptr(unsafe.Pointer(name)), 0)); err != nil {
			return err
		}
		if err := performOperation(operation); err != nil {
			return err
		}
		if _, err := os.Lstat(target); err != nil {
			return fmt.Errorf("%w: restored object is missing: %v", ErrRecycle, err)
		}
		return nil
	})
}

func wrapRecycle(err error) error {
	if err == nil || errors.Is(err, ErrRecycle) || errors.Is(err, ErrRecycleItemNotFound) || errors.Is(err, ErrRecycleTargetExists) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrRecycle, err)
}

func withRecycleCOM(run func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initialized, initErr := initializeCOM()
	if initErr != nil {
		return wrapRecycle(initErr)
	}
	if initialized {
		defer windows.CoUninitialize()
	}
	if err := run(); err != nil {
		return wrapRecycle(err)
	}
	return nil
}

// initializeCOM uses an STA on this locked thread. S_FALSE means the thread was
// already initialized in the same apartment; RPC_E_CHANGED_MODE means another
// component initialized it differently, and COM is still usable without
// changing its apartment lifetime.
func initializeCOM() (bool, error) {
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err == nil {
		return true, nil
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch uint32(errno) {
		case 1: // S_FALSE
			return true, nil
		case 0x80010106: // RPC_E_CHANGED_MODE
			return false, nil
		}
	}
	return false, err
}

func newFileOperation(path string, flags uint32) (*ole.IUnknown, *ole.IUnknown, error) {
	operation, err := ole.CreateInstance(clsidFileOperation, iidFileOperation)
	if err != nil {
		return nil, nil, err
	}
	if err := hresult(comInvoke(operation, opSetFlags, uintptr(flags))); err != nil {
		comRelease(operation)
		return nil, nil, err
	}
	item, err := createShellItem(path)
	if err != nil {
		comRelease(operation)
		return nil, nil, err
	}
	return operation, item, nil
}

func createShellItem(path string) (*ole.IUnknown, error) {
	value, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var item *ole.IUnknown
	r, _, _ := procSHCreateItemFromParsing.Call(uintptr(unsafe.Pointer(value)), 0,
		uintptr(unsafe.Pointer(iidIShellItem2)), uintptr(unsafe.Pointer(&item)))
	if err := hresult(r); err != nil {
		return nil, err
	}
	if item == nil {
		return nil, errors.New("shell returned no item")
	}
	return item, nil
}

func performOperation(operation *ole.IUnknown) error {
	if err := hresult(comInvoke(operation, opPerform)); err != nil {
		return err
	}
	var aborted int32
	if err := hresult(comInvoke(operation, opAnyAborted, uintptr(unsafe.Pointer(&aborted)))); err != nil {
		return err
	}
	if aborted != 0 {
		return fmt.Errorf("%w: shell operation was aborted", ErrRecycle)
	}
	return nil
}

// findRecycleItem enumerates the shell recycle bin namespace and returns the
// newest item whose original path matches and whose deletion time is not older
// than deletedAt (with a small tolerance for clock granularity).
func findRecycleItem(originalPath string, deletedAt time.Time) (*ole.IUnknown, error) {
	folder, err := recycleBinFolder()
	if err != nil {
		return nil, err
	}
	defer comRelease(folder)
	var enum *ole.IUnknown
	if err := hresult(comInvoke(folder, sfEnumObjects, 0, uintptr(shcontfAll), uintptr(unsafe.Pointer(&enum)))); err != nil {
		return nil, err
	}
	if enum == nil {
		return nil, nil
	}
	defer comRelease(enum)
	cutoff := deletedAt.Add(-2 * time.Second)
	var best *ole.IUnknown
	var bestTime time.Time
	for {
		var pidl uintptr
		var fetched uint32
		r := comInvoke(enum, enumNext, 1, uintptr(unsafe.Pointer(&pidl)), uintptr(unsafe.Pointer(&fetched)))
		if uint32(r) == 1 { // S_FALSE: end of enumeration
			break
		}
		if err := hresult(r); err != nil {
			comRelease(best)
			return nil, err
		}
		if fetched == 0 || pidl == 0 {
			break
		}
		item, err := shellItemWithParent(folder, pidl)
		ole.CoTaskMemFree(pidl)
		if err != nil {
			continue
		}
		matched, when := recycleItemMatches(item, originalPath, cutoff)
		if !matched {
			comRelease(item)
			continue
		}
		if best == nil || when.After(bestTime) {
			comRelease(best)
			best, bestTime = item, when
			continue
		}
		comRelease(item)
	}
	return best, nil
}

func recycleBinFolder() (*ole.IUnknown, error) {
	var pidl uintptr
	r, _, _ := procSHGetKnownFolderIDList.Call(uintptr(unsafe.Pointer(knownRecycleBin)), 0, 0, uintptr(unsafe.Pointer(&pidl)))
	if err := hresult(r); err != nil {
		return nil, err
	}
	if pidl != 0 {
		defer ole.CoTaskMemFree(pidl)
	}
	var desktop *ole.IUnknown
	r, _, _ = procSHGetDesktopFolder.Call(uintptr(unsafe.Pointer(&desktop)))
	if err := hresult(r); err != nil {
		return nil, err
	}
	if desktop == nil {
		return nil, errors.New("shell desktop folder is unavailable")
	}
	defer comRelease(desktop)
	var folder *ole.IUnknown
	r = comInvoke(desktop, sfBindToObject, pidl, 0, uintptr(unsafe.Pointer(iidIShellFolder)), uintptr(unsafe.Pointer(&folder)))
	if err := hresult(r); err != nil {
		return nil, err
	}
	if folder == nil {
		return nil, errors.New("recycle bin folder is unavailable")
	}
	return folder, nil
}

func shellItemWithParent(folder *ole.IUnknown, pidl uintptr) (*ole.IUnknown, error) {
	var item *ole.IUnknown
	r, _, _ := procSHCreateItemWithParent.Call(0, comPointer(folder), pidl,
		uintptr(unsafe.Pointer(iidIShellItem2)), uintptr(unsafe.Pointer(&item)))
	if err := hresult(r); err != nil {
		return nil, err
	}
	if item == nil {
		return nil, errors.New("shell returned no recycle item")
	}
	return item, nil
}

func recycleItemMatches(item *ole.IUnknown, originalPath string, cutoff time.Time) (bool, time.Time) {
	name, err := itemString(item, &pkeyItemNameDisplay)
	if err != nil {
		return false, time.Time{}
	}
	deletedFrom, err := itemString(item, &pkeyRecycleDeletedFrom)
	if err != nil {
		return false, time.Time{}
	}
	full := filepath.Clean(filepath.Join(deletedFrom, name))
	displayPath, displayErr := itemString(item, &pkeyItemPathDisplay)
	matched := strings.EqualFold(full, originalPath) ||
		(strings.EqualFold(deletedFrom, originalPath)) ||
		(displayErr == nil && strings.EqualFold(filepath.Clean(displayPath), originalPath))
	if !matched {
		return false, time.Time{}
	}
	var filetime windows.Filetime
	if err := hresult(comInvoke(item, itemGetFileTime, uintptr(unsafe.Pointer(&pkeyRecycleDateDeleted)), uintptr(unsafe.Pointer(&filetime)))); err != nil {
		return false, time.Time{}
	}
	when := time.Unix(0, filetime.Nanoseconds())
	if !cutoff.IsZero() && when.Before(cutoff) {
		return false, time.Time{}
	}
	return true, when
}

func itemString(item *ole.IUnknown, key *propertyKey) (string, error) {
	var out *uint16
	if err := hresult(comInvoke(item, itemGetString, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&out)))); err != nil {
		return "", err
	}
	if out == nil {
		return "", nil
	}
	value := windows.UTF16PtrToString(out)
	windows.CoTaskMemFree(unsafe.Pointer(out))
	return value, nil
}

func comPointer(obj *ole.IUnknown) uintptr {
	if obj == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(obj))
}

func comMethod(obj *ole.IUnknown, index int) uintptr {
	vtable := unsafe.Pointer(obj.RawVTable)
	return *(*uintptr)(unsafe.Add(vtable, uintptr(index)*unsafe.Sizeof(uintptr(0))))
}

func comInvoke(obj *ole.IUnknown, index int, args ...uintptr) uintptr {
	if obj == nil {
		return uintptr(0x80004003) // E_POINTER
	}
	call := make([]uintptr, len(args)+1)
	call[0] = comPointer(obj)
	copy(call[1:], args)
	result, _, _ := syscall.SyscallN(comMethod(obj, index), call...)
	return result
}

func comRelease(obj *ole.IUnknown) {
	if obj == nil {
		return
	}
	_ = comInvoke(obj, comReleaseMethod)
}

func hresult(result uintptr) error {
	if int32(uint32(result)) < 0 {
		return ole.NewError(result)
	}
	return nil
}
