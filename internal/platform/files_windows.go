package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var ErrBoundary = errors.New("file boundary")

type Info struct {
	ID                  string
	Directory, ReadOnly bool
	Links               uint32
	Size                int64
	Modified            int64
}

const shareAll = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

// Directory holds a directory and each of its ancestors open without delete sharing.
// Child operations use the held directory handle as their root.
type Directory struct {
	Path    string
	Info    Info
	handles []windows.Handle
}

func LocalPath(path string) (string, error) {
	path = filepath.Clean(path)
	drive := filepath.VolumeName(path)
	if len(drive) != 2 || drive[1] != ':' || !filepath.IsAbs(path) {
		return "", ErrBoundary
	}
	volume, err := windows.UTF16PtrFromString(drive + `\`)
	if err != nil || windows.GetDriveType(volume) != windows.DRIVE_FIXED {
		return "", ErrBoundary
	}
	var filesystem [32]uint16
	if err := windows.GetVolumeInformation(volume, nil, 0, nil, nil, nil, &filesystem[0], uint32(len(filesystem))); err != nil {
		return "", err
	}
	if windows.UTF16ToString(filesystem[:]) != "NTFS" {
		return "", ErrBoundary
	}
	return path, nil
}

func OpenDirectory(path string) (*Directory, error) {
	path, err := LocalPath(path)
	if err != nil {
		return nil, err
	}
	drive := filepath.VolumeName(path)
	volume, err := windows.UTF16PtrFromString(drive + `\`)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(volume, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	dir := &Directory{Path: drive + `\`, handles: []windows.Handle{handle}}
	dir.Info, err = info(handle)
	if err != nil {
		dir.Close()
		return nil, err
	}
	rest := strings.TrimPrefix(path[len(drive):], `\`)
	if rest != "" {
		for _, name := range strings.Split(rest, `\`) {
			if err := dir.Descend(name, ""); err != nil {
				dir.Close()
				return nil, err
			}
		}
	}
	return dir, nil
}

func (d *Directory) handle() windows.Handle {
	return d.handles[len(d.handles)-1]
}

func (d *Directory) Close() {
	for i := len(d.handles) - 1; i >= 0; i-- {
		_ = windows.CloseHandle(d.handles[i])
	}
	d.handles = nil
}

func (d *Directory) Descend(name, expectedID string) error {
	handle, data, err := d.open(name, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.FILE_OPEN, windows.FILE_DIRECTORY_FILE)
	if err != nil {
		return err
	}
	if expectedID != "" && data.ID != expectedID {
		_ = windows.CloseHandle(handle)
		return ErrBoundary
	}
	d.handles = append(d.handles, handle)
	d.Path = filepath.Join(d.Path, name)
	d.Info = data
	return nil
}

// OpenChild opens a subdirectory as an independent pinned directory. The
// caller keeps the parent open while walking the child.
func (d *Directory) OpenChild(name, expectedID string) (*Directory, error) {
	handle, data, err := d.open(name, windows.FILE_LIST_DIRECTORY|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.FILE_OPEN, windows.FILE_DIRECTORY_FILE)
	if err != nil {
		return nil, err
	}
	if expectedID != "" && data.ID != expectedID {
		_ = windows.CloseHandle(handle)
		return nil, ErrBoundary
	}
	return &Directory{Path: filepath.Join(d.Path, name), Info: data, handles: []windows.Handle{handle}}, nil
}

// RemoveTree removes objects by handle. Holding the parent and each child
// without delete sharing prevents a rename from changing the target.
func (d *Directory) RemoveTree(ctx context.Context, name, expectedID string) error {
	if expectedID == "" {
		return ErrBoundary
	}
	return d.removeChild(ctx, name, expectedID)
}

func (d *Directory) removeChild(ctx context.Context, name, expectedID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	handle, data, err := d.open(name, windows.DELETE|windows.FILE_READ_ATTRIBUTES|windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.FILE_OPEN, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if expectedID != "" && data.ID != expectedID || !data.Directory && data.Links != 1 {
		return errors.Join(ErrBoundary, windows.CloseHandle(handle))
	}
	if data.Directory {
		child := &Directory{handles: []windows.Handle{handle}}
		// Enumeration must finish before deleting entries from that enumeration.
		entries, err := child.Entries()
		if err != nil {
			return errors.Join(err, windows.CloseHandle(handle))
		}
		for _, entry := range entries {
			if err := child.removeChild(ctx, entry.Name(), ""); err != nil {
				return errors.Join(err, windows.CloseHandle(handle))
			}
		}
	} else if expectedID != "" {
		return errors.Join(ErrBoundary, windows.CloseHandle(handle))
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, windows.CloseHandle(handle))
	}
	disposition := byte(1)
	err = windows.SetFileInformationByHandle(handle, windows.FileDispositionInfo, &disposition, 1)
	return errors.Join(err, windows.CloseHandle(handle))
}

func (d *Directory) Entries() ([]os.DirEntry, error) {
	var entries []os.DirEntry
	err := d.VisitEntries(-1, func(batch []os.DirEntry) error {
		entries = batch
		return nil
	})
	return entries, err
}

func (d *Directory) VisitEntries(limit int, visit func([]os.DirEntry) error) error {
	var handle windows.Handle
	process := windows.CurrentProcess()
	err := windows.DuplicateHandle(process, d.handle(), process, &handle, 0, false, windows.DUPLICATE_SAME_ACCESS)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(handle), "directory")
	defer file.Close()
	for {
		batch, err := file.ReadDir(limit)
		if len(batch) != 0 {
			if visitErr := visit(batch); visitErr != nil {
				return visitErr
			}
		}
		if errors.Is(err, io.EOF) || (limit < 1 && err == nil) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (d *Directory) Stat(name string) (Info, error) {
	handle, data, err := d.open(name, windows.FILE_READ_ATTRIBUTES, shareAll, windows.FILE_OPEN, 0)
	if err == nil {
		_ = windows.CloseHandle(handle)
	}
	return data, err
}

func (d *Directory) OpenFile(name string) (*os.File, Info, error) {
	handle, data, err := d.open(name, windows.GENERIC_READ, shareAll, windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return nil, Info{}, err
	}
	return os.NewFile(uintptr(handle), name), data, nil
}

func (d *Directory) CreateFile(name string) (*os.File, error) {
	handle, _, err := d.open(name, windows.GENERIC_WRITE|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ, windows.FILE_CREATE, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), name), nil
}

func (d *Directory) AppendFile(name string) (*os.File, error) {
	handle, object, err := d.open(name, windows.FILE_APPEND_DATA|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ, windows.FILE_OPEN_IF, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return nil, err
	}
	if object.Links != 1 {
		_ = windows.CloseHandle(handle)
		return nil, ErrBoundary
	}
	return os.NewFile(uintptr(handle), name), nil
}

func (d *Directory) CreateDir(name string) error {
	handle, _, err := d.open(name, windows.FILE_READ_ATTRIBUTES, shareAll, windows.FILE_CREATE, windows.FILE_DIRECTORY_FILE)
	if err != nil {
		return err
	}
	return windows.CloseHandle(handle)
}

func (d *Directory) open(name string, access, share, disposition, options uint32) (windows.Handle, Info, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "\\/:\x00") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return 0, Info{}, ErrBoundary
	}
	objectName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, Info{}, err
	}
	attributes := windows.OBJECT_ATTRIBUTES{
		RootDirectory: d.handle(), ObjectName: objectName,
		Attributes: windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	var status windows.IO_STATUS_BLOCK
	var handle windows.Handle
	err = windows.NtCreateFile(&handle, access|windows.SYNCHRONIZE, &attributes, &status, nil, windows.FILE_ATTRIBUTE_NORMAL,
		share, disposition, options|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_OPEN_REPARSE_POINT, 0, 0)
	if err != nil {
		var native windows.NTStatus
		if errors.As(err, &native) {
			return 0, Info{}, native.Errno()
		}
		return 0, Info{}, err
	}
	data, err := info(handle)
	if err == nil && disposition == windows.FILE_OPEN {
		// Resolve the long name to exclude aliases of reserved directories and files.
		err = checkName(handle, name)
	}
	if err != nil {
		_ = windows.CloseHandle(handle)
		return 0, Info{}, err
	}
	return handle, data, nil
}

func checkName(handle windows.Handle, name string) error {
	path, err := finalPath(handle)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Base(path), name) {
		return ErrBoundary
	}
	return nil
}

func finalPath(handle windows.Handle) (string, error) {
	var path [32768]uint16
	n, err := windows.GetFinalPathNameByHandle(handle, &path[0], uint32(len(path)), 0)
	if err != nil {
		return "", err
	}
	if n >= uint32(len(path)) {
		return "", ErrBoundary
	}
	return windows.UTF16ToString(path[:n]), nil
}

func info(handle windows.Handle) (Info, error) {
	var data windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &data); err != nil {
		return Info{}, err
	}
	if data.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DEVICE) != 0 {
		return Info{}, ErrBoundary
	}
	return Info{
		ID:        fmt.Sprintf("%08x:%08x%08x", data.VolumeSerialNumber, data.FileIndexHigh, data.FileIndexLow),
		Directory: data.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0,
		ReadOnly:  data.FileAttributes&windows.FILE_ATTRIBUTE_READONLY != 0,
		Links:     data.NumberOfLinks,
		Size:      int64(data.FileSizeHigh)<<32 | int64(data.FileSizeLow),
		Modified:  data.LastWriteTime.Nanoseconds(),
	}, nil
}

var replaceFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")

func (d *Directory) Replace(name, staged, backup string) error {
	original, err := d.Stat(name)
	if err != nil {
		return err
	}
	staging, err := d.Stat(staged)
	if err != nil {
		return err
	}
	if original.Directory || staging.Directory || original.Links != 1 || staging.Links != 1 {
		return ErrBoundary
	}
	if _, err := d.Stat(backup); !errors.Is(err, fs.ErrNotExist) {
		return ErrBoundary
	}
	target, err := d.nativePath(name)
	if err != nil {
		return err
	}
	source, err := d.nativePath(staged)
	if err != nil {
		return err
	}
	old, err := d.nativePath(backup)
	if err != nil {
		return err
	}
	ok, _, err := replaceFile.Call(uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(source)), uintptr(unsafe.Pointer(old)), 0, 0, 0)
	if ok == 0 {
		return err
	}
	return nil
}

func (d *Directory) Publish(staged, name string) error {
	source, err := d.nativePath(staged)
	if err != nil {
		return err
	}
	target, err := d.nativePath(name)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(source, target, windows.MOVEFILE_WRITE_THROUGH)
}

// MoveTo moves a child into another opened directory without replacing an
// existing object. Paths are restored from the pinned handles immediately
// before the call, and the moved object's identity is re-checked after it.
func (d *Directory) MoveTo(name string, target *Directory, newName string) error {
	if target == nil {
		return ErrBoundary
	}
	source, err := d.Stat(name)
	if err != nil {
		return err
	}
	if _, err := target.Stat(newName); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return fs.ErrExist
		}
		return err
	}
	current, err := info(d.handle())
	if err != nil {
		return err
	}
	destination, err := info(target.handle())
	if err != nil {
		return err
	}
	if current.ID != d.Info.ID || destination.ID != target.Info.ID {
		return ErrBoundary
	}
	from, err := finalPath(d.handle())
	if err != nil {
		return err
	}
	to, err := finalPath(target.handle())
	if err != nil {
		return err
	}
	sourcePath, err := windows.UTF16PtrFromString(from + `\` + name)
	if err != nil {
		return err
	}
	targetPath, err := windows.UTF16PtrFromString(to + `\` + newName)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(sourcePath, targetPath, windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return err
	}
	moved, err := target.Stat(newName)
	if err != nil {
		return err
	}
	if moved.ID != source.ID {
		return ErrBoundary
	}
	return nil
}

// RemoveVerified checks and deletes through the same handle. Denying write
// and delete sharing keeps the checked object stable through disposition.
func (d *Directory) RemoveVerified(name string, verify func(io.Reader) error) error {
	handle, info, err := d.open(name, windows.GENERIC_READ|windows.DELETE,
		windows.FILE_SHARE_READ, windows.FILE_OPEN, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(handle), name)
	if info.Links != 1 || info.ReadOnly {
		return errors.Join(ErrBoundary, file.Close())
	}
	if err := verify(file); err != nil {
		return errors.Join(err, file.Close())
	}
	disposition := byte(1)
	err = windows.SetFileInformationByHandle(handle, windows.FileDispositionInfo, &disposition, 1)
	return errors.Join(err, file.Close())
}

func (d *Directory) Remove(name string) error {
	target, err := d.nativePath(name)
	if err != nil {
		return err
	}
	return windows.DeleteFile(target)
}

func (d *Directory) nativePath(name string) (*uint16, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "\\/:\x00") {
		return nil, ErrBoundary
	}
	return windows.UTF16PtrFromString(`\\?\` + filepath.Join(d.Path, name))
}
