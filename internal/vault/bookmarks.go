package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	documents "atlas/internal/document"
	"github.com/google/uuid"
)

const (
	bookmarkVersion = 1
	maxBookmarks    = 1000
)

var (
	ErrBookmark        = errors.New("bookmark invalid")
	ErrBookmarkStale   = errors.New("bookmark revision is stale")
	ErrBookmarkMissing = errors.New("bookmark not found")
)

type Bookmark struct {
	ID          string   `json:"id"`
	Path        string   `json:"path"`
	Kind        string   `json:"kind"`
	Line        int      `json:"line,omitempty"`
	Heading     string   `json:"heading,omitempty"`
	HeadingPath []string `json:"headingPath,omitempty"`
	Context     string   `json:"context,omitempty"`
	Revision    string   `json:"revision,omitempty"`
}

type BookmarkView struct {
	Bookmark
	FileID         string `json:"fileId,omitempty"`
	State          string `json:"state"` // resolved, missing, ambiguous, file_missing
	CurrentLine    int    `json:"currentLine"`
	Excerpt        string `json:"excerpt,omitempty"`
	CandidateLines []int  `json:"candidateLines,omitempty"`
}

type BookmarkCatalog struct {
	Revision  string         `json:"revision"`
	Bookmarks []BookmarkView `json:"bookmarks"`
}

type BookmarkInput struct {
	FileID string `json:"fileId"`
	Kind   string `json:"kind"`
	Line   int    `json:"line"`
}

type bookmarkFile struct {
	Version   int        `json:"schemaVersion"`
	Revision  string     `json:"revision"`
	Bookmarks []Bookmark `json:"bookmarks"`
}

func emptyBookmarkCatalog() BookmarkCatalog {
	return BookmarkCatalog{Bookmarks: []BookmarkView{}}
}

func (w *Workspace) readBookmarkFile() (bookmarkFile, error) {
	filename := filepath.Join(w.DataDir, "bookmarks.json")
	var file bookmarkFile
	err := ReadJSON(filename, &file)
	if errors.Is(err, fs.ErrNotExist) {
		return bookmarkFile{Version: bookmarkVersion, Revision: "", Bookmarks: []Bookmark{}}, nil
	}
	if err != nil || file.Version != bookmarkVersion || len(file.Bookmarks) > maxBookmarks {
		return bookmarkFile{}, ErrBookmark
	}
	if file.Bookmarks == nil {
		file.Bookmarks = []Bookmark{}
	}
	seen := map[string]bool{}
	for _, bookmark := range file.Bookmarks {
		if !validBookmark(bookmark) || seen[bookmark.ID] {
			return bookmarkFile{}, ErrBookmark
		}
		seen[bookmark.ID] = true
	}
	return file, nil
}

func validBookmark(bookmark Bookmark) bool {
	id, err := uuid.Parse(bookmark.ID)
	if err != nil || id == uuid.Nil || id.String() != bookmark.ID {
		return false
	}
	if path.Clean(bookmark.Path) != bookmark.Path || bookmark.Path == "." ||
		!IndexPathAllowed(bookmark.Path) || documents.Kind(bookmark.Path) != "md" {
		return false
	}
	switch bookmark.Kind {
	case "line":
		if bookmark.Line < 1 || bookmark.Line > MaxText || bookmark.Context == "" {
			return false
		}
	case "heading":
		if bookmark.Line < 1 || bookmark.Line > MaxText || strings.TrimSpace(bookmark.Heading) == "" ||
			len(bookmark.HeadingPath) == 0 || len(bookmark.HeadingPath) > 64 {
			return false
		}
		for _, title := range bookmark.HeadingPath {
			if strings.TrimSpace(title) == "" || len([]rune(title)) > 500 {
				return false
			}
		}
	default:
		return false
	}
	return true
}

func (w *Workspace) writeBookmarkFile(file bookmarkFile) error {
	file.Version = bookmarkVersion
	if file.Bookmarks == nil {
		file.Bookmarks = []Bookmark{}
	}
	return WriteJSON(filepath.Join(w.DataDir, "bookmarks.json"), file)
}

func bookmarkDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func bookmarkLines(text string) []string {
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
}

