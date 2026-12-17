package assistant

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/sys/windows"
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
	if _, err := first.SetSecret(LocalProfile, "synthetic-test-secret"); err != nil {
		t.Fatal(err)
	}
	current, err := first.load()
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
	_, fields, _, err := first.read()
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

func TestExternalSettingsMigrationAndCredential(t *testing.T) {
	first := NewProfiles(t.TempDir(), uuid.NewString())
	second := NewProfiles(t.TempDir(), uuid.NewString())
	for _, id := range []string{LocalProfile, RouterProfile} {
		target := first.targetFor(profile{Settings: Settings{ProfileID: id}})
		t.Cleanup(func() {
			if err := first.secrets.remove(target); err != nil {
				t.Error(err)
			}
		})
	}
	clean, err := second.View()
	if err != nil || clean.ProfileID != LocalProfile || clean.Mode != LocalOnly || len(clean.AllowDirs) != 0 {
		t.Fatalf("new profile: %+v %v", clean, err)
	}
	filename := filepath.Join(first.home, "config.json")
	for _, mode := range []string{LocalOnly, Off} {
		legacy := []byte(`{"schemaVersion":1,"git":{"keep":true},"assistant":{"mode":"` + mode +
			`","baseUrl":"http://127.0.0.1:8082/v1","model":"local-model","contextTokens":4096,"outputTokens":512}}`)
		if err := os.WriteFile(filename, legacy, 0600); err != nil {
			t.Fatal(err)
		}
		view, err := first.View()
		if err != nil || view.ProfileID != LocalProfile || view.Mode != mode || view.Model != "local-model" ||
			view.BaseURL != "http://127.0.0.1:8082/v1" || view.ContextTokens != 4096 || view.OutputTokens != 512 {
			t.Fatalf("legacy profile: %+v %v", view, err)
		}
	}
	if _, err := first.SetSecret(LocalProfile, "synthetic-local"); err != nil {
		t.Fatal(err)
	}
	router := Settings{Mode: ExternalReview, ProfileID: RouterProfile, Model: "test/model", ContextTokens: 4096,
		OutputTokens: 512, AllowDirs: []string{"Учебная"}, DenyPaths: []string{"Учебная/закрыто"}}
	if _, err := first.Save(router); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"synthetic-router", "synthetic-router-replaced", ""} {
		view, err := first.SetSecret(RouterProfile, key)
		if err != nil || view.HasSecret != (key != "") || !view.Profiles[0].HasSecret {
			t.Fatalf("credential status: %+v %v", view, err)
		}
		active, err := first.load()
		if err != nil {
			t.Fatal(err)
		}
		if actual, err := first.secret(active); err != nil || actual != key {
			t.Fatal("router credential differs")
		}
		if actual, err := second.secret(active); err != nil || actual != "" {
			t.Fatal("router credential crossed vaults")
		}
	}
	before, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(filename)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	router.Model = "test/other"
	_, saveErr := first.Save(router)
	if err := windows.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filename)
	if err != nil || saveErr == nil || string(after) != string(before) {
		t.Fatalf("failed write changed configuration: %v %v", saveErr, err)
	}
	_, fields, _, err := first.read()
	if err != nil || string(fields["git"]) != `{"keep":true}` {
		t.Fatalf("unrelated config: %v", err)
	}
	if err := os.WriteFile(filename, []byte(`{"schemaVersion":1,"assistant":{"mode":"EXTERNAL_REVIEW","activeProfileId":"router"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := first.load(); !errors.Is(err, ErrConfig) {
		t.Fatalf("incomplete external policy: %v", err)
	}
}
