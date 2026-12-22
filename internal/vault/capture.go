package vault

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"

	"atlas/internal/platform"
)

type CapturePrepareInput struct {
	OperationID string `json:"operationId"`
	Destination string `json:"destination"`
}

type CaptureTarget struct {
	Destination string `json:"destination"`
	Path        string `json:"path"`
	Exists      bool   `json:"exists"`
	FileID      string `json:"fileId,omitempty"`
	Revision    string `json:"revision,omitempty"`
}

type CaptureInput struct {
	OperationID  string `json:"operationId"`
	Destination  string `json:"destination"`
	Text         string `json:"text"`
	NormalizeEOL string `json:"normalizeEol,omitempty"`
}

type capturePlan struct {
	operationID      string
	destination      string
	path             string
	exists           bool
	fileID           string
	existingRevision string
	date             time.Time
	settings         NotesSettings
	templateName     string
	templateContent  string
	createdAt        time.Time
}

func validCaptureDestination(destination string) bool {
	return destination == CaptureInbox || destination == CaptureToday
}

func (w *Workspace) expireCapturePlans() {
	cutoff := time.Now().Add(-operationTTL)
	for id, plan := range w.captures {
		if plan.createdAt.Before(cutoff) {
			delete(w.captures, id)
		}
	}
}

func (w *Workspace) storeCapturePlan(plan capturePlan) {
	if len(w.captures) >= 1000 {
		var oldestID string
		var oldest time.Time
		for id, item := range w.captures {
			if oldestID == "" || item.createdAt.Before(oldest) {
				oldestID, oldest = id, item.createdAt
			}
		}
		delete(w.captures, oldestID)
	}
	plan.createdAt = time.Now()
	w.captures[plan.operationID] = plan
}

func (w *Workspace) PrepareCapture(ctx context.Context, input CapturePrepareInput) (CaptureTarget, error) {
	if !validID(input.OperationID) || !validCaptureDestination(input.Destination) {
		return CaptureTarget{}, ErrOperation
	}
	if err := ctx.Err(); err != nil {
		return CaptureTarget{}, err
	}
	settings, err := ReadNotesSettings(w.DataDir)
	if err != nil {
		return CaptureTarget{}, err
	}
	now := w.nowTime()
	dateKey := localDate(now)
	w.expireCapturePlans()
	if plan, exists := w.captures[input.OperationID]; exists {
		if plan.destination != input.Destination || plan.settings != settings || localDate(plan.date) != dateKey {
			return CaptureTarget{}, ErrOperation
		}
		return CaptureTarget{Destination: plan.destination, Path: plan.path, Exists: plan.exists, FileID: plan.fileID, Revision: plan.existingRevision}, nil
	}
	plan := capturePlan{operationID: input.OperationID, destination: input.Destination, date: now, settings: settings}
	switch input.Destination {
	case CaptureInbox:
		plan.path = fmt.Sprintf("Inbox/%s_%02d-%02d-%02d-%s.md", dateKey, now.Hour(), now.Minute(), now.Second(), input.OperationID)
		if !IndexPathAllowed(plan.path) {
			return CaptureTarget{}, ErrOperation
		}
		if _, err := w.lookup(plan.path); err == nil {
			return CaptureTarget{}, ErrTarget
		} else if !errors.Is(err, fs.ErrNotExist) {
			if errors.Is(err, platform.ErrBoundary) {
				return CaptureTarget{}, err
			}
			return CaptureTarget{}, ErrTarget
		}
	case CaptureToday:
		relative, err := ResolveDailyPath(settings.DailyMask, now)
		if err != nil {
			return CaptureTarget{}, err
		}
		plan.path = relative
		existing, err := w.openDailyExisting(relative)
		if err == nil {
			plan.exists = true
			plan.fileID = existing.FileID
			plan.existingRevision = existing.Revision
		} else if !errors.Is(err, fs.ErrNotExist) {
			return CaptureTarget{}, err
		} else {
			parent := path.Dir(relative)
			folder := ""
			if parent != "." {
				folder = parent
			}
			name := path.Base(relative)
			stem := strings.TrimSuffix(name, path.Ext(name))
			content, err := w.RenderDailyContent(settings.DailyTemplate, dateKey, stem, folder)
			if err != nil {
				return CaptureTarget{}, err
			}
			plan.templateName = settings.DailyTemplate
			plan.templateContent = content
		}
	}
	w.storeCapturePlan(plan)
	return CaptureTarget{Destination: plan.destination, Path: plan.path, Exists: plan.exists, FileID: plan.fileID, Revision: plan.existingRevision}, nil
}

func appendCaptureBlock(previous, addition string) string {
	if previous == "" {
		return addition
	}
	if strings.HasSuffix(previous, "\n\n") {
		return previous + addition
	}
	if strings.HasSuffix(previous, "\n") {
		return previous + "\n" + addition
	}
	return previous + "\n\n" + addition
}

func validCaptureText(text string) bool {
	return text != "" && strings.TrimSpace(text) != "" && !strings.ContainsRune(text, '\r') && len(text) <= MaxText
}

func (w *Workspace) validateCapturePlan(input CaptureInput) (capturePlan, error) {
	w.expireCapturePlans()
	plan, ok := w.captures[input.OperationID]
	if !ok || plan.destination != input.Destination {
		return capturePlan{}, ErrOperation
	}
	settings, err := ReadNotesSettings(w.DataDir)
	if err != nil {
		return capturePlan{}, err
	}
	if settings != plan.settings || localDate(w.nowTime()) != localDate(plan.date) {
		return capturePlan{}, ErrOperation
	}
	return plan, nil
}