func lineContext(lines []string, line int) string {
	index := line - 1
	if index < 0 || index >= len(lines) {
		return ""
	}
	lo := index - 1
	if lo < 0 {
		lo = 0
	}
	hi := index + 1
	if hi >= len(lines) {
		hi = len(lines) - 1
	}
	parts := make([]string, 0, hi-lo+1)
	for i := lo; i <= hi; i++ {
		parts = append(parts, strings.TrimSpace(lines[i]))
	}
	return bookmarkDigest(strings.Join(parts, "\n"))
}

type headingInfo struct {
	Title string
	Level int
	Line  int
	Path  []string
}

func headingTrail(headings []documents.Heading) []headingInfo {
	stack := []documents.Heading{}
	result := make([]headingInfo, 0, len(headings))
	for _, heading := range headings {
		for len(stack) > 0 && stack[len(stack)-1].Level >= heading.Level {
			stack = stack[:len(stack)-1]
		}
		stack = append(stack, heading)
		trail := make([]string, len(stack))
		for index, item := range stack {
			trail[index] = item.Title
		}
		result = append(result, headingInfo{Title: heading.Title, Level: heading.Level, Line: heading.Line, Path: trail})
	}
	return result
}

func parsedHeadings(node Node, text string) []headingInfo {
	snapshot := documents.Parse(node.Path, "md", []byte(text))
	return headingTrail(snapshot.Headings)
}

func headingAtOrBefore(headings []headingInfo, line int) (headingInfo, bool) {
	var found headingInfo
	ok := false
	for _, heading := range headings {
		if heading.Line > line {
			break
		}
		found = heading
		ok = true
	}
	return found, ok
}

func (w *Workspace) newBookmark(node Node, input BookmarkInput) (Bookmark, error) {
	if input.Kind != "line" && input.Kind != "heading" {
		return Bookmark{}, ErrBookmark
	}
	doc, err := w.Read(node.ID)
	if err != nil {
		return Bookmark{}, err
	}
	lines := bookmarkLines(doc.Text)
	line := input.Line
	if line < 1 || line > len(lines) {
		return Bookmark{}, ErrBookmark
	}
	bookmark := Bookmark{ID: uuid.NewString(), Path: node.Path, Kind: input.Kind, Revision: doc.Revision}
	if input.Kind == "line" {
		bookmark.Line = line
		bookmark.Context = lineContext(lines, line)
		return bookmark, nil
	}
	heading, ok := headingAtOrBefore(parsedHeadings(node, doc.Text), line)
	if !ok {
		return Bookmark{}, ErrBookmark
	}
	bookmark.Line = heading.Line
	bookmark.Heading = heading.Title
	bookmark.HeadingPath = append([]string(nil), heading.Path...)
	bookmark.Context = bookmarkDigest(strings.Join(heading.Path, "\x00"))
	return bookmark, nil
}

func resolveBookmark(bookmark Bookmark, node Node, doc Document, headings []headingInfo) (BookmarkView, *Bookmark) {
	view := BookmarkView{Bookmark: bookmark, CurrentLine: bookmark.Line}
	lines := bookmarkLines(doc.Text)
	switch bookmark.Kind {
	case "line":
		sameRevision := bookmark.Revision == doc.Revision
		if sameRevision && bookmark.Line >= 1 && bookmark.Line <= len(lines) &&
			lineContext(lines, bookmark.Line) == bookmark.Context {
			view.State = "resolved"
			view.CurrentLine = bookmark.Line
			view.Line = bookmark.Line
			view.Excerpt = strings.TrimSpace(lines[bookmark.Line-1])
			return view, nil
		}
		var matches []int
		for line := 1; line <= len(lines); line++ {
			if lineContext(lines, line) == bookmark.Context {
				matches = append(matches, line)
			}
		}
		switch len(matches) {
		case 0:
			view.State = "missing"
		case 1:
			view.State = "resolved"
			view.CurrentLine = matches[0]
			view.Line = matches[0]
			view.Excerpt = strings.TrimSpace(lines[matches[0]-1])
			updated := bookmark
			updated.Line = matches[0]
			updated.Context = lineContext(lines, matches[0])
			updated.Revision = doc.Revision
			view.Revision = updated.Revision
			return view, &updated
		default:
			view.State = "ambiguous"
			view.CandidateLines = matches
		}
	case "heading":
		var matches []headingInfo
		titleMatches := 0
		for _, heading := range headings {
			if heading.Title != bookmark.Heading {
				continue
			}
			titleMatches++
			if slices.Equal(heading.Path, bookmark.HeadingPath) {
				matches = append(matches, heading)
			}
		}
		if bookmark.Revision == doc.Revision && len(matches) == 1 && matches[0].Line == bookmark.Line {
			heading := matches[0]
			view.State = "resolved"
			view.CurrentLine = heading.Line
			view.Line = heading.Line
			if heading.Line >= 1 && heading.Line <= len(lines) {
				view.Excerpt = strings.TrimSpace(lines[heading.Line-1])
			}
			return view, nil
		}
		if len(matches) == 1 {
			heading := matches[0]
			view.State = "resolved"
			view.CurrentLine = heading.Line
			view.Line = heading.Line
			view.HeadingPath = append([]string(nil), heading.Path...)
			if heading.Line < len(lines)+1 {
				view.Excerpt = strings.TrimSpace(lines[heading.Line-1])
			}
			if view.Revision != doc.Revision || bookmark.Line != heading.Line {
				updated := bookmark
				updated.Line = heading.Line
				updated.Revision = doc.Revision
				view.Revision = updated.Revision
				view.Bookmark = updated
				return view, &updated
			}
			return view, nil
		}
		if len(matches) > 1 || titleMatches > 1 {
			view.State = "ambiguous"
			for _, heading := range matches {
				view.CandidateLines = append(view.CandidateLines, heading.Line)
			}
			if len(view.CandidateLines) == 0 {
				for _, heading := range headings {
					if heading.Title == bookmark.Heading {
						view.CandidateLines = append(view.CandidateLines, heading.Line)
					}
				}
			}
		} else {
			view.State = "missing"
		}
	}
	return view, nil
}

