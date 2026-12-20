package vault

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"

	"atlas/internal/platform"
)

// ensureDirectory opens an existing directory relative to the vault root or
// creates every missing component one at a time using pinned handles. A
// failed component leaves previously verified directories in place.
func (w *Workspace) ensureDirectory(ctx context.Context, relative string) (*platform.Directory, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := platform.OpenDirectory(w.RootPath)
	if err != nil {
		return nil, err
	}
	if dir.Info.ID != w.RootIdentity {
		dir.Close()
		return nil, platform.ErrBoundary
	}
	if relative == "" || relative == "." {
		return dir, nil
	}
	if !IndexPathAllowed(relative) {
		dir.Close()
		return nil, platform.ErrBoundary
	}
	current := ""
	for _, name := range strings.Split(relative, "/") {
		if err := ctx.Err(); err != nil {
			dir.Close()
			return nil, err
		}
		current = path.Join(current, name)
		old := w.nodes[w.byPath[strings.ToLower(current)]]
		if old.ID != "" && old.Kind != "directory" {
			dir.Close()
			return nil, ErrTarget
		}
		descendErr := dir.Descend(name, old.identity)
		if descendErr == nil {
			w.register(current, dir.Info)
			continue
		}
		if !errors.Is(descendErr, fs.ErrNotExist) {
			dir.Close()
			return nil, descendErr
		}
		if w.beforeCreateDir != nil {
			if err := w.beforeCreateDir(current); err != nil {
				dir.Close()
				return nil, err
			}
		}
		if err := ctx.Err(); err != nil {
			dir.Close()
			return nil, err
		}
		if err := dir.CreateDir(name); err != nil && !errors.Is(err, fs.ErrExist) {
			dir.Close()
			return nil, err
		}
		if err := dir.Descend(name, ""); err != nil {
			dir.Close()
			return nil, err
		}
		w.register(current, dir.Info)
	}
	return dir, nil
}
