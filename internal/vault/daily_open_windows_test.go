package vault

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOpenDailyCreatesReusesAndFollowsLocalDate(t *testing.T) {
	w, _ := workspace(t, "base")
	w.clock = func() time.Time {
		return time.Date(2028, 2, 29, 8, 0, 0, 0, time.Local)
	}
	first := openDaily(t, w, uuid.NewString(), nil)
	if !first.Created || first.Node.Path != "Daily/2028/02/2028-02-29.md" || first.Revision != revision(nil) {
		t.Fatalf("first daily note: %+v", first)
	}
	if got := readDisk(t, w, first.Node); got != "" {
		t.Fatalf("new daily note not empty: %q", got)
	}
	replay := openDaily(t, w, uuid.NewString(), nil)
	if replay.Created || replay.Node.ID != first.Node.ID || replay.Node.Path != first.Node.Path {
		t.Fatalf("repeat open: %+v", replay)
	}
	putFile(t, filepath.Join(w.RootPath, first.Node.Path), "ручная правка")
	again := openDaily(t, w, uuid.NewString(), nil)
	if again.Created || again.Revision != revision([]byte("ручная правка")) || readDisk(t, w, again.Node) != "ручная правка" {
		t.Fatalf("existing daily note was overwritten: %+v", again)
	}
	w.clock = func() time.Time {
		return time.Date(2028, 3, 1, 0, 0, 0, 0, time.Local)
	}
	next := openDaily(t, w, uuid.NewString(), nil)
	if !next.Created || next.Node.Path != "Daily/2028/03/2028-03-01.md" {
		t.Fatalf("next local day: %+v", next)
	}
	if got := readDisk(t, w, first.Node); got != "ручная правка" {
		t.Fatalf("previous daily note changed: %q", got)
	}

	w.clock = func() time.Time {
		return time.Date(2027, 1, 3, 0, 30, 0, 0, time.FixedZone("local", 3*3600))
	}
	localMidnight := openDaily(t, w, uuid.NewString(), nil)
	if localMidnight.Node.Path != "Daily/2027/01/2027-01-03.md" {
		t.Fatalf("local midnight path: %+v", localMidnight)
	}
}

