package assistant

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	genericCredential   = 1
	persistLocalMachine = 2
	maxCredentialBytes  = 2560
)

var (
	advapi32   = windows.NewLazySystemDLL("advapi32.dll")
	credRead   = advapi32.NewProc("CredReadW")
	credWrite  = advapi32.NewProc("CredWriteW")
	credDelete = advapi32.NewProc("CredDeleteW")
	credFree   = advapi32.NewProc("CredFree")
)

// credential follows the Win32 CREDENTIALW layout.
type credential struct {
	flags, kind             uint32
	target, comment         *uint16
	written                 windows.Filetime
	size                    uint32
	blob                    *byte
	persist, attributeCount uint32
	attributes              unsafe.Pointer
	alias, user             *uint16
}

type windowsCredentials struct{}

func (windowsCredentials) read(target string) (string, error) {
	name, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return "", ErrCredentials
	}
	var value *credential
	ok, _, err := credRead.Call(uintptr(unsafe.Pointer(name)), genericCredential, 0, uintptr(unsafe.Pointer(&value)))
	if ok == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return "", nil
		}
		return "", ErrCredentials
	}
	defer credFree.Call(uintptr(unsafe.Pointer(value)))
	if value == nil || value.size > maxCredentialBytes || (value.size != 0 && value.blob == nil) {
		return "", ErrCredentials
	}
	return string(unsafe.Slice(value.blob, value.size)), nil
}

func (windowsCredentials) write(target, value string) error {
	name, err := windows.UTF16PtrFromString(target)
	if err != nil || len(value) == 0 || len(value) > maxCredentialBytes {
		return ErrCredentials
	}
	blob := []byte(value)
	defer clear(blob)
	entry := credential{kind: genericCredential, target: name, size: uint32(len(blob)), blob: &blob[0], persist: persistLocalMachine}
	ok, _, _ := credWrite.Call(uintptr(unsafe.Pointer(&entry)), 0)
	if ok == 0 {
		return ErrCredentials
	}
	return nil
}

func (windowsCredentials) remove(target string) error {
	name, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return ErrCredentials
	}
	ok, _, err := credDelete.Call(uintptr(unsafe.Pointer(name)), genericCredential, 0)
	if ok == 0 && !errors.Is(err, windows.ERROR_NOT_FOUND) {
		return ErrCredentials
	}
	return nil
}
