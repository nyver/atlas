package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNotesSettingsProfilesDefaultsAndValidation(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	legacy := `{"schemaVersion":1,"assistant":{"mode":"LOCAL_ONLY"},"renderers":{"mode":"bundled"}}`
	putFile(t, filepath.Join(first, "config.json"), legacy)

	got, err := ReadNotesSettings(first)
	if err != nil || got != DefaultNotesSettings() {
		t.Fatalf("legacy defaults: %+v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(second, "config.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading created profile config: %v", err)
	}
	secondDefaults, err := ReadNotesSettings(second)
	if err != nil || secondDefaults != DefaultNotesSettings() {
		t.Fatalf("second profile defaults: %+v, %v", secondDefaults, err)
	}

	custom := NotesSettings{
		DailyMask: "Dnevnik/YYYY-MM-DD.md", DailyTemplate: "Day.md",
		CaptureDestination: CaptureToday, Hotkey: "Ctrl+Alt+Shift+N",
	}
	if err := WriteNotesSettings(first, custom); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	got, err = ReadNotesSettings(first)
	if err != nil || got != custom {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
	fields, err := ReadConfig(first)
	if err != nil || string(fields["assistant"]) != `{"mode":"LOCAL_ONLY"}` ||
		string(fields["renderers"]) != `{"mode":"bundled"}` {
		t.Fatalf("other profile sections changed: %+v, %v", fields, err)
	}
	other, err := ReadNotesSettings(second)
	if err != nil || other != DefaultNotesSettings() {
		t.Fatalf("second profile was modified: %+v, %v", other, err)
	}

	invalid := []NotesSettings{
		{DailyMask: "../YYYY-MM-DD.md", CaptureDestination: CaptureInbox},
		{DailyMask: DefaultDailyMask, CaptureDestination: "elsewhere"},
		{DailyMask: DefaultDailyMask, CaptureDestination: CaptureInbox, DailyTemplate: "../ADR.md"},
		{DailyMask: DefaultDailyMask, CaptureDestination: CaptureInbox, DailyTemplate: "ADR.txt"},
		{DailyMask: DefaultDailyMask, CaptureDestination: CaptureInbox, Hotkey: "Ctrl+Ctrl+N"},
		{DailyMask: DefaultDailyMask, CaptureDestination: CaptureInbox, Hotkey: "N"},
	}
	for _, settings := range invalid {
		if err := WriteNotesSettings(second, settings); !errors.Is(err, ErrConfig) {
			t.Fatalf("invalid settings %+v accepted: %v", settings, err)
		}
	}
	if got, err := ReadNotesSettings(second); err != nil || got != DefaultNotesSettings() {
		t.Fatalf("invalid write changed profile: %+v, %v", got, err)
	}
	for name, raw := range map[string]string{
		"bad mask":        `{"schemaVersion":1,"notes":{"dailyMask":"Daily/YYYY-MM.md","captureDestination":"inbox"}}`,
		"bad destination": `{"schemaVersion":1,"notes":{"dailyMask":"Daily/YYYY/MM/YYYY-MM-DD.md","captureDestination":"other"}}`,
		"bad hotkey":      `{"schemaVersion":1,"notes":{"dailyMask":"Daily/YYYY/MM/YYYY-MM-DD.md","captureDestination":"inbox","hotkey":"Ctrl+"}}`,
		"bad template":    `{"schemaVersion":1,"notes":{"dailyMask":"Daily/YYYY/MM/YYYY-MM-DD.md","captureDestination":"inbox","dailyTemplate":"../ADR.md"}}`,
		"bad json":        `{"schemaVersion":1,"notes":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			putFile(t, filepath.Join(directory, "config.json"), raw)
			if _, err := ReadNotesSettings(directory); !errors.Is(err, ErrConfig) {
				t.Fatalf("invalid profile accepted: %v", err)
			}
		})
	}
}
