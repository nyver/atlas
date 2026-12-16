package vault

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path"
	"strings"
	"unicode/utf8"

	"atlas/internal/platform"
)

type Document struct {
	FileID         string `json:"fileId"`
	Path           string `json:"path"`
	Revision       string `json:"revision"`
	Text           string `json:"text"`
	BOM            bool   `json:"bom"`
	EOL            string `json:"eol"`
	FinalNewline   bool   `json:"finalNewline"`
	ReadOnly       bool   `json:"readOnly"`
	ReadOnlyReason string `json:"readOnlyReason"`
}

var utf8BOM = []byte{0xef, 0xbb, 0xbf}

func revision(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validRevision(value string) bool {
	if !strings.HasPrefix(value, "sha256:") || len(value) != 71 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value[7:])
	return err == nil
}

func boundedRead(dir *platform.Directory, name string, maxBytes int) ([]byte, platform.Info, error) {
	file, meta, err := dir.OpenFile(name)
	if err != nil {
		return nil, meta, err
	}
	defer file.Close()
	bytes, err := io.ReadAll(io.LimitReader(file, int64(maxBytes)+1))
	if err != nil {
		return nil, meta, err
	}
	if len(bytes) > maxBytes {
		return nil, meta, ErrExceeded
	}
	return bytes, meta, nil
}

func editable(node Node) bool {
	return node.Kind == "note" || (node.Kind == "source" && DiagramEngine(node.Path) != "")
}

func document(node Node, raw []byte) Document {
	bom := bytes.HasPrefix(raw, utf8BOM)
	content := raw
	if bom {
		content = raw[len(utf8BOM):]
	}
	text := string(content)
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	crlf := strings.Count(text, "\r\n")
	newlines := strings.Count(normalized, "\n")
	eol := "NONE"
	switch {
	case strings.Count(text, "\r") != crlf:
		eol = "MIXED"
	case crlf > 0 && crlf == newlines:
		eol = "CRLF"
	case crlf > 0:
		eol = "MIXED"
	case newlines > 0:
		eol = "LF"
	}
	doc := Document{FileID: node.ID, Path: node.Path, Revision: revision(raw), Text: normalized, BOM: bom,
		EOL: eol, FinalNewline: strings.HasSuffix(normalized, "\n"), ReadOnly: node.ReadOnly || !editable(node)}
	switch {
	case !utf8.Valid(content):
		doc.Text = strings.ToValidUTF8(normalized, "�")
		doc.ReadOnlyReason = "Файл содержит некорректный UTF-8."
		doc.ReadOnly = true
	case node.Kind == "source" && !editable(node):
		doc.ReadOnlyReason = "Доступен просмотр исходника."
	case node.ReadOnly:
		doc.ReadOnlyReason = "Файл доступен только для чтения."
	}
	return doc
}

func encode(doc Document, text, normalizeEOL string, original []byte) ([]byte, error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, '\r') {
		return nil, ErrName
	}
	if normalizeEOL != "" && normalizeEOL != "LF" && normalizeEOL != "CRLF" {
		return nil, ErrNormalize
	}
	if text == doc.Text && normalizeEOL == "" {
		return original, nil
	}
	eol := doc.EOL
	if eol == "MIXED" {
		if normalizeEOL == "" {
			return nil, ErrNormalize
		}
		eol = normalizeEOL
	}
	if eol == "CRLF" {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if doc.BOM {
		text = string(utf8BOM) + text
	}
	if len(text) > MaxText {
		return nil, ErrExceeded
	}
	return []byte(text), nil
}

func (w *Workspace) Read(id string) (Document, error) {
	node, err := w.node(id)
	if err != nil {
		return Document{}, err
	}
	return w.readNode(node)
}

// Refresh lets an open tab observe a replacement even if a directory refresh
// has already invalidated its previous file ID.
func (w *Workspace) Refresh(id string) (Document, error) {
	if relative, ok := w.retired[id]; ok {
		node, err := w.lookup(relative)
		if err != nil {
			return Document{}, err
		}
		return w.readNode(node)
	}
	return w.Read(id)
}

func (w *Workspace) readNode(node Node) (Document, error) {
	if node.Kind != "note" && node.Kind != "source" {
		return Document{}, ErrUnsupported
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return Document{}, err
	}
	defer dir.Close()
	raw, meta, err := boundedRead(dir, path.Base(node.Path), MaxText)
	if err != nil {
		return Document{}, err
	}
	node = w.register(node.Path, meta)
	return document(node, raw), nil
}
