package render

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"atlas/internal/vault"
)

//go:embed bundle_files.json
var bundledManifest []byte

var ErrBundle = errors.New("bundled PlantUML tools unavailable or damaged")

type bundleManifest struct {
	Java     string            `json:"java"`
	PlantUML string            `json:"plantuml"`
	Graphviz string            `json:"graphviz"`
	Files    map[string]string `json:"files"`
}

// ResolveTools selects the profile's engine. Bundled tools are verified against
// the manifest compiled into this exact Atlas executable before use.
func ResolveTools(ctx context.Context, root string, config Tools) (Tools, error) {
	if config.SelectedMode() == External {
		return checkedTools(root, config)
	}
	if config.SelectedMode() != Bundled {
		return Tools{}, ErrConfig
	}
	exe, err := os.Executable()
	if err != nil {
		return Tools{}, ErrBundle
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return Tools{}, ErrBundle
	}
	var manifest bundleManifest
	if json.Unmarshal(bundledManifest, &manifest) != nil {
		return Tools{}, ErrBundle
	}
	return verifyBundle(ctx, root, filepath.Join(filepath.Dir(exe), "renderers"), manifest, SourceHash(string(bundledManifest)))
}

func verifyBundle(ctx context.Context, root, dir string, manifest bundleManifest, identity string) (Tools, error) {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || !strings.EqualFold(resolved, dir) || vault.Overlaps(root, resolved) {
		return Tools{}, ErrBundle
	}
	seen := 0
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return ErrBundle
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		actual, err := filepath.EvalSymlinks(path)
		if err != nil || !strings.EqualFold(actual, path) {
			return ErrBundle
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 512<<20 {
			return ErrBundle
		}
		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return ErrBundle
		}
		expected, ok := manifest.Files[filepath.ToSlash(relative)]
		if !ok {
			return ErrBundle
		}
		file, err := os.Open(path)
		if err != nil {
			return ErrBundle
		}
		hash := sha256.New()
		_, err = io.Copy(hash, io.LimitReader(file, 512<<20+1))
		closeErr := file.Close()
		if err != nil || closeErr != nil || hex.EncodeToString(hash.Sum(nil)) != expected {
			return ErrBundle
		}
		seen++
		return ctx.Err()
	})
	if err != nil {
		return Tools{}, err
	}
	if seen != len(manifest.Files) {
		return Tools{}, ErrBundle
	}
	tools := Tools{Mode: Bundled, BundleID: identity,
		Java: filepath.Join(dir, "java", "bin", "java.exe"), JavaVersion: manifest.Java,
		JAR: filepath.Join(dir, "plantuml.jar"), JARVersion: manifest.PlantUML, JARHash: manifest.Files["plantuml.jar"],
		Graphviz: filepath.Join(dir, "graphviz", "bin", "dot.exe"), GraphvizVersion: manifest.Graphviz}
	if _, err := checkedTools(root, tools); err != nil {
		return Tools{}, ErrBundle
	}
	return tools, nil
}
