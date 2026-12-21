package vault

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	documents "atlas/internal/document"
	"atlas/internal/platform"
)

// IndexSource shares path rules with Workspace without sharing its registries.
type IndexSource struct {
	root, identity string
}

type IndexEntry struct {
	Path      string
	Directory bool
	Err       error
}

func (w *Workspace) IndexSource() IndexSource {
	return IndexSource{w.RootPath, w.RootIdentity}
}

func (w *Workspace) VerifyIndexRoot() error {
	dir, err := w.directory(".")
	if err == nil {
		dir.Close()
	}
	return err
}

// VerifyDirectory checks the real folder chain under the vault root. It is
// used before scoped reads such as Atlas Bases FROM and key discovery.
func (w *Workspace) VerifyDirectory(relative string) error {
	dir, err := w.directory(relative)
	if err != nil {
		return err
	}
	dir.Close()
	return nil
}

func (w *Workspace) Lookup(relative string) (Node, error) {
	if !IndexPathAllowed(relative) {
		return Node{}, platform.ErrBoundary
	}
	return w.lookup(relative)
}

func (w *Workspace) Registered(id string) (Node, error) {
	return w.node(id)
}

func IndexPathAllowed(relative string) bool {
	if path.Clean(relative) != relative || relative == "." {
		return false
	}
	for _, name := range strings.Split(relative, "/") {
		if !allowedName(name) {
			return false
		}
	}
	return true
}

func (s IndexSource) Relative(absolute string) (string, bool) {
	relative, err := filepath.Rel(s.root, absolute)
	if err != nil {
		return "", false
	}
	relative = filepath.ToSlash(relative)
	return relative, relative == "." || IndexPathAllowed(relative)
}

func (s IndexSource) directory(relative string) (*platform.Directory, error) {
	if relative != "." && !IndexPathAllowed(relative) {
		return nil, platform.ErrBoundary
	}
	dir, err := platform.OpenDirectory(s.root)
	if err != nil {
		return nil, err
	}
	if dir.Info.ID != s.identity {
		dir.Close()
		return nil, platform.ErrBoundary
	}
	if relative != "." {
		for _, segment := range strings.Split(relative, "/") {
			if err := dir.Descend(segment, ""); err != nil {
				dir.Close()
				return nil, err
			}
		}
	}
	return dir, nil
}

func (s IndexSource) VerifyDirectory(relative string) error {
	dir, err := s.directory(relative)
	if err != nil {
		return err
	}
	dir.Close()
	return nil
}

// Enumerate calls watch while the checked directory and its ancestors are pinned.
func (s IndexSource) Enumerate(ctx context.Context, relative string, watch func(string), visit func(IndexEntry) error) error {
	dir, err := s.directory(relative)
	if err != nil {
		return err
	}
	defer dir.Close()
	watch(dir.Path)
	return dir.VisitEntries(200, func(entries []os.DirEntry) error {
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !allowedName(entry.Name()) {
				continue
			}
			child := path.Join(relative, entry.Name())
			info, err := dir.Stat(entry.Name())
			if errors.Is(err, platform.ErrBoundary) || errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err := visit(IndexEntry{child, info.Directory || entry.IsDir(), err}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Inspect separates a missing basename in a verified parent from an inaccessible branch.
func (s IndexSource) Inspect(relative string) (IndexEntry, error) {
	if !IndexPathAllowed(relative) {
		return IndexEntry{}, platform.ErrBoundary
	}
	dir, err := s.directory(path.Dir(relative))
	if err != nil {
		return IndexEntry{}, fmt.Errorf("open parent: %w", err)
	}
	defer dir.Close()
	info, err := dir.Stat(path.Base(relative))
	return IndexEntry{Path: relative, Directory: info.Directory, Err: err}, nil
}

func (s IndexSource) Read(ctx context.Context, relative string) (documents.Snapshot, error) {
	kind := documents.Kind(relative)
	attachment := kind == ""
	if attachment {
		kind = "attachment"
	}
	if !IndexPathAllowed(relative) {
		return documents.Snapshot{}, ErrUnsupported
	}
	dir, err := s.directory(path.Dir(relative))
	if err != nil {
		return documents.Snapshot{}, err
	}
	defer dir.Close()
	file, identity, err := dir.OpenFile(path.Base(relative))
	if err != nil {
		return documents.Snapshot{}, err
	}
	defer file.Close()
	if attachment && (identity.Directory || identity.Links != 1) {
		return documents.Snapshot{}, ErrUnsupported
	}
	stat, err := file.Stat()
	if err != nil {
		return documents.Snapshot{}, err
	}
	limit := int64(MaxText)
	if kind == "image" || attachment {
		limit = MaxImage
	}
	if stat.Size() > limit {
		return documents.Snapshot{}, ErrExceeded
	}
	hash := sha256.New()
	reader := io.LimitReader(file, limit+1)
	var raw []byte
	var size int64
	if kind == "image" || kind == "base" || attachment {
		size, err = io.Copy(hash, reader)
	} else {
		raw, err = io.ReadAll(io.TeeReader(reader, hash))
		size = int64(len(raw))
	}
	if err != nil {
		return documents.Snapshot{}, err
	}
	if size > limit {
		return documents.Snapshot{}, ErrExceeded
	}
	if !attachment && !utf8.Valid(raw) {
		return documents.Snapshot{}, ErrUnsupported
	}
	after, err := file.Stat()
	if err != nil {
		return documents.Snapshot{}, err
	}
	current, err := dir.Stat(path.Base(relative))
	if err != nil {
		return documents.Snapshot{}, err
	}
	if !stat.ModTime().Equal(after.ModTime()) || stat.Size() != size || after.Size() != size || current.ID != identity.ID {
		return documents.Snapshot{}, ErrConflict
	}
	if err := ctx.Err(); err != nil {
		return documents.Snapshot{}, err
	}
	revision := fmt.Sprintf("sha256:%x", hash.Sum(nil))
	if attachment {
		base := path.Base(relative)
		title := strings.TrimSuffix(base, path.Ext(base))
		if title == "" {
			title = base
		}
		return documents.Snapshot{Path: relative, Kind: "attachment", Title: title,
			Bytes: size, Modified: stat.ModTime().UnixNano(), Revision: revision}, nil
	}
	out := documents.Parse(relative, kind, raw)
	out.Bytes, out.Modified = size, stat.ModTime().UnixNano()
	out.Revision = revision
	return out, nil
}
