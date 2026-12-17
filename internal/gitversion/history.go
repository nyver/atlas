package gitversion

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"atlas/internal/platform"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type Comparison struct {
	Text   string       `json:"text"`
	Before *vault.Asset `json:"before,omitempty"`
	After  *vault.Asset `json:"after,omitempty"`
}

func (r *Repository) Diff(ctx context.Context, snapshotID, changeID, side string) (Comparison, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return Comparison{}, err
	}
	if snapshotID == "" || snapshotID != r.current.ID {
		return Comparison{}, ErrStale
	}
	fresh, err := r.readStatus(ctx)
	if err != nil {
		return Comparison{}, err
	}
	if !sameStatus(r.current, fresh) {
		return Comparison{}, ErrStale
	}
	for _, change := range r.current.Changes {
		if change.ID == changeID && change.Allowed {
			return r.compare(ctx, change, side)
		}
	}
	return Comparison{}, ErrStale
}

func (r *Repository) compare(ctx context.Context, change Change, side string) (Comparison, error) {
	if side != "staged" && side != "worktree" {
		return Comparison{}, vault.ErrOperation
	}
	paths := []string{change.Path}
	if change.OldPath != "" {
		paths = append(paths, change.OldPath)
	}
	if side == "worktree" && change.Allowed && change.Unstaged != "." {
		if err := r.checkFiles(ctx, r.files, paths); err != nil {
			return Comparison{}, err
		}
	}
	if imagePath(change.Path) && (change.OldPath == "" || imagePath(change.OldPath)) && !change.Conflict {
		beforePath := change.Path
		if change.OldPath != "" {
			beforePath = change.OldPath
		}
		return r.compareImage(ctx, beforePath, change.Path, side)
	}
	if change.Unstaged == "?" && side == "worktree" {
		raw, err := r.workBytes(change.Path, MaxDiff)
		if err != nil {
			return Comparison{}, err
		}
		text := "Двоичный файл"
		if displayText(raw) {
			text = string(raw)
		}
		return Comparison{Text: text}, nil
	}
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color"}
	if side == "staged" {
		args = append(args, "--cached")
	}
	raw, err := r.run(ctx, MaxDiff, append(append(args, "--"), paths...)...)
	return Comparison{Text: strings.ToValidUTF8(string(raw), "�")}, err
}

func imagePath(relative string) bool {
	switch strings.ToLower(path.Ext(relative)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".svg":
		return true
	default:
		return false
	}
}

func (r *Repository) image(ctx context.Context, relative string, raw []byte) (vault.Asset, error) {
	if strings.EqualFold(path.Ext(relative), ".svg") {
		return r.rasterizeSVG(ctx, raw)
	}
	return vault.RasterAsset(raw)
}

func (r *Repository) compareImage(ctx context.Context, beforePath, afterPath, side string) (Comparison, error) {
	var before, after []byte
	var err error
	if side == "staged" {
		before, err = r.treeBytes(ctx, r.current.Head, beforePath, vault.MaxImage)
		if err == nil {
			after, err = r.indexBytes(ctx, afterPath, vault.MaxImage)
		}
	} else {
		before, err = r.indexBytes(ctx, beforePath, vault.MaxImage)
		if err == nil {
			after, err = r.workBytes(afterPath, vault.MaxImage)
			if errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		}
	}
	if err != nil {
		return Comparison{}, err
	}
	result := Comparison{}
	if before != nil {
		asset, err := r.image(ctx, beforePath, before)
		if err != nil {
			return Comparison{}, err
		}
		result.Before = &asset
	}
	if after != nil {
		asset, err := r.image(ctx, afterPath, after)
		if err != nil {
			return Comparison{}, err
		}
		result.After = &asset
	}
	return result, nil
}

func (r *Repository) workFile(name string) (*os.File, error) {
	if !safePath(name) {
		return nil, platform.ErrBoundary
	}
	dir, err := r.openRoot()
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if parent := path.Dir(name); parent != "." {
		for part := range strings.SplitSeq(parent, "/") {
			if err := dir.Descend(part, ""); err != nil {
				return nil, err
			}
		}
	}
	f, info, err := dir.OpenFile(path.Base(name))
	if err != nil {
		return nil, err
	}
	if info.Links != 1 {
		_ = f.Close()
		return nil, platform.ErrBoundary
	}
	return f, nil
}

func (r *Repository) workBytes(name string, limit int64) ([]byte, error) {
	f, err := r.workFile(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	result, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(result)) > limit {
		return nil, vault.ErrExceeded
	}
	return result, err
}

func (r *Repository) treeBytes(ctx context.Context, commit, name string, limit int64) ([]byte, error) {
	if commit == "" {
		return nil, nil
	}
	raw, err := r.run(ctx, 32<<10, "ls-tree", "-z", commit, "--", name)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	header, filename, ok := strings.Cut(strings.TrimSuffix(string(raw), "\x00"), "\t")
	fields := strings.Fields(header)
	if !ok || filename != name || len(fields) != 3 || fields[1] != "blob" || !regularMode(fields[0]) || !oid(fields[2]) {
		return nil, vault.ErrUnsupported
	}
	return r.run(ctx, limit, "cat-file", "blob", fields[2])
}

