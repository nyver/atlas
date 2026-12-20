package assistant

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"time"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

var (
	ErrEditNotFound    = errors.New("assistant edit operation not found")
	ErrEditUndoPreview = errors.New("assistant edit undo preview unavailable")
	ErrEditUndoStale   = errors.New("assistant edit undo state changed")
)

type editWorkspace interface {
	Inspect(id string) (vault.FileInspection, error)
	Lookup(relative string) (vault.Node, error)
	Restore(ctx context.Context, input vault.RestoreInput) (vault.Receipt, error)
}

func WithWorkspaceAccess(access editWorkspace) Option {
	return func(o *serviceOptions) { o.workspace = access }
}

type EditUndoFile struct {
	Path     string `json:"path"`
	Eligible bool   `json:"eligible"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
}

type EditUndoPreview struct {
	PreviewID   string         `json:"previewId"`
	OperationID string         `json:"operationId"`
	Files       []EditUndoFile `json:"files"`
	Operation   EditOperation  `json:"operation"`
}

type EditUndoResult struct {
	OperationID string         `json:"operationId"`
	PreviewID   string         `json:"previewId"`
	Operation   EditOperation  `json:"operation"`
	Files       []EditUndoFile `json:"files"`
	Restored    []string       `json:"restored"`
}

type editUndoItem struct {
	pathKey          string
	path             string
	expectedIdentity string
	expectedRevision string
	beforeRevision   string
	sourceBytes      []byte
}

type editUndoPlan struct {
	id          string
	operationID string
	createdAt   time.Time
	preview     EditUndoPreview
	items       map[string]editUndoItem
	used        bool
	result      *EditUndoResult
}

func sameBufferTarget(buffers []vault.OpenNoteBuffer, fileID, path string) bool {
	for _, buffer := range buffers {
		if buffer.FileID == fileID || strings.EqualFold(buffer.FileID, fileID) {
			return true
		}
	}
	return false
}

func editOperationFiles(records []editFileRecord) []EditUndoFile {
	files := make([]EditUndoFile, 0, len(records))
	for _, record := range records {
		if record.Status == "prepared" {
			continue
		}
		files = append(files, EditUndoFile{Path: record.Path, Status: record.Status})
	}
	return files
}

// ReconcileEditOperations verifies interrupted edit attempts against disk using
// the before/expected revisions. It never writes or deletes recovery data.
func (s *Service) ReconcileEditOperations() error {
	if s.store == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ids, err := s.store.pendingEditAttempts(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		_, records, err := s.store.getEditOperation(ctx, id)
		if err != nil {
			if errors.Is(err, ErrEditNotFound) {
				continue
			}
			return err
		}
		for _, record := range records {
			if record.Status != "prepared" && record.Status != "uncertain" {
				continue
			}
			reason := "Состояние записи не определено: файл не совпадает ни с исходной, ни с ожидаемой ревизией."
			node, lookupErr := s.lookupEditNode(record.Path)
			revision := ""
			identity := ""
			raw := []byte(nil)
			if lookupErr == nil && s.options.workspace != nil {
				inspect, inspectErr := s.options.workspace.Inspect(node.ID)
				if inspectErr == nil {
					revision, identity, raw = inspect.Revision, inspect.Identity, inspect.Raw
				}
			}
			switch {
			case revision != "" && revision == record.ExpectedRevision:
				if err := s.store.reconcileEditFileDisk(ctx, id, record.PathKey, identity, revision, "applied", ""); err != nil {
					return err
				}
				_ = s.store.addEditResult(ctx, id, EditResultRecord{Path: record.Path, FileID: node.ID, Status: "applied",
					Revision: revision, Ordinal: resultOrdinal(record.Path)})
			case revision != "" && revision == record.BeforeRevision && bytes.Equal(raw, record.SourceBytes):
				if err := s.store.reconcileEditFileDisk(ctx, id, record.PathKey, "", "", "prepared", ""); err != nil {
					return err
				}
				code, message := "WRITE_NOT_CONFIRMED", "Запись не была подтверждена; файл не изменён."
				_ = s.store.addEditResult(ctx, id, EditResultRecord{Path: record.Path, Status: "failed", Code: code,
					Message: message, Ordinal: resultOrdinal(record.Path)})
			default:
				if err := s.store.reconcileEditFileDisk(ctx, id, record.PathKey, identity, revision, "uncertain", reason); err != nil {
					return err
				}
				_ = s.store.addEditResult(ctx, id, EditResultRecord{Path: record.Path, Status: "uncertain", Code: "EDIT_UNCERTAIN",
					Message: reason, Ordinal: resultOrdinal(record.Path)})
			}
		}
		_, err = s.store.finalizeEditAttempt(ctx, id)
		if err != nil {
			return err
		}
	}
	return nil
}

func resultOrdinal(path string) int {
	return int(path[0])*256 + len(path)
}

func (s *Service) lookupEditNode(path string) (vault.Node, error) {
	if s.options.workspace == nil {
		return vault.Node{}, vault.ErrStaleNode
	}
	return s.options.workspace.Lookup(path)
}

func (s *Service) PreviewEditUndo(operationID string, buffers []vault.OpenNoteBuffer) (EditUndoPreview, error) {
	if err := s.historyReady(); err != nil {
		return EditUndoPreview{}, err
	}
	if s.options.workspace == nil {
		return EditUndoPreview{}, ErrHistoryUnavailable
	}
	ctx, cancel := s.historyContext()
	defer cancel()
	op, records, err := s.store.getEditOperation(ctx, operationID)
	if err != nil {
		return EditUndoPreview{}, err
	}
	preview := EditUndoPreview{PreviewID: uuid.NewString(), OperationID: operationID, Files: []EditUndoFile{}, Operation: op}
	items := map[string]editUndoItem{}
	for _, record := range records {
		if record.Status == "prepared" {
			continue
		}
		file := EditUndoFile{Path: record.Path, Status: record.Status}
		if record.Status == "uncertain" {
			file.Reason = "Состояние записи не определено; отмена недоступна до сверки."
			preview.Files = append(preview.Files, file)
			continue
		}
		if record.UndoStatus == "undone" {
			file.Status = "undone"
			file.Reason = "Правка уже отменена."
			preview.Files = append(preview.Files, file)
			continue
		}
		if record.Status != "applied" {
			file.Reason = "Файл не был изменён этой операцией."
			preview.Files = append(preview.Files, file)
			continue
		}
		node, lookupErr := s.options.workspace.Lookup(record.Path)
		if lookupErr != nil || !strings.EqualFold(node.Path, record.Path) {
			file.Reason = "Файл перемещён, удалён или путь больше не принадлежит базе."
			preview.Files = append(preview.Files, file)
			continue
		}
		inspect, inspectErr := s.options.workspace.Inspect(node.ID)
		if inspectErr != nil {
			file.Reason = "Файл недоступен для чтения."
			preview.Files = append(preview.Files, file)
			continue
		}
		switch {
		case inspect.Identity != record.Identity:
			file.Reason = "Файл заменён или перемещён после применения правки."
		case inspect.Revision != record.ActualRevision:
			file.Reason = "Файл изменён после применения правки; последующие правки сохранены."
		case inspect.ReadOnly:
			file.Reason = "Файл доступен только для чтения."
		case sameBufferTarget(buffers, node.ID, record.Path):
			file.Reason = "В файле есть несохранённые изменения."
		default:
			file.Eligible = true
			items[record.PathKey] = editUndoItem{pathKey: record.PathKey, path: record.Path,
				expectedIdentity: inspect.Identity, expectedRevision: inspect.Revision,
				beforeRevision: record.BeforeRevision, sourceBytes: append([]byte(nil), record.SourceBytes...)}
		}
		preview.Files = append(preview.Files, file)
	}
	if len(preview.Files) == 0 && op.Status != "undone" {
		preview.Files = editOperationFiles(records)
	}
	plan := &editUndoPlan{id: preview.PreviewID, operationID: operationID, createdAt: time.Now(), preview: preview, items: items}
	s.mu.Lock()
	if len(s.undoPlans) >= 64 {
		for key, old := range s.undoPlans {
			if old.used {
				delete(s.undoPlans, key)
				if len(s.undoPlans) < 32 {
					break
				}
			}
		}
	}
	s.undoPlans[preview.PreviewID] = plan
	s.mu.Unlock()
	return preview, nil
}

func (s *Service) CancelEditUndo(previewID string) {
	s.mu.Lock()
	if plan := s.undoPlans[previewID]; plan != nil && !plan.used {
		delete(s.undoPlans, previewID)
	}
	s.mu.Unlock()
}

func (s *Service) ConfirmEditUndo(previewID, operationID string, buffers []vault.OpenNoteBuffer) (EditUndoResult, error) {
	if err := s.historyReady(); err != nil {
		return EditUndoResult{}, err
	}
	if s.options.workspace == nil || !validUUID(previewID) || !validUUID(operationID) {
		return EditUndoResult{}, ErrEditUndoPreview
	}
	s.mu.Lock()
	plan := s.undoPlans[previewID]
	if plan == nil || plan.operationID != operationID {
		s.mu.Unlock()
		return EditUndoResult{}, ErrEditUndoPreview
	}
	if plan.used {
		if plan.result != nil {
			result := *plan.result
			s.mu.Unlock()
			return result, nil
		}
		s.mu.Unlock()
		return EditUndoResult{}, ErrEditUndoPreview
	}
	plan.used = true
	itemsByPath := make(map[string]editUndoItem, len(plan.items))
	for _, item := range plan.items {
		item.sourceBytes = append([]byte(nil), item.sourceBytes...)
		itemsByPath[strings.ToLower(item.path)] = item
	}
	preview := plan.preview
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result := EditUndoResult{OperationID: operationID, PreviewID: previewID, Files: []EditUndoFile{}, Restored: []string{}}
	var firstErr error
	storeCtx, storeCancel := s.historyContext()
	defer storeCancel()
	_, records, _ := s.store.getEditOperation(storeCtx, operationID)
	pathKeys := map[string]string{}
	recordStatus := map[string]string{}
	recordUndo := map[string]string{}
	for _, record := range records {
		key := strings.ToLower(record.Path)
		pathKeys[key] = record.PathKey
		recordStatus[key] = record.Status
		recordUndo[key] = record.UndoStatus
	}
	for _, file := range preview.Files {
		entry := file
		entry.Eligible = false
		lookupKey := strings.ToLower(file.Path)
		item, isTarget := itemsByPath[lookupKey]
		if !file.Eligible || !isTarget {
			if file.Status == "applied" && recordStatus[lookupKey] == "applied" && recordUndo[lookupKey] != "undone" {
				if err := s.store.recordEditUndo(storeCtx, operationID, pathKeys[lookupKey], "skipped", file.Reason); err != nil && firstErr == nil {
					firstErr = err
				}
			}
			result.Files = append(result.Files, entry)
			continue
		}
		entry.Status = "skipped"
		entry.Reason = ""
		node, lookupErr := s.options.workspace.Lookup(item.path)
		if lookupErr != nil {
			entry.Reason = "Файл перемещён, удалён или путь больше не принадлежит базе."
		} else if inspect, inspectErr := s.options.workspace.Inspect(node.ID); inspectErr != nil {
			entry.Reason = "Файл недоступен для чтения."
		} else {
			switch {
			case inspect.Identity != item.expectedIdentity || inspect.Revision != item.expectedRevision:
				entry.Reason = "Файл изменился после просмотра отмены."
			case inspect.ReadOnly:
				entry.Reason = "Файл доступен только для чтения."
			case sameBufferTarget(buffers, node.ID, item.path):
				entry.Reason = "В файле есть несохранённые изменения."
			default:
				_, restoreErr := s.options.workspace.Restore(ctx, vault.RestoreInput{FileID: node.ID,
					ExpectedRevision: inspect.Revision, Raw: item.sourceBytes, OperationID: uuid.NewString()})
				if restoreErr != nil && errors.Is(restoreErr, vault.ErrUncertain) {
					if after, afterErr := s.options.workspace.Inspect(node.ID); afterErr == nil &&
						after.Revision == item.beforeRevision && bytes.Equal(after.Raw, item.sourceBytes) {
						restoreErr = nil
					}
				}
				if restoreErr != nil {
					if errors.Is(restoreErr, vault.ErrUncertain) {
						entry.Status, entry.Reason = "uncertain", "Состояние отмены не определено; файл требует сверки."
						if err := s.store.recordEditUndo(storeCtx, operationID, item.pathKey, "uncertain", entry.Reason); err != nil && firstErr == nil {
							firstErr = err
						}
					} else {
						entry.Status = "skipped"
						switch {
						case errors.Is(restoreErr, vault.ErrConflict), errors.Is(restoreErr, vault.ErrStaleNode):
							entry.Reason = "Файл изменился во время отмены; запись не выполнена."
						case errors.Is(restoreErr, vault.ErrReadOnly):
							entry.Reason = "Файл доступен только для чтения."
						default:
							entry.Reason = "Не удалось восстановить исходную версию файла."
						}
						if err := s.store.recordEditUndo(storeCtx, operationID, item.pathKey, "skipped", entry.Reason); err != nil && firstErr == nil {
							firstErr = err
						}
					}
					result.Files = append(result.Files, entry)
					continue
				}
				after, afterErr := s.options.workspace.Inspect(node.ID)
				if afterErr != nil || after.Revision != item.beforeRevision || !bytes.Equal(after.Raw, item.sourceBytes) {
					entry.Status, entry.Reason = "uncertain", "Итог восстановления не совпадает с исходной ревизией."
					if err := s.store.recordEditUndo(storeCtx, operationID, item.pathKey, "uncertain", entry.Reason); err != nil && firstErr == nil {
						firstErr = err
					}
					result.Files = append(result.Files, entry)
					continue
				}
				entry.Status, entry.Reason = "undone", ""
				if err := s.store.recordEditUndo(storeCtx, operationID, item.pathKey, "undone", ""); err != nil && firstErr == nil {
					firstErr = err
				}
				result.Restored = append(result.Restored, item.path)
				result.Files = append(result.Files, entry)
				continue
			}
		}
		if err := s.store.recordEditUndo(storeCtx, operationID, item.pathKey, "skipped", entry.Reason); err != nil && firstErr == nil {
			firstErr = err
		}
		result.Files = append(result.Files, entry)
	}
	updated, _, err := s.store.getEditOperation(storeCtx, operationID)
	if err == nil {
		result.Operation = updated
	} else if firstErr == nil {
		firstErr = err
	}
	s.mu.Lock()
	if plan := s.undoPlans[previewID]; plan != nil {
		stored := result
		plan.result = &stored
	}
	s.mu.Unlock()
	return result, firstErr
}
