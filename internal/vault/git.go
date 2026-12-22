package vault

import (
	"context"
	"path"
	"strings"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

func GitPathAllowed(relative string) bool {
	for name := range strings.SplitSeq(relative, "/") {
		if !allowedName(name) {
			return false
		}
	}
	return true
}

func (w *Workspace) GitFilePath(fileID string) (string, error) {
	node, err := w.node(fileID)
	if err != nil {
		return "", err
	}
	if node.Kind == "directory" || !GitPathAllowed(node.Path) {
		return "", ErrUnsupported
	}
	return node.Path, nil
}

// RestoreVersion publishes a new file beside the working copy.
func (w *Workspace) RestoreVersion(ctx context.Context, relative string, raw []byte) (Node, error) {
	if !GitPathAllowed(relative) {
		return Node{}, platform.ErrBoundary
	}
	dir, err := w.directory(path.Dir(relative))
	if err != nil {
		return Node{}, err
	}
	defer dir.Close()
	name := path.Base(relative)
	extension := path.Ext(name)
	stem := strings.TrimSuffix(name, extension)
	const maxStem = 80
	runes := []rune(stem)
	if len(runes) > maxStem {
		stem = string(runes[:maxStem])
	}
	name = stem + " — версия " + uuid.NewString()[:8] + extension
	if !allowedName(name) {
		return Node{}, ErrName
	}
	info, err := publishVerified(ctx, dir, name, raw)
	if err != nil {
		return Node{}, err
	}
	return w.register(path.Join(path.Dir(relative), name), info), nil
}