func (w *Workspace) resolveBookmarkCatalog(file *bookmarkFile) BookmarkCatalog {
	catalog := BookmarkCatalog{Revision: file.Revision, Bookmarks: make([]BookmarkView, 0, len(file.Bookmarks))}
	docs := map[string]Document{}
	nodes := map[string]Node{}
	changed := false
	for index, bookmark := range file.Bookmarks {
		node, err := w.lookup(bookmark.Path)
		if err != nil || node.Kind != "note" {
			catalog.Bookmarks = append(catalog.Bookmarks, BookmarkView{Bookmark: bookmark, State: "file_missing"})
			continue
		}
		doc, ok := docs[node.Path]
		if !ok {
			read, readErr := w.Read(node.ID)
			if readErr != nil {
				catalog.Bookmarks = append(catalog.Bookmarks, BookmarkView{Bookmark: bookmark, State: "file_missing"})
				continue
			}
			docs[node.Path] = read
			nodes[node.Path] = node
			doc = read
		}
		headings := parsedHeadings(nodes[node.Path], doc.Text)
		view, updated := resolveBookmark(bookmark, nodes[node.Path], doc, headings)
		view.FileID = node.ID
		catalog.Bookmarks = append(catalog.Bookmarks, view)
		if updated != nil && !bookmarksEqual(*updated, bookmark) {
			file.Bookmarks[index] = *updated
			changed = true
		}
	}
	if changed {
		file.Revision = uuid.NewString()
		_ = w.writeBookmarkFile(*file)
		catalog.Revision = file.Revision
		for index := range catalog.Bookmarks {
			if index < len(file.Bookmarks) && catalog.Bookmarks[index].ID == file.Bookmarks[index].ID {
				catalog.Bookmarks[index].Bookmark = file.Bookmarks[index]
			}
		}
	}
	return catalog
}

func bookmarksEqual(left, right Bookmark) bool {
	return left.ID == right.ID && left.Path == right.Path && left.Kind == right.Kind &&
		left.Line == right.Line && left.Heading == right.Heading && left.Context == right.Context &&
		left.Revision == right.Revision && slices.Equal(left.HeadingPath, right.HeadingPath)
}

func (w *Workspace) Bookmarks() (BookmarkCatalog, error) {
	w.bookmarkMu.Lock()
	defer w.bookmarkMu.Unlock()
	file, err := w.readBookmarkFile()
	if err != nil {
		return emptyBookmarkCatalog(), err
	}
	catalog := w.resolveBookmarkCatalog(&file)
	return catalog, nil
}

