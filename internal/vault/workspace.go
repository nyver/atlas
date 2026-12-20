package vault

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

var (
	ErrName            = errors.New("invalid name")
	ErrReadOnly        = errors.New("read only")
	ErrExceeded        = errors.New("limit exceeded")
	ErrStaleNode       = errors.New("stale node")
	ErrCursor          = errors.New("stale cursor")
	ErrUnsupported     = errors.New("unsupported file")
	ErrConflict        = errors.New("revision conflict")
	ErrUncertain       = errors.New("uncertain write")
	ErrNormalize       = errors.New("select line ending")
	ErrOperation       = errors.New("invalid operation")
	ErrRecycle         = errors.New("recycle failed")
	ErrUndoUnavailable = errors.New("undo unavailable")
	ErrUndoEmpty       = errors.New("nothing to undo")
)

const (
	MaxText     = 5 * 1024 * 1024
	MaxImage    = 25 * 1024 * 1024
	Attachments = "98 Вложения"
	tempPrefix  = ".atlas-save-"
)

type Node struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	ReadOnly bool   `json:"readOnly"`
	identity string
}

type DirectoryPage struct {
	Items      []Node `json:"items"`
	NextCursor string `json:"nextCursor"`
	Skipped    int    `json:"skipped"`
}

type cursor struct {
	dirID, after string
}

// Workspace belongs to one session. The caller serializes access and discards it on close.
type Workspace struct {
	RootPath, RootIdentity, RootID, VaultID, DataDir string
	nodes                                            map[string]Node
	byPath                                           map[string]string
	retired                                          map[string]string
	cursors                                          map[string]cursor
	operations                                       map[string]operation
	captures                                         map[string]capturePlan
	recovery                                         map[string]Recovery
	journal                                          []JournalEntry
	draftGenerations                                 map[string]string
	draftFloor                                       map[string]int
	replace                                          func(*platform.Directory, string, string, string) error
	beforeCreateDir                                  func(string) error
	beforePublish                                    func(string) error
	afterPublish                                     func(string) error
	savePhase                                        func(string)
	clock                                            func() time.Time
	refactorMu                                       sync.Mutex
	// Incoming supplies indexed backlinks of a moved path for link rewriting.
	// Nil disables rewriting (for example when the index is unavailable).
	Incoming func(relative string) ([]IncomingLink, error)
	// RefactorIndex supplies index-backed candidates for bulk refactoring.
	RefactorIndex RefactorIndex
}

func Open(root, vaultID, serviceDir string) (*Workspace, error) {
	dir, err := platform.OpenDirectory(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	w := &Workspace{
		RootPath: dir.Path, RootIdentity: dir.Info.ID, VaultID: vaultID, DataDir: serviceDir,
		nodes: make(map[string]Node), byPath: make(map[string]string), retired: make(map[string]string), cursors: make(map[string]cursor),
		operations: make(map[string]operation), captures: make(map[string]capturePlan), recovery: make(map[string]Recovery),
		draftGenerations: make(map[string]string), draftFloor: make(map[string]int),
		replace: (*platform.Directory).Replace, clock: time.Now,
	}
	w.RootID = w.register(".", dir.Info).ID
	return w, nil
}

func validName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") ||
		strings.ContainsAny(name, "<>:\"/\\|?*") || len(utf16.Encode([]rune(name))) > 255 {
		return false
	}
	for _, character := range name {
		if character < 32 {
			return false
		}
	}
	stem, _, _ := strings.Cut(strings.ToUpper(name), ".")
	stem = strings.TrimRight(stem, " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	runes := []rune(stem)
	return !(len(runes) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) &&
		strings.ContainsRune("0123456789¹²³", runes[3]))
}

func allowedName(name string) bool {
	key := strings.ToLower(name)
	return validName(name) &&
		!slices.Contains([]string{".git", ".obsidian", ".atlas", ".trash", "node_modules", "dist", "build", ".env", ".ssh", ".netrc", ".npmrc"}, key) &&
		!strings.HasPrefix(key, tempPrefix) && !strings.HasPrefix(key, ".env.") &&
		!slices.Contains([]string{".pem", ".key", ".pfx", ".p12"}, path.Ext(key))
}

