package exporter

import (
	"bytes"
	"context"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"atlas/internal/vault"
)

func writeFile(t *testing.T, root, relative, content string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeBytes(t *testing.T, root, relative string, content []byte) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, content, 0600); err != nil {
		t.Fatal(err)
	}
}

func encodePNG(width, height int, c color.RGBA) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func makePNG(t *testing.T, width, height int, c color.RGBA) []byte {
	t.Helper()
	data, err := encodePNG(width, height, c)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func addPrivateFolder(t *testing.T, root, profile, directory string) {
	t.Helper()
	workspace, err := vault.Open(root, "vault-test", profile)
	if err != nil {
		t.Fatal(err)
	}
	node, err := workspace.Lookup(directory)
	if err != nil {
		t.Fatalf("lookup private folder %q: %v", directory, err)
	}
	revision := ""
	if state, readErr := workspace.ReadPrivacy(); readErr == nil {
		revision = state.Revision
	}
	if _, err := workspace.AddPrivateFolder(node.ID, revision); err != nil {
		t.Fatalf("add private folder %q: %v", directory, err)
	}
}

type fakeRenderer struct {
	mu       sync.Mutex
	identity string
	calls    []string
	fail     map[string]bool // substring of source or engine+"|" -> fail
	failOnce map[string]bool
	hook     func(ctx context.Context, engine, source string) error
	size     func(engine, source string) (int, int)
	metadata string
	errFor   func(engine, source string) error
}

func newFakeRenderer() *fakeRenderer {
	return &fakeRenderer{identity: "fake-renderer-v1", fail: map[string]bool{}, failOnce: map[string]bool{}}
}

func (f *fakeRenderer) Identity(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.identity, nil
}

func (f *fakeRenderer) Render(ctx context.Context, engine, source string) ([]byte, int, int, error) {
	f.mu.Lock()
	f.calls = append(f.calls, engine+"|"+source)
	hook := f.hook
	f.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, err
	}
	if hook != nil {
		if err := hook(ctx, engine, source); err != nil {
			return nil, 0, 0, err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errFor != nil {
		if err := f.errFor(engine, source); err != nil {
			return nil, 0, 0, err
		}
	}
	for pattern := range f.fail {
		if pattern == engine || pattern == engine+"|"+source || strings.Contains(source, pattern) {
			return nil, 0, 0, errors.New("fake render failure")
		}
	}
	for pattern := range f.failOnce {
		if pattern == engine || strings.Contains(source, pattern) {
			delete(f.failOnce, pattern)
			return nil, 0, 0, errors.New("fake render failure")
		}
	}
	colorValue := color.RGBA{byte(len(source)%200 + 20), 120, 180, 255}
	width, height := 32, 24
	if f.size != nil {
		if sizedWidth, sizedHeight := f.size(engine, source); sizedWidth > 0 && sizedHeight > 0 {
			width, height = sizedWidth, sizedHeight
		}
	}
	raw, encodeErr := encodePNG(width, height, colorValue)
	if encodeErr != nil {
		return nil, 0, 0, encodeErr
	}
	if f.metadata != "" {
		raw = addPNGTextChunk(raw, "Comment", f.metadata)
	}
	return raw, width, height, nil
}

func addPNGTextChunk(raw []byte, keyword, value string) []byte {
	if len(raw) < 12 {
		return raw
	}
	// Insert a tEXt chunk immediately before IEND (last 12 bytes).
	iend := len(raw) - 12
	if string(raw[iend+4:iend+8]) != "IEND" {
		return raw
	}
	payload := append([]byte(keyword), 0)
	payload = append(payload, []byte(value)...)
	chunk := make([]byte, 0, len(payload)+12)
	length := uint32(len(payload))
	chunk = append(chunk, byte(length>>24), byte(length>>16), byte(length>>8), byte(length))
	typeAndPayload := append([]byte("tEXt"), payload...)
	chunk = append(chunk, typeAndPayload...)
	checksum := crc32.ChecksumIEEE(typeAndPayload)
	chunk = append(chunk, byte(checksum>>24), byte(checksum>>16), byte(checksum>>8), byte(checksum))
	out := make([]byte, 0, len(raw)+len(chunk))
	out = append(out, raw[:iend]...)
	out = append(out, chunk...)
	out = append(out, raw[iend:]...)
	return out
}

func (f *fakeRenderer) count(substring string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	total := 0
	for _, call := range f.calls {
		if strings.Contains(call, substring) {
			total++
		}
	}
	return total
}

func (f *fakeRenderer) setIdentity(value string) {
	f.mu.Lock()
	f.identity = value
	f.mu.Unlock()
}

func newTestService(t *testing.T, root, profile string, renderer Renderer, modify func(*Options)) *Service {
	t.Helper()
	opts := Options{Root: root, ProfileDir: profile, Renderer: renderer}
	if modify != nil {
		modify(&opts)
	}
	service := NewService(context.Background(), opts)
	t.Cleanup(service.Close)
	return service
}

func awaitTask(t *testing.T, service *Service, id string) TaskSnapshot {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		snapshot, ok := service.Task(id)
		if !ok {
			t.Fatalf("task %s disappeared", id)
		}
		if snapshot.State != StateRunning {
			return snapshot
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("task %s did not finish", id)
	return TaskSnapshot{}
}

func prepareNote(t *testing.T, service *Service, root, profile, filePath, format string, destID string, dirty bool) (TaskSnapshot, TaskSnapshot, string) {
	t.Helper()
	_ = root
	_ = profile
	start, err := service.BeginNoteExport(filePath, NoteRequest{Format: format, Destination: destID, Dirty: dirty})
	if err != nil {
		t.Fatalf("begin note export: %v", err)
	}
	finished := awaitTask(t, service, start.ID)
	return start, finished, start.ID
}

func registerFileDest(t *testing.T, service *Service, target string) string {
	t.Helper()
	id, _, err := service.RegisterFileDestination(target)
	if err != nil {
		t.Fatalf("register file destination: %v", err)
	}
	return id
}

func registerFolderDest(t *testing.T, service *Service, parent string) string {
	t.Helper()
	id, _, err := service.RegisterFolderDestination(parent)
	if err != nil {
		t.Fatalf("register folder destination: %v", err)
	}
	return id
}

func outputBytes(t *testing.T, target string) []byte {
	t.Helper()
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
