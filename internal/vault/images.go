package vault

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"

	"atlas/internal/platform"
	"github.com/google/uuid"
	_ "golang.org/x/image/webp"
)

type Asset struct {
	MIME     string `json:"mime"`
	Base64   string `json:"base64"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Revision string `json:"revision"`
}

type Attachment struct {
	Path string `json:"path"`
	Link string `json:"link"`
}

func imageInfo(data []byte) (image.Config, string, error) {
	config, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Config{}, "", ErrUnsupported
	}
	if config.Width < 1 || config.Height < 1 || int64(config.Width) > 40000000/int64(config.Height) {
		return image.Config{}, "", ErrExceeded
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return image.Config{}, "", ErrUnsupported
	}
	return config, kind, nil
}

func (w *Workspace) ReadAsset(id, expected string) (Asset, error) {
	data, rev, err := w.readImage(id, expected, false)
	if err != nil {
		return Asset{}, err
	}
	return rasterAsset(data, rev)
}

func RasterAsset(data []byte) (Asset, error) {
	return rasterAsset(data, revision(data))
}

func rasterAsset(data []byte, rev string) (Asset, error) {
	config, kind, err := imageInfo(data)
	if err != nil {
		return Asset{}, err
	}
	return Asset{"image/" + kind, base64.StdEncoding.EncodeToString(data), config.Width, config.Height, rev}, nil
}

func (w *Workspace) ReadSVG(id, expected string) ([]byte, string, error) {
	return w.readImage(id, expected, true)
}

func (w *Workspace) readImage(id, expected string, svg bool) ([]byte, string, error) {
	node, err := w.node(id)
	if err != nil {
		return nil, "", err
	}
	if node.Kind != "image" || strings.EqualFold(path.Ext(node.Path), ".svg") != svg {
		return nil, "", ErrUnsupported
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return nil, "", err
	}
	defer dir.Close()
	limit := MaxImage
	if svg {
		limit = MaxText
	}
	data, meta, err := boundedRead(dir, path.Base(node.Path), limit)
	if err != nil {
		return nil, "", err
	}
	if meta.ID != node.identity {
		return nil, "", ErrStaleNode
	}
	rev := revision(data)
	if expected != "" && rev != expected {
		return nil, "", ErrConflict
	}
	return data, rev, nil
}

// PickedImage reads the exact file selected in the native dialog.
func PickedImage(filename string) ([]byte, error) {
	dir, err := platform.OpenDirectory(filepath.Dir(filename))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	data, _, err := boundedRead(dir, filepath.Base(filename), MaxImage)
	return data, err
}

func (w *Workspace) ImportImage(ctx context.Context, fromID string, data []byte) (Attachment, error) {
	from, err := w.node(fromID)
	if err != nil || from.Kind != "note" {
		return Attachment{}, ErrStaleNode
	}
	if len(data) > MaxImage {
		return Attachment{}, ErrExceeded
	}
	_, kind, err := imageInfo(data)
	if err != nil {
		return Attachment{}, err
	}
	root, err := w.directory(".")
	if err != nil {
		return Attachment{}, err
	}
	defer root.Close()
	if err := ctx.Err(); err != nil {
		return Attachment{}, err
	}
	if _, err := root.Stat(Attachments); errors.Is(err, fs.ErrNotExist) {
		if err := root.CreateDir(Attachments); err != nil && !errors.Is(err, fs.ErrExist) {
			return Attachment{}, err
		}
	} else if err != nil {
		return Attachment{}, err
	}
	bound := w.nodes[w.byPath[strings.ToLower(Attachments)]]
	if err := root.Descend(Attachments, bound.identity); err != nil {
		return Attachment{}, err
	}
	w.register(Attachments, root.Info)
	for attempt := 0; attempt < 3; attempt++ {
		name := time.Now().Format("2006-01-02") + "-" + uuid.NewString()[:12] + "." + kind
		err := publish(root, name, data)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return Attachment{}, err
		}
		relative := path.Join(Attachments, name)
		up := 0
		if parent := path.Dir(from.Path); parent != "." {
			up = 1 + strings.Count(parent, "/")
		}
		link := strings.Repeat("../", up) + url.PathEscape(Attachments) + "/" + url.PathEscape(name)
		return Attachment{relative, link}, nil
	}
	return Attachment{}, fs.ErrExist
}