func (w *Workspace) Capture(ctx context.Context, input CaptureInput, beforeWrite func() error) (NoteResult, error) {
	if !validID(input.OperationID) || !validCaptureDestination(input.Destination) {
		return NoteResult{}, ErrOperation
	}
	if len(input.Text) > MaxText {
		return NoteResult{}, ErrExceeded
	}
	if !validCaptureText(input.Text) {
		return NoteResult{}, ErrOperation
	}
	if input.NormalizeEOL != "" && input.NormalizeEOL != "LF" && input.NormalizeEOL != "CRLF" {
		return NoteResult{}, ErrNormalize
	}
	if !w.HasOperation(input.OperationID) {
		if _, err := w.validateCapturePlan(input); err != nil {
			return NoteResult{}, err
		}
	}
	fp := noteFingerprint("capture", input.Destination, input.NormalizeEOL, input.Text)
	receipt, err := w.runOperation(input.OperationID, fp, func() (Receipt, error) {
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		plan, err := w.validateCapturePlan(input)
		if err != nil {
			return Receipt{}, err
		}
		if beforeWrite != nil {
			if err := beforeWrite(); err != nil {
				return Receipt{}, err
			}
		}
		if input.Destination == CaptureToday && plan.exists {
			node, err := w.lookup(plan.path)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return Receipt{}, ErrConflict
				}
				return Receipt{}, err
			}
			if node.Kind != "note" {
				return Receipt{}, ErrTarget
			}
			if plan.fileID != "" && node.ID != plan.fileID {
				return Receipt{}, ErrConflict
			}
			dir, err := w.directory(path.Dir(plan.path))
			if err != nil {
				return Receipt{}, err
			}
			raw, meta, readErr := boundedRead(dir, path.Base(plan.path), MaxText)
			dir.Close()
			if readErr != nil {
				if errors.Is(readErr, fs.ErrNotExist) {
					return Receipt{}, ErrConflict
				}
				return Receipt{}, readErr
			}
			if meta.ID != node.identity || meta.Directory {
				return Receipt{}, ErrConflict
			}
			doc := document(node, raw)
			if doc.Revision != plan.existingRevision {
				return Receipt{}, ErrConflict
			}
			if doc.ReadOnly {
				return Receipt{}, ErrReadOnly
			}
			draftID, blocked := w.busyReason(plan.path)
			if blocked {
				return Receipt{}, ErrUncertain
			}
			if draftID != "" {
				return Receipt{}, ErrBusy
			}
			nextText := appendCaptureBlock(doc.Text, input.Text)
			next, err := encode(doc, nextText, input.NormalizeEOL, raw)
			if err != nil {
				return Receipt{}, err
			}
			expectedRevision := revision(next)
			if err := ctx.Err(); err != nil {
				return Receipt{}, err
			}
			// Sequence zero precedes all editor input. Consuming sequence 1
			// here would suppress the first draft after an append.
			saved, saveErr := w.save(ctx, SaveInput{
				FileID: node.ID, ExpectedRevision: plan.existingRevision, Text: nextText,
				EditSeq: 0, OperationID: input.OperationID, NormalizeEOL: input.NormalizeEOL,
			}, "manual")
			if saveErr != nil {
				if errors.Is(saveErr, ErrUncertain) {
					return Receipt{FileID: node.ID, Path: plan.path, Revision: expectedRevision, Created: false}, saveErr
				}
				return Receipt{}, saveErr
			}
			saved.Path = plan.path
			saved.Created = false
			return saved, nil
		}
		if input.Destination == CaptureToday && plan.templateName != "" {
			parent := path.Dir(plan.path)
			folder := ""
			if parent != "." {
				folder = parent
			}
			stem := strings.TrimSuffix(path.Base(plan.path), path.Ext(plan.path))
			fresh, err := w.RenderDailyContent(plan.templateName, localDate(plan.date), stem, folder)
			if err != nil {
				return Receipt{}, err
			}
			if fresh != plan.templateContent {
				return Receipt{}, ErrTemplateChanged
			}
		}
		content := input.Text
		if input.Destination == CaptureToday {
			content = appendCaptureBlock(plan.templateContent, input.Text)
		}
		if len(content) > MaxText {
			return Receipt{}, ErrExceeded
		}
		parent := "."
		if input.Destination == CaptureInbox {
			parent = "Inbox"
		} else {
			parent = path.Dir(plan.path)
		}
		dir, err := w.ensureDirectory(ctx, parent)
		if err != nil {
			return Receipt{}, err
		}
		defer dir.Close()
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		receipt, publishErr := w.publishNew(ctx, dir, plan.path, []byte(content))
		if publishErr != nil {
			if errors.Is(publishErr, fs.ErrExist) {
				if input.Destination == CaptureInbox {
					return Receipt{}, ErrTarget
				}
				return Receipt{}, ErrConflict
			}
			return receipt, publishErr
		}
		return receipt, nil
	})
	if err != nil {
		return NoteResult{}, err
	}
	node, err := w.node(receipt.FileID)
	if err != nil {
		node, err = w.lookup(receipt.Path)
		if err != nil {
			return NoteResult{}, err
		}
	}
	return NoteResult{Node: node, Revision: receipt.Revision, Created: receipt.Created}, nil
}
