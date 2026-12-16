package render

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPreviewCache(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	image, err := checkedPNG(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	first := NewCache(t.TempDir())
	second := NewCache(t.TempDir())
	first.limit = int64(len(image.PNG) * 2)
	k1 := CacheKey("mermaid", "12.4.1", SourceHash("first"), "default", 1)
	k2 := CacheKey("mermaid", "12.4.1", SourceHash("second"), "default", 1)
	k3 := CacheKey("mermaid", "next", SourceHash("first"), "default", 1)
	if k1 == k3 || k1 == CacheKey("mermaid", "12.4.1", SourceHash("first"), "dark", 1) {
		t.Fatal("Version or theme omitted from key")
	}
	first.Put(t.Context(), k1, false, image)
	if _, ok := first.Get(k1, false); !ok {
		t.Fatal("Missing buffer preview")
	}
	if _, ok := first.Get(k1, true); ok {
		t.Fatal("Buffer preview persisted")
	}
	first.Put(t.Context(), k1, true, image)
	first.Put(t.Context(), k2, true, image)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(first.dir, k2+".png"), old, old); err != nil {
		t.Fatal(err)
	}
	first.Put(t.Context(), k3, true, image)
	if _, ok := first.Get(k2, true); ok {
		t.Fatal("Old preview not evicted")
	}
	if _, ok := first.Get(k1, true); !ok {
		t.Fatal("Missing valid persisted preview")
	}
	if _, ok := second.Get(k1, true); ok {
		t.Fatal("Preview leaked across profiles")
	}
	if err := os.WriteFile(filepath.Join(first.dir, k1+".png"), []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := first.Get(k1, true); ok {
		t.Fatal("Corrupt preview accepted")
	}
	file := filepath.Join(t.TempDir(), "not-directory")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	broken := NewCache(file)
	broken.Put(t.Context(), k1, true, image)
	if _, ok := broken.Get(k1, true); ok {
		t.Fatal("Unexpected preview after write refusal")
	}
}
