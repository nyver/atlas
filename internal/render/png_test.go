package render

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func testPNGWithText(t *testing.T, text string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.SetRGBA(0, 0, color.RGBA{10, 20, 30, 255})
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	raw := buffer.Bytes()
	iend := len(raw) - 12
	if string(raw[iend+4:iend+8]) != "IEND" {
		t.Fatal("unexpected PNG layout")
	}
	payload := append([]byte("Comment"), 0)
	payload = append(payload, []byte(text)...)
	chunk := make([]byte, 0, len(payload)+12)
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(payload)))
	chunk = append(chunk, length[:]...)
	typed := append([]byte("tEXt"), payload...)
	chunk = append(chunk, typed...)
	var checksum [4]byte
	binary.BigEndian.PutUint32(checksum[:], crc32.ChecksumIEEE(typed))
	chunk = append(chunk, checksum[:]...)
	out := append([]byte{}, raw[:iend]...)
	out = append(out, chunk...)
	return append(out, raw[iend:]...)
}

func TestSanitizePNGStripsMetadataAndKeepsPixels(t *testing.T) {
	raw := testPNGWithText(t, "secret-diagram-source")
	if !bytes.Contains(raw, []byte("secret-diagram-source")) {
		t.Fatal("fixture does not contain metadata")
	}
	picture, err := SanitizePNG(raw)
	if err != nil {
		t.Fatalf("sanitize: %v", err)
	}
	if picture.Width != 3 || picture.Height != 2 {
		t.Fatalf("dimensions changed: %dx%d", picture.Width, picture.Height)
	}
	if picture.PNG[0] != 0x89 || bytes.Contains(picture.PNG, []byte("secret-diagram-source")) || bytes.Contains(picture.PNG, []byte("tEXt")) {
		t.Fatal("sanitized PNG retained ancillary metadata")
	}
	decoded, err := png.Decode(bytes.NewReader(picture.PNG))
	if err != nil {
		t.Fatalf("decode sanitized PNG: %v", err)
	}
	r, g, b, a := decoded.At(0, 0).RGBA()
	if r>>8 != 10 || g>>8 != 20 || b>>8 != 30 || a>>8 != 255 {
		t.Fatalf("pixel changed: %d,%d,%d,%d", r>>8, g>>8, b>>8, a>>8)
	}
	for _, bad := range [][]byte{[]byte("not png"), nil} {
		if _, err := SanitizePNG(bad); !errors.Is(err, ErrEngine) && !errors.Is(err, ErrLimit) {
			t.Fatalf("invalid PNG accepted: %v", err)
		}
	}
}

func TestExportWorkerInputLimits(t *testing.T) {
	if _, err := ExportPDF(t.Context(), nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("empty html: %v", err)
	}
	if _, err := ExportPDF(t.Context(), make([]byte, MaxExportHTML+1)); !errors.Is(err, ErrLimit) {
		t.Fatalf("oversized html: %v", err)
	}
	if _, err := ShowPrintDialog(t.Context(), nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("empty print html: %v", err)
	}
	if _, err := ShowPrintDialog(t.Context(), make([]byte, MaxExportHTML+1)); !errors.Is(err, ErrLimit) {
		t.Fatalf("oversized print html: %v", err)
	}
}