func objectKind(relative string, data platform.Info) string {
	if data.Directory {
		return "directory"
	}
	switch strings.ToLower(path.Ext(relative)) {
	case ".md", ".markdown":
		return "note"
	case ".mmd", ".mermaid", ".puml", ".plantuml", ".base":
		return "source"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return "image"
	}
	return "unsupported"
}

func (w *Workspace) register(relative string, data platform.Info) Node {
	key := strings.ToLower(relative)
	id := w.byPath[key]
	if old, ok := w.nodes[id]; !ok || old.identity != data.ID {
		if ok && textNode(old) {
			if len(w.retired) >= 1000 {
				clear(w.retired)
			}
			w.retired[old.ID] = old.Path
		}
		delete(w.nodes, id)
		id = uuid.NewString()
		w.byPath[key] = id
	}
	node := Node{ID: id, Name: path.Base(relative), Path: relative, Kind: objectKind(relative, data),
		ReadOnly: data.ReadOnly || (!data.Directory && data.Links != 1), identity: data.ID}
	w.nodes[id] = node
	return node
}

func (w *Workspace) node(id string) (Node, error) {
	node, ok := w.nodes[id]
	if !ok {
		return Node{}, ErrStaleNode
	}
	return node, nil
}

func (w *Workspace) directory(relative string) (*platform.Directory, error) {
	dir, err := platform.OpenDirectory(w.RootPath)
	if err != nil {
		return nil, err
	}
	if dir.Info.ID != w.RootIdentity {
		dir.Close()
		return nil, platform.ErrBoundary
	}
	if relative == "." {
		return dir, nil
	}
	var current string
	for _, name := range strings.Split(relative, "/") {
		if !allowedName(name) {
			dir.Close()
			return nil, platform.ErrBoundary
		}
		current = path.Join(current, name)
		old := w.nodes[w.byPath[strings.ToLower(current)]]
		if err := dir.Descend(name, old.identity); err != nil {
			dir.Close()
			return nil, err
		}
		if old.ID == "" {
			w.register(current, dir.Info)
		}
	}
	return dir, nil
}

