package vault

import (
	"context"
	"errors"
	"path"

	"atlas/internal/platform"
)

func noteFingerprint(command string, values ...any) string {
	payload := append([]any{command}, values...)
	return fingerprint(payload...)
}

// publishNew publishes a complete new note and returns the confirmed revision.
// An interruption after publication keeps the expected path and revision so
// Operation can reconcile the result without another write.
func (w *Workspace) publishNew(ctx context.Context, dir *platform.Directory, relative string, data []byte) (Receipt, error) {
	if w.beforePublish != nil {
		if err := w.beforePublish(relative); err != nil {
			return Receipt{}, err
		}
	}
	expected := revision(data)
	info, err := publishVerified(ctx, dir, path.Base(relative), data)
	if err != nil {
		if errors.Is(err, ErrUncertain) {
			return Receipt{Path: relative, Revision: expected, Created: true}, ErrUncertain
		}
		return Receipt{}, err
	}
	node := w.register(relative, info)
	receipt := Receipt{FileID: node.ID, Path: node.Path, Revision: expected, Created: true}
	if w.afterPublish != nil {
		if err := w.afterPublish(node.Path); err != nil {
			return receipt, errors.Join(ErrUncertain, err)
		}
	}
	return receipt, nil
}