func (r *Repository) indexBytes(ctx context.Context, name string, limit int64) ([]byte, error) {
	raw, err := r.run(ctx, 32<<10, "ls-files", "-s", "-z", "--", name)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	header, filename, ok := strings.Cut(strings.TrimSuffix(string(raw), "\x00"), "\t")
	fields := strings.Fields(header)
	if !ok || filename != name || len(fields) != 3 || fields[2] != "0" || !regularMode(fields[0]) || !oid(fields[1]) {
		return nil, vault.ErrUnsupported
	}
	return r.run(ctx, limit, "cat-file", "blob", fields[1])
}

func regularMode(value string) bool { return value == "100644" || value == "100755" }

func oid(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func displayText(raw []byte) bool {
	return utf8.Valid(raw) && !bytes.ContainsRune(raw, 0)
}

type Commit struct {
	OID     string   `json:"oid"`
	Parents []string `json:"parents"`
	Author  string   `json:"author"`
	Time    string   `json:"time"`
	Subject string   `json:"subject"`
	Path    string   `json:"path"`
}

type History struct {
	Items      []Commit `json:"items"`
	NextCursor string   `json:"nextCursor"`
}

type historyPage struct {
	id, path, head, anchor, nextPath string
	items                            map[string]Commit
	offset                           int
}

const logFormat = "--format=%x00%H%x00%P%x00%an%x00%aI%x00%s"

func (r *Repository) History(ctx context.Context, relative, cursor string) (History, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return History{}, err
	}
	if relative != "" && !safePath(relative) {
		return History{}, platform.ErrBoundary
	}
	head, err := r.readStatus(ctx)
	if err != nil {
		return History{}, err
	}
	if head.Head == "" {
		return History{Items: []Commit{}}, nil
	}
	page := historyPage{path: relative, head: head.Head, anchor: head.Head, nextPath: relative, items: map[string]Commit{}}
	if cursor != "" {
		if r.history == nil || cursor != r.history.id || relative != r.history.path || head.Head != r.history.head {
			return History{}, ErrStale
		}
		page = *r.history
		page.items = map[string]Commit{}
	}
	args := []string{"log", "-z", "-n", "51", logFormat}
	if relative != "" {
		args = append(args, "--follow", "--name-status", "-M", page.anchor, "--", page.nextPath)
	} else {
		args = append(args, "--skip="+strconv.Itoa(page.offset), page.head, "--")
	}
	raw, err := r.run(ctx, MaxDiff, args...)
	if err != nil {
		return History{}, err
	}
	items, err := parseLog(raw, page.nextPath)
	if err != nil {
		return History{}, err
	}
	page.id = ""
	if len(items) == 51 {
		page.id = uuid.NewString()
		page.anchor, page.nextPath = items[50].OID, items[50].Path
		page.offset += 50
		items = items[:50]
	}
	for _, item := range items {
		page.items[item.OID] = item
	}
	r.history = &page
	return History{Items: items, NextCursor: page.id}, nil
}

func parseLog(raw []byte, relative string) ([]Commit, error) {
	items := []Commit{}
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i < len(fields); i++ {
		field := fields[i]
		if field == "" {
			continue
		}
		if !oid(field) || len(fields)-i < 5 {
			return nil, ErrRepository
		}
		item := Commit{field, strings.Fields(fields[i+1]), fields[i+2], fields[i+3], fields[i+4], relative}
		i += 4
		for i+1 < len(fields) && strings.HasPrefix(fields[i+1], "\n") {
			if i+2 >= len(fields) {
				return nil, ErrRepository
			}
			status := strings.TrimPrefix(fields[i+1], "\n")
			i += 2
			if strings.HasPrefix(status, "R") {
				if i+1 >= len(fields) {
					return nil, ErrRepository
				}
				relative, item.Path = fields[i], fields[i+1]
				i++
			} else {
				item.Path = fields[i]
			}
		}
		items = append(items, item)
	}
	return items, nil
}

type Version struct {
	Path  string       `json:"path"`
	Text  string       `json:"text"`
	Asset *vault.Asset `json:"asset,omitempty"`
}

func (r *Repository) Version(ctx context.Context, id, relative string) (Version, []byte, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return Version{}, nil, err
	}
	if r.history == nil || r.history.path != relative {
		return Version{}, nil, ErrStale
	}
	item, ok := r.history.items[id]
	if !ok || !safePath(item.Path) {
		return Version{}, nil, ErrStale
	}
	limit := int64(vault.MaxText)
	if imagePath(item.Path) {
		limit = vault.MaxImage
	}
	raw, err := r.treeBytes(ctx, id, item.Path, limit)
	if err != nil || raw == nil {
		if err == nil {
			err = fs.ErrNotExist
		}
		return Version{}, nil, err
	}
	result := Version{Path: item.Path}
	if imagePath(item.Path) {
		asset, err := r.image(ctx, item.Path, raw)
		if err != nil {
			return Version{}, nil, err
		}
		result.Asset = &asset
	} else if displayText(raw) {
		result.Text = string(raw)
	} else {
		return Version{}, nil, vault.ErrUnsupported
	}
	return result, raw, nil
}