func (w *Workspace) List(ctx context.Context, id, token string, limit int) (DirectoryPage, error) {
	node, err := w.node(id)
	if err != nil || node.Kind != "directory" {
		return DirectoryPage{}, ErrStaleNode
	}
	if limit < 1 || limit > 200 {
		return DirectoryPage{}, ErrExceeded
	}
	dir, err := w.directory(node.Path)
	if err != nil {
		return DirectoryPage{}, err
	}
	defer dir.Close()
	entries, err := dir.Entries()
	if err != nil {
		return DirectoryPage{}, err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir() != entries[j].IsDir() {
			return entries[i].IsDir()
		}
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	start := 0
	if token != "" {
		state, ok := w.cursors[token]
		if !ok || state.dirID != id {
			return DirectoryPage{}, ErrCursor
		}
		at := slices.IndexFunc(entries, func(entry fs.DirEntry) bool { return entry.Name() == state.after })
		if at < 0 {
			return DirectoryPage{}, ErrCursor
		}
		start = at + 1
	}
	page := DirectoryPage{Items: []Node{}}
	for _, entry := range entries[start:] {
		if err := ctx.Err(); err != nil {
			return DirectoryPage{}, err
		}
		if !allowedName(entry.Name()) {
			continue
		}
		meta, err := dir.Stat(entry.Name())
		if err != nil {
			page.Skipped++
			continue
		}
		if len(page.Items) == limit {
			if len(w.cursors) >= 1000 {
				clear(w.cursors)
			}
			page.NextCursor = uuid.NewString()
			w.cursors[page.NextCursor] = cursor{id, page.Items[len(page.Items)-1].Name}
			break
		}
		page.Items = append(page.Items, w.register(path.Join(node.Path, entry.Name()), meta))
	}
	return page, nil
}

func (w *Workspace) Resolve(fromID, target string) (Node, error) {
	from, err := w.node(fromID)
	if err != nil || (from.Kind != "note" && from.Kind != "source") {
		return Node{}, ErrStaleNode
	}
	target, err = localTarget(target)
	if err != nil {
		return Node{}, err
	}
	if target == "" {
		return from, nil
	}
	return w.lookup(path.Join(path.Dir(from.Path), target))
}

func localTarget(target string) (string, error) {
	target, _, _ = strings.Cut(target, "#")
	target, err := url.PathUnescape(target)
	if err != nil || strings.ContainsAny(target, "\\:\x00?") || strings.HasPrefix(target, "/") {
		return "", platform.ErrBoundary
	}
	for _, name := range strings.Split(target, "/") {
		if target != "" && name != ".." && name != "." && !allowedName(name) {
			return "", platform.ErrBoundary
		}
	}
	return target, nil
}

// DiagramEngine identifies editable text formats that can also produce a preview.
func DiagramEngine(relative string) string {
	switch strings.ToLower(path.Ext(relative)) {
	case ".mmd", ".mermaid":
		return "mermaid"
	case ".puml", ".plantuml":
		return "plantuml"
	default:
		return ""
	}
}

func (w *Workspace) ResolveVisual(fromID, raw string, wiki bool) (Node, error) {
	from, err := w.node(fromID)
	if err != nil || (from.Kind != "note" && from.Kind != "source") {
		return Node{}, ErrStaleNode
	}
	if len(raw) > 4096 {
		return Node{}, ErrExceeded
	}
	target, err := localTarget(raw)
	if err != nil {
		return Node{}, err
	}
	if target == "" || (objectKind(target, platform.Info{}) != "image" && DiagramEngine(target) == "") {
		return Node{}, ErrUnsupported
	}
	current, err := w.lookup(from.Path)
	if err != nil {
		return Node{}, err
	}
	if current.ID != fromID {
		return Node{}, ErrStaleNode
	}
	adjacent := path.Join(path.Dir(from.Path), target)
	node, err := w.lookup(adjacent)
	if wiki && errors.Is(err, fs.ErrNotExist) && path.Clean(target) != adjacent && !strings.HasPrefix(path.Clean(target), "../") {
		node, err = w.lookup(path.Clean(target))
	}
	if err == nil && node.Kind != "image" && (node.Kind != "source" || DiagramEngine(node.Path) == "") {
		return Node{}, ErrUnsupported
	}
	return node, err
}

func (w *Workspace) lookup(relative string) (Node, error) {
	if relative == "." || relative == ".." || strings.HasPrefix(relative, "../") || strings.HasPrefix(relative, "/") || !allowedName(path.Base(relative)) {
		return Node{}, platform.ErrBoundary
	}
	dir, err := w.directory(path.Dir(relative))
	if err != nil {
		return Node{}, err
	}
	defer dir.Close()
	data, err := dir.Stat(path.Base(relative))
	if err != nil {
		return Node{}, err
	}
	return w.register(relative, data), nil
}

func (w *Workspace) InitialNote(ctx context.Context) string {
	for _, name := range []string{"00 Главная.md", "README.md"} {
		if node, err := w.lookup(name); err == nil && node.Kind == "note" {
			return node.ID
		}
	}
	// Keep opening bounded. The user can reach deeper folders through the tree.
	dirs := []string{w.RootID}
	for inspected := 0; len(dirs) > 0 && inspected < 32; inspected++ {
		dir := dirs[0]
		dirs = dirs[1:]
		page, err := w.List(ctx, dir, "", 200)
		if err != nil {
			continue
		}
		for _, node := range page.Items {
			switch node.Kind {
			case "note":
				return node.ID
			case "directory":
				dirs = append(dirs, node.ID)
			}
		}
	}
	return ""
}

// Overlaps uses Windows case-insensitive paths after the root was opened without reparses.
func Overlaps(a, b string) bool {
	a = strings.TrimRight(strings.ToLower(filepath.Clean(a)), "\\")
	b = strings.TrimRight(strings.ToLower(filepath.Clean(b)), "\\")
	return a == b || strings.HasPrefix(a, b+"\\") || strings.HasPrefix(b, a+"\\")
}
