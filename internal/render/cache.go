package render

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"atlas/internal/platform"
)

const (
	PolicyVersion = "1"
	CacheLimit    = 256 << 20
	memoryLimit   = 32 << 20
)

type Cache struct {
	mu    sync.Mutex
	dir   string
	limit int64
	bytes int
	ram   map[string]cachedPicture
}

type cachedPicture struct {
	picture Picture
	used    time.Time
}

func NewCache(profile string) *Cache {
	return &Cache{dir: filepath.Join(profile, "cache", "previews"), limit: CacheLimit, ram: make(map[string]cachedPicture)}
}

func (c *Cache) DiskBytes() (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	dir, err := platform.OpenDirectory(c.dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	entries, err := dir.Entries()
	if err != nil {
		return 0, err
	}
	var bytes int64
	for _, entry := range entries {
		if entry.Type().IsRegular() && len(entry.Name()) == 68 && strings.HasSuffix(entry.Name(), ".png") {
			info, err := entry.Info()
			if err != nil {
				return 0, err
			}
			bytes += info.Size()
		}
	}
	return bytes, nil
}

func SourceHash(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

func CacheKey(engine, version, sourceHash, theme string, scale float64) string {
	data, _ := json.Marshal([]any{engine, version, sourceHash, theme, scale, PolicyVersion})
	return SourceHash(string(data))
}

func (c *Cache) Get(key string, saved bool) (Picture, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !saved {
		item, ok := c.ram[key]
		if ok {
			item.used = time.Now()
			c.ram[key] = item
		}
		return item.picture, ok
	}
	filename := filepath.Join(c.dir, key+".png")
	input, err := os.Open(filename)
	if err != nil {
		return Picture{}, false
	}
	data, err := io.ReadAll(io.LimitReader(input, MaxPNG+1))
	closeErr := input.Close()
	if err != nil || closeErr != nil {
		return Picture{}, false
	}
	picture, err := checkedPNG(data)
	if err != nil {
		_ = os.Remove(filename)
		return Picture{}, false
	}
	now := time.Now()
	_ = os.Chtimes(filename, now, now)
	return picture, true
}

func (c *Cache) Put(ctx context.Context, key string, saved bool, picture Picture) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil || len(picture.PNG) == 0 || len(picture.PNG) > MaxPNG {
		return
	}
	if !saved {
		if previous, ok := c.ram[key]; ok {
			c.bytes -= len(previous.picture.PNG)
		}
		c.ram[key] = cachedPicture{picture, time.Now()}
		c.bytes += len(picture.PNG)
		for c.bytes > memoryLimit {
			var oldest string
			for k, item := range c.ram {
				if oldest == "" || item.used.Before(c.ram[oldest].used) {
					oldest = k
				}
			}
			c.bytes -= len(c.ram[oldest].picture.PNG)
			delete(c.ram, oldest)
		}
		return
	}
	if os.MkdirAll(c.dir, 0700) != nil {
		return
	}
	filename := key + ".png"
	if !c.makeRoom(filename, int64(len(picture.PNG))) {
		return
	}
	f, err := os.CreateTemp(c.dir, ".preview-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(picture.PNG)
	closeErr := f.Close()
	if writeErr == nil && closeErr == nil && ctx.Err() == nil {
		_ = os.Rename(f.Name(), filepath.Join(c.dir, filename))
	}
}

func (c *Cache) makeRoom(replacement string, newSize int64) bool {
	entries, err := os.ReadDir(c.dir)
	if err != nil || newSize > c.limit {
		return false
	}
	total := newSize
	var candidates []os.FileInfo
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type() != 0 {
			continue
		}
		if strings.HasPrefix(name, ".preview-") && strings.HasSuffix(name, ".tmp") {
			if os.Remove(filepath.Join(c.dir, name)) != nil {
				return false
			}
			continue
		}
		if !strings.HasSuffix(name, ".png") || len(name) != 68 {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return false
		}
		// Include the previous file while the new image is staged.
		total += info.Size()
		if name != replacement {
			candidates = append(candidates, info)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ModTime().Before(candidates[j].ModTime()) })
	for _, info := range candidates {
		if total <= c.limit {
			break
		}
		if os.Remove(filepath.Join(c.dir, info.Name())) != nil {
			return false
		}
		total -= info.Size()
	}
	return total <= c.limit
}
