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
