package vault

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path"
	"path/filepath"
	"strings"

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
	Path     string `json:"path"`
	Link     string `json:"link"`
	Revision string `json:"revision,omitempty"`
	Kind     string `json:"kind,omitempty"`
	MIME     string `json:"mime,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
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

// ImportImage keeps the original compatibility entry point for callers that
// only insert raster images. New callers use ImportAttachment with an explicit
// operation ID so interruption and lost replies can be reconciled.
func (w *Workspace) ImportImage(ctx context.Context, fromID string, data []byte) (Attachment, error) {
	return w.ImportAttachment(ctx, AttachmentImportInput{
		FromID: fromID, OperationID: uuid.NewString(), SourceName: "clipboard", Data: data, ForceImage: true,
	})
}
