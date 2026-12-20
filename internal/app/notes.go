package app

import (
	"time"

	"atlas/internal/platform"
	"atlas/internal/vault"
)

type HotkeyStatus struct {
	Configured string   `json:"configured"`
	Registered bool     `json:"registered"`
	Problem    *Failure `json:"problem,omitempty"`
}

type NotesSettingsView struct {
	Settings vault.NotesSettings `json:"settings"`
	Hotkey   HotkeyStatus        `json:"hotkey"`
}

type NotesSettingsRequest struct {
	SessionRef
	DailyMask          string `json:"dailyMask"`
	DailyTemplate      string `json:"dailyTemplate,omitempty"`
	CaptureDestination string `json:"captureDestination"`
	Hotkey             string `json:"hotkey,omitempty"`
}

type TemplatePrepareRequest struct {
	SessionRef
	TemplateID       string `json:"templateId"`
	ExpectedRevision string `json:"expectedRevision,omitempty"`
	SourceText       string `json:"sourceText"`
}

type TemplatePrepareResult struct {
	Template   vault.TemplateInfo       `json:"template"`
	Inspection vault.TemplateInspection `json:"inspection"`
	Fields     []vault.TemplateField    `json:"fields"`
}

type TemplateCopyRequest struct {
	SessionRef
	TemplateID  string `json:"templateId"`
	Name        string `json:"name,omitempty"`
	OperationID string `json:"operationId"`
}

type TemplateCreateRequest struct {
	SessionRef
	OperationID      string            `json:"operationId"`
	TemplateID       string            `json:"templateId"`
	ExpectedRevision string            `json:"expectedRevision,omitempty"`
	ParentPath       string            `json:"parentPath"`
	Name             string            `json:"name"`
	Selection        string            `json:"selection"`
	YAMLValues       map[string]string `json:"yamlValues"`
}

func (a *App) notesSettingsView(s *active) (NotesSettingsView, error) {
	settings, err := vault.ReadNotesSettings(s.vault.DataDir)
	if err != nil {
		return NotesSettingsView{}, err
	}
	status := s.hotkeyStatus
	status.Configured = settings.Hotkey
	if settings.Hotkey == "" {
		status = HotkeyStatus{}
	}
	return NotesSettingsView{Settings: settings, Hotkey: status}, nil
}

func (a *App) NotesSettings(ref SessionRef) Result[NotesSettingsView] {
	return within(a, ref, func(s *active) (NotesSettingsView, error) {
		return a.notesSettingsView(s)
	})
}

func (a *App) SetNotesSettings(req NotesSettingsRequest) Result[NotesSettingsView] {
	return within(a, req.SessionRef, func(s *active) (NotesSettingsView, error) {
		settings := vault.NotesSettings{
			DailyMask: req.DailyMask, DailyTemplate: req.DailyTemplate,
			CaptureDestination: req.CaptureDestination, Hotkey: req.Hotkey,
		}
		if err := vault.ValidateNotesSettings(settings); err != nil {
			return NotesSettingsView{}, err
		}
		normalized, err := normalizeHotkey(settings.Hotkey)
		if err != nil {
			return NotesSettingsView{}, vault.ErrHotkey
		}
		settings.Hotkey = normalized
		current, err := vault.ReadNotesSettings(s.vault.DataDir)
		if err != nil {
			return NotesSettingsView{}, err
		}
		if settings.DailyTemplate != "" && settings.DailyTemplate != current.DailyTemplate {
			if err := s.vault.ValidateDailyTemplate(settings.DailyTemplate); err != nil {
				return NotesSettingsView{}, err
			}
		}
		oldNormalized, err := normalizeHotkey(current.Hotkey)
		if err != nil {
			oldNormalized = current.Hotkey
		}
		if normalized != oldNormalized || (normalized != "" && !s.hotkeyStatus.Registered) {
			if s.hotkey == nil {
				return NotesSettingsView{}, platform.ErrHotkeyClosed
			}
			if err := s.hotkey.Set(normalized); err != nil {
				return NotesSettingsView{}, err
			}
			if err := a.writeNotesSettings(s.vault.DataDir, settings); err != nil {
				rollbackErr := s.hotkey.Set(current.Hotkey)
				if rollbackErr != nil {
					s.hotkeyStatus = HotkeyStatus{Configured: current.Hotkey, Problem: failurePtr(failureFor(rollbackErr))}
				} else if current.Hotkey == "" {
					s.hotkeyStatus = HotkeyStatus{}
				} else {
					s.hotkeyStatus = HotkeyStatus{Configured: current.Hotkey, Registered: true}
				}
				return NotesSettingsView{}, err
			}
			s.hotkeyStatus = HotkeyStatus{Configured: settings.Hotkey, Registered: settings.Hotkey != ""}
		} else {
			if err := a.writeNotesSettings(s.vault.DataDir, settings); err != nil {
				return NotesSettingsView{}, err
			}
			if settings.Hotkey == "" {
				s.hotkeyStatus = HotkeyStatus{}
			} else {
				s.hotkeyStatus.Configured = settings.Hotkey
			}
		}
		if settings.Hotkey == "" {
			s.captureMu.Lock()
			s.capturePendingSeq = 0
			s.captureMu.Unlock()
		}
		return a.notesSettingsView(s)
	})
}

