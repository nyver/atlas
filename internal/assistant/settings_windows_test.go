package assistant

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestProfilesAndWindowsCredential(t *testing.T) {
	first := NewProfiles(t.TempDir(), uuid.NewString())
	second := NewProfiles(t.TempDir(), uuid.NewString())
	t.Cleanup(func() {
		if err := first.secrets.remove(first.target); err != nil {
			t.Error(err)
		}
	})
	filename := filepath.Join(first.home, "config.json")
	if err := os.WriteFile(filename, []byte(`{"schemaVersion":1,"renderers":{"other":"keep"},"assistant":{"extra":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	settings, err := first.View()
	if err != nil || settings.Model != "" || settings.Mode != LocalOnly || settings.HasSecret {
		t.Fatalf("defaults: %+v %v", settings, err)
	}
	if _, err := first.SetSecret("synthetic-test-secret"); err != nil {
		t.Fatal(err)
	}
	current, _, err := first.load()
	if err != nil {
		t.Fatal(err)
	}
	if value, err := first.secret(current); err != nil || value != "synthetic-test-secret" {
		t.Fatal("local credential was not recovered")
	}
	if other, err := second.View(); err != nil || other.HasSecret {
		t.Fatal("credential crossed profiles")
	}
	settings.BaseURL = "http://127.0.0.1:8081/v1"
	saved, err := first.Save(settings.Settings)
	if err != nil || saved.HasSecret {
		t.Fatal("old credential supported the new address")
	}
	_, fields, err := first.load()
	view, _ := json.Marshal(saved)
	if err != nil || string(fields["renderers"]) != `{"other":"keep"}` ||
		!json.Valid(fields["assistant"]) || string(view) == "" {
		t.Fatalf("settings were not preserved: %v", err)
	}
	if err := os.WriteFile(filename, []byte(`{"schemaVersion":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Save(settings.Settings); !errors.Is(err, ErrConfig) {
		t.Fatalf("unknown version: %v", err)
	}
	if err := os.WriteFile(filename, []byte(`{`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := first.View(); !errors.Is(err, ErrConfig) {
		t.Fatalf("invalid JSON: %v", err)
	}
}
