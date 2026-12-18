package render

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolsPathsAndConfig(t *testing.T) {
	root, home, outside := t.TempDir(), t.TempDir(), t.TempDir()
	inside := filepath.Join(root, "java.exe")
	outsideJar := filepath.Join(outside, "plantuml.jar")
	for _, file := range []string{inside, outsideJar} {
		if err := os.WriteFile(file, []byte("test content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{inside, "java.exe", `\\server\share\java.exe`, outsideJar} {
		if _, err := ToolPath(root, bad, "java"); !errors.Is(err, ErrToolPath) {
			t.Fatalf("Unexpected tool path result: %v", err)
		}
	}
	if got, err := ToolPath(root, outsideJar, "jar"); err != nil || !strings.EqualFold(got, outsideJar) {
		t.Fatalf("Local tool path rejected: %v", err)
	}
	filename := filepath.Join(home, "config.json")
	if err := os.WriteFile(filename, []byte(`{"schemaVersion":1,"other":42,"renderers":{"future":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := WriteTools(home, Tools{JAR: outsideJar}); err != nil {
		t.Fatal(err)
	}
	value, err := ReadTools(home)
	if err != nil || value.JAR != outsideJar {
		t.Fatalf("Wrong configuration: %v", err)
	}
	contents, err := os.ReadFile(filename)
	if err != nil || !strings.Contains(string(contents), `"other":42`) || !strings.Contains(string(contents), `"future":true`) {
		t.Fatalf("Unknown fields lost: %v", err)
	}
	unknown := `{"schemaVersion":2,"renderers":{"future":true}}`
	if err := os.WriteFile(filename, []byte(unknown), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadTools(home); !errors.Is(err, ErrConfig) || got != (Tools{}) {
		t.Fatalf("Unknown schema exposed tools: %+v %v", got, err)
	}
	if err := WriteTools(home, Tools{}); !errors.Is(err, ErrConfig) {
		t.Fatalf("Unknown schema overwritten: %v", err)
	}
	if data, err := os.ReadFile(filename); err != nil || string(data) != unknown {
		t.Fatalf("Unknown config changed: %v", err)
	}
}

func TestRendererModePreservesExternalSelection(t *testing.T) {
	home := t.TempDir()
	if got, err := ReadTools(home); err != nil || got.SelectedMode() != Bundled {
		t.Fatalf("New profile: %+v %v", got, err)
	}
	legacy := Tools{Java: `C:\Java\bin\java.exe`, JAR: `C:\PlantUML\plantuml.jar`, JARVersion: "1.2025.10"}
	if err := WriteTools(home, legacy); err != nil {
		t.Fatal(err)
	}
	got, err := ReadTools(home)
	if err != nil || got.SelectedMode() != External {
		t.Fatalf("Legacy profile: %+v %v", got, err)
	}
	got.Mode = Bundled
	if err := WriteTools(home, got); err != nil {
		t.Fatal(err)
	}
	got, err = ReadTools(home)
	if err != nil || got.SelectedMode() != Bundled || got.Java != legacy.Java || got.JAR != legacy.JAR {
		t.Fatalf("External selection lost: %+v %v", got, err)
	}
	got.Mode = External
	if err := WriteTools(home, got); err != nil {
		t.Fatal(err)
	}
	got, err = ReadTools(home)
	if err != nil || got.SelectedMode() != External || got.JARVersion != legacy.JARVersion {
		t.Fatalf("Return to external: %+v %v", got, err)
	}
	for _, raw := range []string{`null`, `false`, `{"mode":"unknown"}`} {
		if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"schemaVersion":1,"renderers":`+raw+`}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadTools(home); !errors.Is(err, ErrConfig) {
			t.Fatalf("Invalid renderer config accepted: %s (%v)", raw, err)
		}
	}
}