func (a *App) ListTemplates(ref SessionRef) Result[[]vault.TemplateInfo] {
	return within(a, ref, func(s *active) ([]vault.TemplateInfo, error) {
		list, err := s.vault.ListTemplates(s.ctx)
		if err != nil {
			return nil, err
		}
		if list == nil {
			list = []vault.TemplateInfo{}
		}
		return list, nil
	})
}

func (a *App) PrepareTemplate(req TemplatePrepareRequest) Result[TemplatePrepareResult] {
	return within(a, req.SessionRef, func(s *active) (TemplatePrepareResult, error) {
		if len(req.SourceText) > vault.MaxText {
			return TemplatePrepareResult{}, vault.ErrExceeded
		}
		source, err := s.vault.ReadTemplate(req.TemplateID)
		if err != nil {
			return TemplatePrepareResult{}, err
		}
		if req.ExpectedRevision != "" && req.ExpectedRevision != source.Info.Revision {
			return TemplatePrepareResult{}, vault.ErrTemplateChanged
		}
		inspection, err := vault.InspectTemplate(source.Text)
		if err != nil {
			return TemplatePrepareResult{}, err
		}
		fields, err := vault.ExtractTemplateFields(req.SourceText, inspection.YAMLKeys)
		if err != nil {
			return TemplatePrepareResult{}, err
		}
		if fields == nil {
			fields = []vault.TemplateField{}
		}
		return TemplatePrepareResult{Template: source.Info, Inspection: inspection, Fields: fields}, nil
	})
}

func (a *App) markNoteEffect(s *active, operationID string) bool {
	if operationID == "" {
		return true
	}
	if s.noteEffects == nil {
		s.noteEffects = make(map[string]bool)
	}
	if len(s.noteEffects) >= 1000 {
		for id := range s.noteEffects {
			if !s.vault.HasOperation(id) {
				delete(s.noteEffects, id)
			}
		}
	}
	if s.noteEffects[operationID] {
		return false
	}
	s.noteEffects[operationID] = true
	return true
}

func (a *App) applyNoteCreationEffect(s *active, operationID, path string) {
	if !a.markNoteEffect(s, operationID) {
		return
	}
	s.invalidateAttachmentScanLocked()
	if s.index != nil {
		s.index.Notify(path)
	}
	a.scheduleVaultAutoCommit(s, path, path)
}

func (a *App) applyNoteAppendEffect(s *active, operationID, path, revision string, savedAt time.Time, auto bool) {
	if !a.markNoteEffect(s, operationID) {
		return
	}
	s.invalidateAttachmentScanLocked()
	if s.index != nil {
		s.index.Notify(path)
	}
	a.startAutoCommit(s, operationID, path, revision, savedAt, auto)
}

