// Package load builds the deterministic performance fixture from § 16.4.
package load

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

const Seed = 42

type corpusGroup struct {
	folder string
	ext    string
	count  int
	bytes  int
}

var groups = []corpusGroup{
	{"Вложения", ".png", 1000, 100 * 1024},
	{"Заметки", ".md", 10000, 8 * 1024},
	{"Схемы", ".mmd", 1000, 2 * 1024},
}

// Generate writes into a new directory and returns the SHA-256 of the UTF-8
// manifest, sorted by relative path. The destination must be absent.
func Generate(ctx context.Context, root string) (string, error) {
	if err := os.Mkdir(root, 0700); err != nil {
		return "", err
	}
	var base bytes.Buffer
	if err := png.Encode(&base, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		return "", err
	}
	random := rand.New(rand.NewPCG(Seed, Seed))
	var manifest strings.Builder
	for _, group := range groups {
		for i := 0; i < group.count; i++ {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			bucket := fmt.Sprintf("%03d", i/100)
			dir := filepath.Join(root, group.folder, bucket)
			if i%100 == 0 {
				if err := os.MkdirAll(dir, 0700); err != nil {
					return "", err
				}
			}
			name := fmt.Sprintf("%05d%s", i, group.ext)
			prefix := ""
			var content []byte
			switch group.ext {
			case ".md":
				prefix = fmt.Sprintf("# Запись %05d\n\nsynthetic evidence %05d для планирования проекта.\n\n[[%05d]]\n\n", i, i, (i+1)%group.count)
				content = textFile(prefix, group.bytes, random)
			case ".mmd":
				prefix = fmt.Sprintf("flowchart LR\n    A[Atlas %05d] --> B[Schedule]\n%%%% ", i)
				content = textFile(prefix, group.bytes, random)
			case ".png":
				content = paddedPNG(base.Bytes(), group.bytes, random)
			}
			if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
				return "", err
			}
			fmt.Fprintf(&manifest, "%x  %s/%s/%s\n", sha256.Sum256(content), group.folder, bucket, name)
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(manifest.String()))), nil
}

func textFile(prefix string, length int, random *rand.Rand) []byte {
	data := make([]byte, length)
	n := copy(data, prefix)
	words := []string{"draft", "local", "calendar", "window", "release", "task", "meeting", "document"}
	for n < len(data)-1 {
		word := words[random.IntN(len(words))] + " "
		n += copy(data[n:len(data)-1], word)
	}
	data[len(data)-1] = '\n'
	return data
}

func paddedPNG(base []byte, length int, random *rand.Rand) []byte {
	const iendSize = 12
	content := make([]byte, length)
	offset := copy(content, base[:len(base)-iendSize])
	payload := content[offset+8 : length-iendSize-4]
	binary.BigEndian.PutUint32(content[offset:], uint32(len(payload)))
	copy(content[offset+4:], "atLs") // Private ancillary chunk.
	for i := range payload {
		payload[i] = byte(random.Uint32())
	}
	binary.BigEndian.PutUint32(content[length-iendSize-4:], crc32.ChecksumIEEE(content[offset+4:length-iendSize-4]))
	copy(content[length-iendSize:], base[len(base)-iendSize:])
	return content
}
