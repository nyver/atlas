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
