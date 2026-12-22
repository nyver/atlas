package vault

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"path"
	"strings"
	"time"

	"atlas/internal/platform"
)

// AttachmentImportInput describes one confirmed attachment import. The caller
// always supplies the bytes (or a dialog-scoped picked identity resolved in
// the app layer) and a stable operation ID for reconciliation.
type AttachmentImportInput struct {
	FromID               string `json:"fromId"`
	OperationID          string `json:"operationId"`
	SourceName           string `json:"sourceName,omitempty"`
	ExpectedNoteRevision string `json:"expectedNoteRevision,omitempty"`
	Data                 []byte `json:"-"`
	// ForceImage is set by the legacy ImportImage entry point. Corrupt raster
	// input is rejected instead of being downgraded to an ordinary file.
	ForceImage bool `json:"-"`
}

// AttachmentPlan is the destination calculated before the first write attempt.
type AttachmentPlan struct {
	OperationID string `json:"operationId"`
	FromID      string `json:"fromId"`
	Folder      string `json:"folder"`
	Template    string `json:"template"`
	Base        string `json:"base"`
	Name        string `json:"name"`
	Path        string `json:"path"`
	Link        string `json:"link"`
	Kind        string `json:"kind"`
	MIME        string `json:"mime,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

type attachmentClassification struct {
	kind        string
	extension   string
	mime        string
	width       int
	height      int
	image       bool
	displayName string
}

func normalizeSourceName(sourceName string) string {
	if sourceName == "" {
		return "clipboard"
	}
	return sourceName
}

func classifyAttachment(sourceName string, data []byte, forceImage bool) (attachmentClassification, error) {
	sourceName = normalizeSourceName(sourceName)
	if len(data) > MaxImage {
		return attachmentClassification{}, ErrExceeded
	}
	if path.Base(sourceName) != sourceName || strings.ContainsAny(sourceName, `/\`) || !validName(sourceName) || !allowedName(sourceName) {
		return attachmentClassification{}, ErrName
	}
	lowerExt := strings.ToLower(path.Ext(sourceName))
	rasterExt := lowerExt == ".png" || lowerExt == ".jpg" || lowerExt == ".jpeg" || lowerExt == ".gif" || lowerExt == ".webp"
	if forceImage || rasterExt {
		config, format, err := imageInfo(data)
		if err != nil {
			return attachmentClassification{}, err
		}
		extension, mime := ".png", "image/png"
		switch format {
		case "jpeg":
			extension, mime = ".jpg", "image/jpeg"
		case "gif":
			extension, mime = ".gif", "image/gif"
		case "webp":
			extension, mime = ".webp", "image/webp"
		}
		return attachmentClassification{kind: "image", extension: extension, mime: mime,
			width: config.Width, height: config.Height, image: true, displayName: sourceName}, nil
	}
	return attachmentClassification{kind: "file", extension: path.Ext(sourceName), displayName: sourceName}, nil
}

func attachmentPlanBase(w *Workspace, fromPath, sourceName, operationID string, settings AttachmentSettings, now time.Time) (string, error) {
	base, err := ExpandAttachmentTemplate(settings.Template, attachmentStem(fromPath), sourceName, now, attachmentID(operationID))
	if err != nil {
		return "", err
	}
	if base == "" {
		return "", ErrAttachmentSettings
	}
	return base, nil
}

// validateAttachmentNote verifies that the note is still the same object and
// resolves its current relative path.
func (w *Workspace) validateAttachmentNote(fromID string) (Node, error) {
	from, err := w.node(fromID)
	if err != nil || from.Kind != "note" {
		return Node{}, ErrStaleNode
	}
	current, err := w.lookup(from.Path)
	if err != nil {
		return Node{}, ErrStaleNode
	}
	if current.ID != from.ID {
		return Node{}, ErrStaleNode
	}
	return current, nil
}

// PrepareAttachment calculates the destination and link without creating any
// directories or files. When Data is provided the actual raster format is
// known; otherwise the source extension is used for the preview.
func (w *Workspace) PrepareAttachment(input AttachmentImportInput) (AttachmentPlan, error) {
	if !validID(input.OperationID) {
		return AttachmentPlan{}, ErrOperation
	}
	from, err := w.validateAttachmentNote(input.FromID)
	if err != nil {
		return AttachmentPlan{}, err
	}
	settings, err := ReadAttachmentSettings(w.DataDir)
	if err != nil {
		return AttachmentPlan{}, err
	}
	classification, err := classifyAttachment(input.SourceName, input.Data, input.ForceImage)
	if err != nil && (len(input.Data) != 0 || input.ForceImage) {
		return AttachmentPlan{}, err
	}
	if err == nil && classification.extension == "" && input.Data == nil && !input.ForceImage {
		classification.extension = path.Ext(normalizeSourceName(input.SourceName))
	}
	if err != nil {
		// No bytes were supplied: only validate the source name and extension.
		if len(input.Data) != 0 || input.ForceImage {
			return AttachmentPlan{}, err
		}
		sourceName := normalizeSourceName(input.SourceName)
		if path.Base(sourceName) != sourceName || strings.ContainsAny(sourceName, `/\`) ||
			!validName(sourceName) || !allowedName(sourceName) {
			return AttachmentPlan{}, ErrName
		}
		classification = attachmentClassification{kind: "file", extension: path.Ext(sourceName), displayName: sourceName}
	}
	base, err := attachmentPlanBase(w, from.Path, classification.displayName, input.OperationID, settings, w.nowTime())
	if err != nil {
		return AttachmentPlan{}, err
	}
	name := base + classification.extension
	if !validName(name) || !allowedName(name) {
		return AttachmentPlan{}, ErrAttachmentSettings
	}
	// Probe collisions without creating directories. A missing destination
	// folder has no occupying files; its folders are created only on import.
	selected := name
	for attempt := 1; attempt <= deleteWalkLimit; attempt++ {
		candidate := name
		if attempt > 1 {
			candidate = base + "-" + itoa(attempt) + classification.extension
		}
		occupied, occupiedErr := w.pathOccupied(path.Join(settings.Folder, candidate))
		if occupiedErr != nil || !occupied {
			selected = candidate
			break
		}
	}
	relative := path.Join(settings.Folder, selected)
	link, err := AttachmentLink(from.Path, relative)
	if err != nil {
		return AttachmentPlan{}, err
	}
	return AttachmentPlan{OperationID: input.OperationID, FromID: from.ID, Folder: settings.Folder,
		Template: settings.Template, Base: base, Name: selected, Path: relative, Link: link,
		Kind: classification.kind, MIME: classification.mime, Width: classification.width, Height: classification.height}, nil
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	at := len(digits)
	for value > 0 {
		at--
		digits[at] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[at:])
}

// openAttachmentFolder opens the root and each configured folder component
// through pinned handles, creating only missing directories. Every existing
// component is checked against the identity known to this session.
func (w *Workspace) openAttachmentFolder(ctx context.Context, folder string) (*platform.Directory, func(), error) {
	if !AttachmentFolderValid(folder) {
		return nil, nil, ErrAttachmentSettings
	}
	root, err := w.directory(".")
	if err != nil {
		return nil, nil, err
	}
	opened := []*platform.Directory{root}
	closeAll := func() {
		for index := len(opened) - 1; index >= 0; index-- {
			opened[index].Close()
		}
	}
	current := root
	relative := ""
	for _, segment := range strings.Split(folder, "/") {
		if err := ctx.Err(); err != nil {
			closeAll()
			return nil, nil, err
		}
		relative = path.Join(relative, segment)
		expected := ""
		if id, ok := w.byPath[strings.ToLower(relative)]; ok {
			expected = w.nodes[id].identity
		}
		child, err := current.OpenChild(segment, expected)
		if errors.Is(err, fs.ErrNotExist) {
			createErr := current.CreateDir(segment)
			if createErr != nil && !errors.Is(createErr, fs.ErrExist) {
				closeAll()
				return nil, nil, createErr
			}
			child, err = current.OpenChild(segment, "")
		}
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		if child.Info.ReadOnly {
			child.Close()
			closeAll()
			return nil, nil, ErrReadOnly
		}
		opened = append(opened, child)
		w.register(relative, child.Info)
		current = child
	}
	return current, closeAll, nil
}

func (w *Workspace) ImportAttachment(ctx context.Context, input AttachmentImportInput) (Attachment, error) {
	if !validID(input.OperationID) {
		return Attachment{}, ErrOperation
	}
	input.SourceName = normalizeSourceName(input.SourceName)
	fp := fingerprint(input.FromID, input.SourceName, input.ExpectedNoteRevision, revision(input.Data))
	var result Attachment
	receipt, err := w.runOperation(input.OperationID, fp, func() (Receipt, error) {
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		from, err := w.validateAttachmentNote(input.FromID)
		if err != nil {
			return Receipt{}, err
		}
		if input.ExpectedNoteRevision != "" {
			if !validRevision(input.ExpectedNoteRevision) {
				return Receipt{}, ErrOperation
			}
			noteDir, dirErr := w.directory(path.Dir(from.Path))
			if dirErr != nil {
				return Receipt{}, dirErr
			}
			noteRaw, noteMeta, readErr := boundedRead(noteDir, path.Base(from.Path), MaxText)
			noteDir.Close()
			if readErr != nil {
				return Receipt{}, readErr
			}
			if noteMeta.ID != from.identity {
				return Receipt{}, ErrStaleNode
			}
			if revision(noteRaw) != input.ExpectedNoteRevision {
				return Receipt{}, ErrConflict
			}
		}
		classification, err := classifyAttachment(input.SourceName, input.Data, input.ForceImage)
		if err != nil {
			return Receipt{}, err
		}
		settings, err := ReadAttachmentSettings(w.DataDir)
		if err != nil {
			return Receipt{}, err
		}
		if err := ValidateAttachmentSettings(settings); err != nil {
			return Receipt{}, err
		}
		dir, closeFolder, err := w.openAttachmentFolder(ctx, settings.Folder)
		if err != nil {
			return Receipt{}, err
		}
		defer closeFolder()
		base, err := attachmentPlanBase(w, from.Path, classification.displayName, input.OperationID, settings, w.nowTime())
		if err != nil {
			return Receipt{}, err
		}
		expected := revision(input.Data)
		for attempt := 1; attempt <= deleteWalkLimit; attempt++ {
			if err := ctx.Err(); err != nil {
				return Receipt{}, err
			}
			name := base + classification.extension
			if attempt > 1 {
				name = base + "-" + itoa(attempt) + classification.extension
			}
			if !validName(name) || !allowedName(name) {
				return Receipt{}, ErrAttachmentSettings
			}
			if _, err := dir.Stat(name); !errors.Is(err, fs.ErrNotExist) {
				if err == nil {
					continue
				}
				return Receipt{}, err
			}
			relative := path.Join(settings.Folder, name)
			link, err := AttachmentLink(from.Path, relative)
			if err != nil {
				return Receipt{}, err
			}
			attachment := Attachment{Path: relative, Link: link, Revision: expected, Kind: classification.kind,
				MIME: classification.mime, Width: classification.width, Height: classification.height}
			if w.beforePublish != nil {
				if err := w.beforePublish(relative); err != nil {
					return Receipt{}, err
				}
			}
			info, publishErr := publishVerified(ctx, dir, name, input.Data)
			if publishErr != nil {
				if errors.Is(publishErr, fs.ErrExist) {
					continue
				}
				if errors.Is(publishErr, ErrUncertain) {
					return Receipt{Path: relative, Revision: expected, Created: true, Attachment: &attachment}, publishErr
				}
				return Receipt{}, publishErr
			}
			node := w.register(relative, info)
			receipt := Receipt{FileID: node.ID, Path: relative, Revision: expected, Created: true, Attachment: &attachment}
			if w.afterPublish != nil {
				if err := w.afterPublish(relative); err != nil {
					return receipt, errors.Join(ErrUncertain, err)
				}
			}
			return receipt, nil
		}
		return Receipt{}, fs.ErrExist
	})
	if receipt.Attachment != nil {
		result = *receipt.Attachment
	}
	if result.Path == "" && err == nil && receipt.FileID != "" {
		if node, nodeErr := w.node(receipt.FileID); nodeErr == nil {
			result.Path = node.Path
		}
	}
	return result, err
}

// reconcileAttachmentOperation confirms an uncertain binary publication by
// checking the complete bytes at the planned path. It never writes or retries.
func (w *Workspace) reconcileAttachmentOperation(id string, op operation) operation {
	if op.receipt.Path == "" || !validRevision(op.receipt.Revision) {
		return op
	}
	if op.receipt.Attachment == nil {
		return op
	}
	dir, err := w.directory(path.Dir(op.receipt.Path))
	if err != nil {
		return op
	}
	defer dir.Close()
	raw, info, readErr := boundedRead(dir, path.Base(op.receipt.Path), MaxImage)
	if readErr != nil || info.Directory || info.Links != 1 || revision(raw) != op.receipt.Revision {
		return op
	}
	node := w.register(op.receipt.Path, info)
	op.receipt.FileID = node.ID
	op.err = nil
	w.operations[id] = op
	return op
}

func AttachmentLink(fromPath, targetPath string) (string, error) {
	if !IndexPathAllowed(targetPath) {
		return "", platform.ErrBoundary
	}
	fromDir := path.Dir(fromPath)
	relative := relativeTarget(fromDir, targetPath)
	parts := strings.Split(relative, "/")
	for index, part := range parts {
		if part == ".." || part == "." || part == "" {
			continue
		}
		escaped := url.PathEscape(part)
		escaped = strings.ReplaceAll(escaped, "(", "%28")
		escaped = strings.ReplaceAll(escaped, ")", "%29")
		escaped = strings.ReplaceAll(escaped, "#", "%23")
		parts[index] = escaped
	}
	return strings.Join(parts, "/"), nil
}

// ReadPDF reads a local PDF object through its pinned parent directory,
// enforcing the attachment size limit and the expected revision.
func (w *Workspace) ReadPDF(id, expected string) ([]byte, string, error) {
	node, err := w.node(id)
	if err != nil {
		return nil, "", err
	}
	if !strings.EqualFold(path.Ext(node.Path), ".pdf") {
		return nil, "", ErrUnsupported
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return nil, "", err
	}
	defer dir.Close()
	data, meta, err := boundedRead(dir, path.Base(node.Path), MaxImage)
	if err != nil {
		return nil, "", err
	}
	if meta.Directory || meta.ID != node.identity {
		return nil, "", ErrStaleNode
	}
	rev := revision(data)
	if expected != "" && rev != expected {
		return nil, "", ErrConflict
	}
	return data, rev, nil
}

// EscapeMarkdownLabel makes a file name safe inside Markdown link brackets.
func EscapeMarkdownLabel(label string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`)
	return replacer.Replace(label)
}
