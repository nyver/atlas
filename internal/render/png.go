package render

import (
	"bytes"
	"image/png"
)

func checkedPNG(raw []byte) (Picture, error) {
	if len(raw) > MaxPNG {
		return Picture{}, ErrLimit
	}
	geometry, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || geometry.Width < 1 || geometry.Height < 1 {
		return Picture{}, ErrEngine
	}
	if geometry.Width > 8192 || geometry.Height > 8192 || geometry.Width > MaxPixels/geometry.Height {
		return Picture{}, ErrLimit
	}
	input := bytes.NewReader(raw)
	if _, err := png.Decode(input); err != nil || input.Len() != 0 {
		return Picture{}, ErrEngine
	}
	return Picture{raw, geometry.Width, geometry.Height}, nil
}

// SanitizePNG validates a renderer-produced PNG and re-encodes its pixels,
// dropping every ancillary chunk (tEXt/iTXt/zTXt and similar metadata) that a
// renderer might use to embed diagram sources or absolute paths.
func SanitizePNG(raw []byte) (Picture, error) {
	if _, err := checkedPNG(raw); err != nil {
		return Picture{}, err
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return Picture{}, ErrEngine
	}
	var clean bytes.Buffer
	if err := png.Encode(&clean, decoded); err != nil {
		return Picture{}, ErrEngine
	}
	return checkedPNG(clean.Bytes())
}
