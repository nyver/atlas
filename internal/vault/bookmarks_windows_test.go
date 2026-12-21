package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func bookmarkWorkspace(t *testing.T, text string) (*Workspace, Node) {
	t.Helper()
	return workspaceFile(t, "Заметка.md", text)
}

func findBookmark(t *testing.T, catalog BookmarkCatalog, kind string) BookmarkView {
	t.Helper()
	for _, bookmark := range catalog.Bookmarks {
		if bookmark.Kind == kind {
			return bookmark
		}
	}
	t.Fatalf("bookmark %s not found in %+v", kind, catalog.Bookmarks)
	return BookmarkView{}
}

func TestBookmarksPersistShiftMoveUndoAndRemove(t *testing.T) {
	original := "# Title\n\nIntro\nline target\n\n## Section\nbody\n"
	w, note := bookmarkWorkspace(t, original)
	catalog, err := w.Bookmarks()
	if err != nil || catalog.Revision != "" || len(catalog.Bookmarks) != 0 {
		t.Fatalf("initial catalog: %+v %v", catalog, err)
	}
	catalog, err = w.AddBookmark(BookmarkInput{FileID: note.ID, Kind: "line", Line: 4}, catalog.Revision)
	if err != nil {
		t.Fatal(err)
	}
	lineBookmark := findBookmark(t, catalog, "line")
	if lineBookmark.State != "resolved" || lineBookmark.Line != 4 || lineBookmark.Excerpt != "line target" {
		t.Fatalf("line bookmark: %+v", lineBookmark)
	}
	if _, err := w.AddBookmark(BookmarkInput{FileID: note.ID, Kind: "line", Line: 4}, "stale"); !errors.Is(err, ErrBookmarkStale) {
		t.Fatalf("stale add accepted: %v", err)
	}
	catalog, err = w.AddBookmark(BookmarkInput{FileID: note.ID, Kind: "heading", Line: 7}, catalog.Revision)
	if err != nil {
		t.Fatal(err)
	}
	headingBookmark := findBookmark(t, catalog, "heading")
	if headingBookmark.State != "resolved" || headingBookmark.Heading != "Section" || headingBookmark.Line != 6 ||
		len(headingBookmark.HeadingPath) != 2 || headingBookmark.HeadingPath[0] != "Title" {
		t.Fatalf("heading bookmark: %+v", headingBookmark)
	}
	// Restart reads the same resolved positions from the profile.
	reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := reopened.Bookmarks()
	if err != nil || len(reloaded.Bookmarks) != 2 || reloaded.Revision != catalog.Revision ||
		findBookmark(t, reloaded, "line").Line != 4 || findBookmark(t, reloaded, "heading").Line != 6 {
		t.Fatalf("restart bookmarks: %+v %v", reloaded, err)
	}
	// Inserting two lines above shifts both bookmarks, including heading positions.
	putFile(t, filepath.Join(w.RootPath, note.Path), "new one\nnew two\n"+original)
	shifted, err := w.Bookmarks()
	if err != nil {
		t.Fatal(err)
	}
	if shifted.Revision == catalog.Revision {
		t.Fatal("position repair did not update the catalog revision")
	}
	if line := findBookmark(t, shifted, "line"); line.State != "resolved" || line.Line != 6 || line.CurrentLine != 6 {
		t.Fatalf("shifted line bookmark: %+v", line)
	}
	if heading := findBookmark(t, shifted, "heading"); heading.State != "resolved" || heading.Line != 8 {
		t.Fatalf("shifted heading bookmark: %+v", heading)
	}
	// Moving the note inside the vault rewrites bookmark paths; undo restores them.
	if err := os.MkdirAll(filepath.Join(w.RootPath, "Folder"), 0700); err != nil {
		t.Fatal(err)
	}
	folder, err := w.lookup("Folder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Move(t.Context(), MoveInput{NodeID: note.ID, TargetDirID: folder.ID, OperationID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	moved, err := w.Bookmarks()
	if err != nil {
		t.Fatal(err)
	}
	for _, bookmark := range moved.Bookmarks {
		if bookmark.Path != "Folder/Заметка.md" || bookmark.State != "resolved" {
			t.Fatalf("moved bookmark path: %+v", bookmark)
		}
	}
	if _, err := w.UndoLast(t.Context(), UndoInput{}); err != nil {
		t.Fatal(err)
	}
	restored, err := w.Bookmarks()
	if err != nil {
		t.Fatal(err)
	}
	for _, bookmark := range restored.Bookmarks {
		if bookmark.Path != "Заметка.md" || bookmark.State != "resolved" {
			t.Fatalf("undo bookmark path: %+v", bookmark)
		}
	}
	if _, err := w.RemoveBookmark(findBookmark(t, restored, "line").ID, restored.Revision); err != nil {
		t.Fatal(err)
	}
	afterRemove, err := w.Bookmarks()
	if err != nil || len(afterRemove.Bookmarks) != 1 || afterRemove.Bookmarks[0].Kind != "heading" {
		t.Fatalf("remove bookmark: %+v %v", afterRemove, err)
	}
	if _, err := w.RemoveBookmark("missing", afterRemove.Revision); !errors.Is(err, ErrBookmarkMissing) {
		t.Fatalf("missing bookmark remove: %v", err)
	}
}

func TestBookmarksAmbiguousMissingAndRebind(t *testing.T) {
	w, note := bookmarkWorkspace(t, "# A\nB\nC\n")
	catalog, err := w.AddBookmark(BookmarkInput{FileID: note.ID, Kind: "line", Line: 2}, "")
	if err != nil {
		t.Fatal(err)
	}
	bookmark := findBookmark(t, catalog, "line")
	putFile(t, filepath.Join(w.RootPath, note.Path), "# A\nB\nC\n# A\nB\nC\n")
	ambiguous, err := w.Bookmarks()
	if err != nil {
		t.Fatal(err)
	}
	state := findBookmark(t, ambiguous, "line")
	if state.State != "ambiguous" || len(state.CandidateLines) != 2 {
		t.Fatalf("ambiguous bookmark: %+v", state)
	}
	if _, err := w.RebindBookmark(bookmark.ID, BookmarkInput{FileID: note.ID, Kind: "line", Line: 5}, ambiguous.Revision); err != nil {
		t.Fatal(err)
	}
	rebound, err := w.Bookmarks()
	if err != nil {
		t.Fatal(err)
	}
	if state := findBookmark(t, rebound, "line"); state.State != "resolved" || state.Line != 5 || state.Path != "Заметка.md" {
		t.Fatalf("rebound bookmark: %+v", state)
	}
	if err := os.Remove(filepath.Join(w.RootPath, note.Path)); err != nil {
		t.Fatal(err)
	}
	missing, err := w.Bookmarks()
	if err != nil {
		t.Fatal(err)
	}
	if state := findBookmark(t, missing, "line"); state.State != "file_missing" {
		t.Fatalf("missing file bookmark: %+v", state)
	}
}