func (a *App) CopyTemplate(req TemplateCopyRequest) Result[vault.NoteResult] {
	return within(a, req.SessionRef, func(s *active) (vault.NoteResult, error) {
		if !s.vault.HasOperation(req.OperationID) {
			if err := s.allowVaultWrite(); err != nil {
				return vault.NoteResult{}, err
			}
		}
		result, err := s.vault.CopyTemplate(s.ctx, vault.CopyTemplateInput{
			TemplateID: req.TemplateID, Name: req.Name, OperationID: req.OperationID,
		})
		if err != nil {
			return vault.NoteResult{}, err
		}
		a.applyNoteCreationEffect(s, req.OperationID, result.Node.Path)
		return result, nil
	})
}

type CapturePrepareRequest struct {
	SessionRef
	OperationID string `json:"operationId"`
	Destination string `json:"destination"`
}

type CaptureRequest struct {
	SessionRef
	OperationID  string `json:"operationId"`
	Destination  string `json:"destination"`
	Text         string `json:"text"`
	NormalizeEOL string `json:"normalizeEol,omitempty"`
}

func (a *App) PrepareCapture(req CapturePrepareRequest) Result[vault.CaptureTarget] {
	return within(a, req.SessionRef, func(s *active) (vault.CaptureTarget, error) {
		return s.vault.PrepareCapture(s.ctx, vault.CapturePrepareInput{OperationID: req.OperationID, Destination: req.Destination})
	})
}

func (a *App) CaptureText(req CaptureRequest) Result[vault.NoteResult] {
	return within(a, req.SessionRef, func(s *active) (vault.NoteResult, error) {
		result, err := s.vault.Capture(s.ctx, vault.CaptureInput{
			OperationID: req.OperationID, Destination: req.Destination, Text: req.Text, NormalizeEOL: req.NormalizeEOL,
		}, s.allowVaultWrite)
		if err != nil {
			return vault.NoteResult{}, err
		}
		if result.Created {
			a.applyNoteCreationEffect(s, req.OperationID, result.Node.Path)
		} else {
			a.applyNoteAppendEffect(s, req.OperationID, result.Node.Path, result.Revision, time.Now(), false)
		}
		return result, nil
	})
}

type OpenTodayRequest struct {
	SessionRef
	OperationID string `json:"operationId"`
}

func (a *App) OpenToday(req OpenTodayRequest) Result[vault.NoteResult] {
	return within(a, req.SessionRef, func(s *active) (vault.NoteResult, error) {
		result, err := s.vault.OpenDaily(s.ctx, vault.OpenDailyInput{OperationID: req.OperationID}, s.allowVaultWrite)
		if err != nil {
			return vault.NoteResult{}, err
		}
		if result.Created {
			a.applyNoteCreationEffect(s, req.OperationID, result.Node.Path)
		}
		return result, nil
	})
}

func (a *App) CreateFromTemplate(req TemplateCreateRequest) Result[vault.NoteResult] {
	return within(a, req.SessionRef, func(s *active) (vault.NoteResult, error) {
		if !s.vault.HasOperation(req.OperationID) {
			if err := s.allowVaultWrite(); err != nil {
				return vault.NoteResult{}, err
			}
		}
		result, err := s.vault.CreateFromTemplate(s.ctx, vault.CreateFromTemplateInput{
			ParentPath: req.ParentPath, Name: req.Name, TemplateID: req.TemplateID,
			ExpectedRevision: req.ExpectedRevision, Selection: req.Selection,
			YAMLValues: req.YAMLValues, OperationID: req.OperationID,
		})
		if err != nil {
			return vault.NoteResult{}, err
		}
		a.applyNoteCreationEffect(s, req.OperationID, result.Node.Path)
		return result, nil
	})
}