func (w *Workspace) AddBookmark(input BookmarkInput, expectedRevision string) (BookmarkCatalog, error) {
	w.bookmarkMu.Lock()
	defer w.bookmarkMu.Unlock()
	file, err := w.readBookmarkFile()
	if err != nil {
		return emptyBookmarkCatalog(), err
	}
	if expectedRevision != file.Revision {
		return emptyBookmarkCatalog(), ErrBookmarkStale
	}
	if len(file.Bookmarks) >= maxBookmarks {
		return emptyBookmarkCatalog(), ErrExceeded
	}
	node, err := w.node(input.FileID)
	if err != nil || node.Kind != "note" {
		return emptyBookmarkCatalog(), ErrBookmark
	}
	bookmark, err := w.newBookmark(node, input)
	if err != nil {
		return emptyBookmarkCatalog(), err
	}
	file.Bookmarks = append(file.Bookmarks, bookmark)
	file.Revision = uuid.NewString()
	if err := w.writeBookmarkFile(file); err != nil {
		return emptyBookmarkCatalog(), err
	}
	catalog := w.resolveBookmarkCatalog(&file)
	return catalog, nil
}

func (w *Workspace) RemoveBookmark(id, expectedRevision string) (BookmarkCatalog, error) {
	w.bookmarkMu.Lock()
	defer w.bookmarkMu.Unlock()
	file, err := w.readBookmarkFile()
	if err != nil {
		return emptyBookmarkCatalog(), err
	}
	if expectedRevision != file.Revision {
		return emptyBookmarkCatalog(), ErrBookmarkStale
	}
	index := slices.IndexFunc(file.Bookmarks, func(bookmark Bookmark) bool { return bookmark.ID == id })
	if index < 0 {
		return emptyBookmarkCatalog(), ErrBookmarkMissing
	}
	file.Bookmarks = append(file.Bookmarks[:index], file.Bookmarks[index+1:]...)
	file.Revision = uuid.NewString()
	if err := w.writeBookmarkFile(file); err != nil {
		return emptyBookmarkCatalog(), err
	}
	return w.resolveBookmarkCatalog(&file), nil
}

func (w *Workspace) RebindBookmark(id string, input BookmarkInput, expectedRevision string) (BookmarkCatalog, error) {
	w.bookmarkMu.Lock()
	defer w.bookmarkMu.Unlock()
	file, err := w.readBookmarkFile()
	if err != nil {
		return emptyBookmarkCatalog(), err
	}
	if expectedRevision != file.Revision {
		return emptyBookmarkCatalog(), ErrBookmarkStale
	}
	index := slices.IndexFunc(file.Bookmarks, func(bookmark Bookmark) bool { return bookmark.ID == id })
	if index < 0 {
		return emptyBookmarkCatalog(), ErrBookmarkMissing
	}
	node, err := w.node(input.FileID)
	if err != nil || node.Kind != "note" {
		return emptyBookmarkCatalog(), ErrBookmark
	}
	bookmark, err := w.newBookmark(node, input)
	if err != nil {
		return emptyBookmarkCatalog(), err
	}
	bookmark.ID = id
	file.Bookmarks[index] = bookmark
	file.Revision = uuid.NewString()
	if err := w.writeBookmarkFile(file); err != nil {
		return emptyBookmarkCatalog(), err
	}
	return w.resolveBookmarkCatalog(&file), nil
}

// rewriteBookmarkPaths runs after a successful rename or move and after its
// undo, keeping bookmarks attached to the same relative document paths.
func (w *Workspace) rewriteBookmarkPaths(oldPath, newPath string) {
	w.bookmarkMu.Lock()
	defer w.bookmarkMu.Unlock()
	file, err := w.readBookmarkFile()
	if err != nil || len(file.Bookmarks) == 0 {
		return
	}
	oldPrefix := strings.ToLower(strings.TrimRight(oldPath, "/"))
	changed := false
	for index := range file.Bookmarks {
		lower := strings.ToLower(file.Bookmarks[index].Path)
		if lower == oldPrefix {
			file.Bookmarks[index].Path = newPath
			changed = true
		} else if strings.HasPrefix(lower, oldPrefix+"/") {
			file.Bookmarks[index].Path = newPath + file.Bookmarks[index].Path[len(oldPath):]
			changed = true
		}
	}
	if changed {
		file.Revision = uuid.NewString()
		_ = w.writeBookmarkFile(file)
	}
}

// MarshalJSON keeps the empty bookmark list stable for older readers.
func (c BookmarkCatalog) MarshalJSON() ([]byte, error) {
	type alias BookmarkCatalog
	if c.Bookmarks == nil {
		c.Bookmarks = []BookmarkView{}
	}
	return json.Marshal(alias(c))
}
