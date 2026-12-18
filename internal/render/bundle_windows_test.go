package render

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBundleRejectsReplacementAndUnexpectedFile(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	manifest := bundleManifest{Files: map[string]string{}}
	for _, name := range []string{"java/bin/java.exe", "plantuml.jar", "graphviz/bin/dot.exe", "java/bin/runtime.dll"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("safe"), 0600); err != nil {
			t.Fatal(err)
		}
		manifest.Files[name] = SourceHash("safe")
	}
	if _, err := verifyBundle(t.Context(), root, dir, manifest, "fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyBundle(t.Context(), dir, dir, manifest, "fixture"); !errors.Is(err, ErrBundle) {
		t.Fatalf("Inside vault: %v", err)
	}
	for _, name := range []string{"java/bin/java.exe", "plantuml.jar", "graphviz/bin/dot.exe", "java/bin/runtime.dll", "extra.dll"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.WriteFile(path, []byte("evil"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyBundle(t.Context(), root, dir, manifest, "fixture"); !errors.Is(err, ErrBundle) {
			t.Fatalf("Accepted replacement %s: %v", name, err)
		}
		if name == "extra.dll" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte("safe"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBundledPlantUML(t *testing.T) {
	dir := os.Getenv("ATLAS_TEST_RENDERERS")
	if dir == "" {
		t.Skip("requires prepared renderer bundle")
	}
	root := t.TempDir()
	var manifest bundleManifest
	if err := json.Unmarshal(bundledManifest, &manifest); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), Timeout)
	tools, err := verifyBundle(ctx, root, dir, manifest, SourceHash(string(bundledManifest)))
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(t.Context(), Timeout)
	verified, err := VerifyTools(ctx, root, tools)
	cancel()
	if err != nil || verified.JARVersion != manifest.PlantUML || verified.GraphvizVersion != manifest.Graphviz {
		t.Fatalf("Verify: %+v %v", verified, err)
	}
	for name, source := range map[string]string{"sequence": "Alice -> Bob: Привет", "class": "class Заказ\nclass Клиент\nЗаказ --> Клиент", "dot": "@startdot\ndigraph G {\nA -> B\n}\n@enddot"} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			ctx, cancel := context.WithTimeout(t.Context(), Timeout)
			defer cancel()
			pic, err := PlantUML(ctx, root, tools, source)
			if err != nil || pic.Width < 1 {
				t.Fatalf("Native render: %+v", err)
			}
			t.Logf("%s rendered in %s (%dx%d)", name, time.Since(start), pic.Width, pic.Height)
		})
	}
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"secret":"secret"}`))
	}))
	defer server.Close()
	for _, source := range []string{"!include " + server.URL, "!include extra.puml", "!pragma graphviz_dot evil.exe", strings.Repeat("a", MaxSource+1)} {
		ctx, cancel := context.WithTimeout(t.Context(), Timeout)
		_, err := PlantUML(ctx, root, tools, source)
		cancel()
		if err == nil {
			t.Fatalf("Unsafe or oversized source accepted: %.100s", source)
		}
	}
	// The engine may return an empty value for a denied resource instead of an error.
	ctx, cancel = context.WithTimeout(t.Context(), Timeout)
	_, _ = PlantUML(ctx, root, tools, "!$value = %load_json(\""+server.URL+"\")\nAlice -> Bob: $value")
	cancel()
	if hits.Load() != 0 {
		t.Fatal("PlantUML requested an external resource")
	}
	// Raw DOT must not load a local image outside the renderer's working directory.
	imageFile := filepath.Join(root, "private.png")
	file, err := os.Create(imageFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 1200, 900))); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{
		"@startdot\ndigraph G {\nA [image=\"" + filepath.ToSlash(imageFile) + "\"]\n}\n@enddot",
		"@startdot\ndigraph G {\nimagepath=\"" + filepath.ToSlash(root) + "\"\nA [image=\"private.png\"]\n}\n@enddot",
	} {
		ctx, cancel := context.WithTimeout(t.Context(), Timeout)
		pic, err := PlantUML(ctx, root, tools, source)
		cancel()
		if err == nil && (pic.Width >= 1200 || pic.Height >= 900) {
			t.Fatal("DOT loaded a private image")
		}
	}
}
