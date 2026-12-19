package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAutoSaveSettingsCompatibilityAndBounds(t *testing.T) {
	home := t.TempDir()
	legacy := `{"schemaVersion":1,"assistant":{"mode":"LOCAL_ONLY"},"renderers":{"mode":"bundled"}}`
	putFile(t, filepath.Join(home, "config.json"), legacy)
	settings, err := ReadAutoSaveSettings(home)
	if err != nil || settings != (AutoSaveSettings{Enabled: false, DelaySeconds: 5}) {
		t.Fatalf("legacy defaults: %+v, %v", settings, err)
	}

	if err := WriteAutoSaveSettings(home, AutoSaveSettings{Enabled: true, DelaySeconds: 1}); !errors.Is(err, ErrOperation) {
		t.Fatalf("delay below range: %v", err)
	}
	if err := WriteAutoSaveSettings(home, AutoSaveSettings{Enabled: true, DelaySeconds: 61}); !errors.Is(err, ErrOperation) {
		t.Fatalf("delay above range: %v", err)
	}
	for _, delay := range []int{2, 60} {
		want := AutoSaveSettings{Enabled: true, DelaySeconds: delay}
		if err := WriteAutoSaveSettings(home, want); err != nil {
			t.Fatalf("delay %d rejected: %v", delay, err)
		}
		got, err := ReadAutoSaveSettings(home)
		if err != nil || got != want {
			t.Fatalf("delay %d: %+v, %v", delay, got, err)
		}
		fields, err := ReadConfig(home)
		if err != nil || string(fields["assistant"]) != `{"mode":"LOCAL_ONLY"}` || string(fields["renderers"]) != `{"mode":"bundled"}` {
			t.Fatalf("other profile settings changed: %+v, %v", fields, err)
		}
	}

	putFile(t, filepath.Join(home, "config.json"), `{"schemaVersion":1,"autosave":{"enabled":true,"delaySeconds":0}}`)
	if _, err := ReadAutoSaveSettings(home); !errors.Is(err, ErrConfig) {
		t.Fatalf("invalid persisted delay accepted: %v", err)
	}
	if err := os.Remove(filepath.Join(home, "config.json")); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadAutoSaveSettings(home); err != nil || got != DefaultAutoSaveSettings() {
		t.Fatalf("missing profile config: %+v, %v", got, err)
	}
}
