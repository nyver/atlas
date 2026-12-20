package render

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"testing"
)

func TestPDFInputLimitsAndEnvelope(t *testing.T) {
	if _, err := buildPDFPayload(nil, 1); !errors.Is(err, ErrFormat) {
		t.Fatalf("empty pdf: %v", err)
	}
	if _, err := buildPDFPayload([]byte("%PDF-1.4"), 0); !errors.Is(err, ErrPage) {
		t.Fatalf("zero page: %v", err)
	}
	if _, err := buildPDFPayload(make([]byte, MaxPDF+1), 1); !errors.Is(err, ErrLimit) {
		t.Fatalf("oversized pdf: %v", err)
	}
	payload, err := buildPDFPayload(make([]byte, MaxPDF), 1)
	if err != nil {
		t.Fatalf("25 MiB boundary rejected: %v", err)
	}
	if len(payload) > maxPDFEnvelope {
		t.Fatalf("25 MiB payload exceeds envelope: %d > %d", len(payload), maxPDFEnvelope)
	}
	// The existing source limits for diagrams stay at 5 MiB.
	if MaxSource != 128<<10 || MaxPDF != 25<<20 || maxPDFEnvelope != 34<<20 {
		t.Fatal("render limits changed")
	}
}

func TestPDFReplyValidationAndErrorCodes(t *testing.T) {
	for code, want := range map[string]error{
		"password": ErrPassword,
		"format":   ErrFormat,
		"page":     ErrPage,
		"limit":    ErrLimit,
	} {
		if _, _, err := decodePDFReply(browserReply{Code: code}); !errors.Is(err, want) {
			t.Fatalf("code %s -> %v", code, err)
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	picture, pages, err := decodePDFReply(browserReply{PNG: base64.StdEncoding.EncodeToString(buffer.Bytes()), Pages: 4})
	if err != nil || pages != 4 || picture.Width != 2 || picture.Height != 3 {
		t.Fatalf("valid page: %+v, %d, %v", picture, pages, err)
	}
	if _, _, err := decodePDFReply(browserReply{PNG: base64.StdEncoding.EncodeToString([]byte("not png")), Pages: 1}); !errors.Is(err, ErrEngine) {
		t.Fatalf("corrupt png accepted: %v", err)
	}
	if _, _, err := decodePDFReply(browserReply{PNG: base64.StdEncoding.EncodeToString(make([]byte, MaxPNG+1)), Pages: 1}); !errors.Is(err, ErrLimit) {
		t.Fatalf("oversized png accepted: %v", err)
	}
	if _, _, err := decodePDFReply(browserReply{PNG: "***", Pages: 1}); !errors.Is(err, ErrEngine) {
		t.Fatalf("invalid base64 accepted: %v", err)
	}
	if _, err := buildPDFPayload([]byte("%PDF-1.4"), 2); err != nil {
		t.Fatalf("valid envelope rejected: %v", err)
	}
}