func openDaily(t *testing.T, w *Workspace, operationID string, guard func() error) NoteResult {
	t.Helper()
	result, err := w.OpenDaily(t.Context(), OpenDailyInput{OperationID: operationID}, guard)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestOpenDailyTemplateMissingAndManualVariables(t *testing.T) {
	w, _ := workspace(t, "base")
	settings := DefaultNotesSettings()
	settings.DailyTemplate = "Day.md"
	if err := WriteNotesSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	w.clock = func() time.Time {
		return time.Date(2028, 2, 29, 0, 0, 0, 0, time.Local)
	}
	// Missing template does not create directories or a file.
	opAbsent := uuid.NewString()
	if _, err := w.OpenDaily(t.Context(), OpenDailyInput{OperationID: opAbsent}, nil); !errors.Is(err, ErrTemplate) {
		t.Fatalf("missing daily template accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Daily")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing daily template created directories: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(w.RootPath, "Templates"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w.RootPath, "Templates", "Day.md"), "# {{date}}\n{{name}}\n{{folder}}\n")
	created := openDaily(t, w, uuid.NewString(), nil)
	if !created.Created || created.Node.Path != "Daily/2028/02/2028-02-29.md" ||
		readDisk(t, w, created.Node) != "# 2028-02-29\n2028-02-29\nDaily/2028/02\n" {
		t.Fatalf("daily template result: %+v, %q", created, readDisk(t, w, created.Node))
	}
	// Removing the template still opens the existing note for the same day.
	if err := os.Remove(filepath.Join(w.RootPath, "Templates", "Day.md")); err != nil {
		t.Fatal(err)
	}
	existing := openDaily(t, w, uuid.NewString(), nil)
	if existing.Created || existing.Node.ID != created.Node.ID ||
		readDisk(t, w, existing.Node) != "# 2028-02-29\n2028-02-29\nDaily/2028/02\n" {
		t.Fatalf("existing daily note did not open after template removal: %+v", existing)
	}
	// A new day with the missing template reports the reason without an empty file.
	w.clock = func() time.Time {
		return time.Date(2028, 3, 1, 0, 0, 0, 0, time.Local)
	}
	if _, err := w.OpenDaily(t.Context(), OpenDailyInput{OperationID: uuid.NewString()}, nil); !errors.Is(err, ErrTemplate) {
		t.Fatalf("new day with missing template accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Daily", "2028", "03")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing template created next directory: %v", err)
	}

	// A manually configured daily template with selection/YAML fields is refused.
	if err := os.MkdirAll(filepath.Join(w.RootPath, "Daily", "2028", "03"), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(w.RootPath, "Daily", "2028", "03", "2028-03-01.md"), "существующая")
	putFile(t, filepath.Join(w.RootPath, "Templates", "Manual.md"), "# {{name}}\n\n{{selection}}\n")
	settings.DailyTemplate = "Manual.md"
	if err := WriteNotesSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	existing = openDaily(t, w, uuid.NewString(), nil)
	if existing.Created || readDisk(t, w, existing.Node) != "существующая" {
		t.Fatalf("existing note blocked by manual daily template: %+v", existing)
	}
	// Delete the existing note and move to a new day: manual template must fail cleanly.
	if err := os.Remove(filepath.Join(w.RootPath, "Daily", "2028", "03", "2028-03-01.md")); err != nil {
		t.Fatal(err)
	}
	settings.DailyMask = "Other/YYYY/MM/YYYY-MM-DD.md"
	if err := WriteNotesSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	if _, err := w.OpenDaily(t.Context(), OpenDailyInput{OperationID: uuid.NewString()}, nil); !errors.Is(err, ErrTemplateManual) {
		t.Fatalf("manual daily template accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Other")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("manual daily template created directories: %v", err)
	}
}

func TestOpenDailyRaceAndReadOnlyExisting(t *testing.T) {
	w, _ := workspace(t, "base")
	w.clock = func() time.Time {
		return time.Date(2027, 5, 6, 12, 0, 0, 0, time.Local)
	}
	settings := DefaultNotesSettings()
	settings.DailyMask = "Notes/YYYY-MM-DD.md"
	if err := WriteNotesSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	expected := "Notes/2027-05-06.md"
	raced := false
	w.beforePublish = func(relative string) error {
		if relative == expected && !raced {
			raced = true
			putFile(t, filepath.Join(w.RootPath, expected), "внешний файл")
		}
		return nil
	}
	result := openDaily(t, w, uuid.NewString(), nil)
	if result.Created || result.Node.Path != expected || result.Revision != revision([]byte("внешний файл")) ||
		readDisk(t, w, result.Node) != "внешний файл" {
		t.Fatalf("creation race result: %+v", result)
	}
	w.beforePublish = nil

	guardCalls := 0
	existing := openDaily(t, w, uuid.NewString(), func() error {
		guardCalls++
		return errors.New("read only")
	})
	if existing.Created || guardCalls != 0 || readDisk(t, w, existing.Node) != "внешний файл" {
		t.Fatalf("read-only existing open: %+v, guard=%d", existing, guardCalls)
	}
	settings.DailyMask = "Fresh/YYYY-MM-DD.md"
	if err := WriteNotesSettings(w.DataDir, settings); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("read only")
	if _, err := w.OpenDaily(t.Context(), OpenDailyInput{OperationID: uuid.NewString()}, func() error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("read-only creation accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Fresh")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("read-only creation changed vault: %v", err)
	}
	created := openDaily(t, w, uuid.NewString(), nil)
	if !created.Created || created.Node.Path != "Fresh/2027-05-06.md" {
		t.Fatalf("creation after read-only: %+v", created)
	}
	entries, err := os.ReadDir(w.RootPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), tempPrefix) {
			t.Fatalf("temporary file remains: %s", entry.Name())
		}
	}
}
