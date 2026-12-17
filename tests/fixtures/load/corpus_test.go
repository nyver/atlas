package load

import (
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestCorpusSizesAndReproducibility(t *testing.T) {
	parent := t.TempDir()
	var hashes []string
	for _, name := range []string{"first", "second"} {
		root := filepath.Join(parent, name)
		hash, err := Generate(t.Context(), root)
		if err != nil {
			t.Fatal(err)
		}
		hashes = append(hashes, hash)
		counts := map[string]int{}
		sizes := map[string]int64{".md": 8192, ".mmd": 2048, ".png": 102400}
		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			ext := filepath.Ext(path)
			if info.Size() != sizes[ext] {
				t.Errorf("%s has size %d", path, info.Size())
			}
			counts[ext]++
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if counts[".md"] != 10000 || counts[".mmd"] != 1000 || counts[".png"] != 1000 {
			t.Fatal(counts)
		}
		file, err := os.Open(filepath.Join(root, "Вложения", "000", "00000.png"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = png.Decode(file)
		if closeErr := file.Close(); err != nil || closeErr != nil {
			t.Fatalf("PNG decode %v, close %v", err, closeErr)
		}
	}
	if hashes[0] != hashes[1] {
		t.Fatalf("non-deterministic manifests: %v", hashes)
	}
	t.Logf("seed %d, manifest SHA-256 %s", Seed, hashes[0])
}
