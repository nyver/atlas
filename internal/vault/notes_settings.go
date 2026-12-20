package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"atlas/internal/platform"
)

const (
	CaptureInbox = "inbox"
	CaptureToday = "today"
)

var (
	ErrDailyTemplate      = errors.New("invalid daily template")
	ErrCaptureDestination = errors.New("invalid capture destination")
	ErrHotkey             = errors.New("invalid hotkey")
)

type NotesSettings struct {
	DailyMask          string `json:"dailyMask"`
	DailyTemplate      string `json:"dailyTemplate,omitempty"`
	CaptureDestination string `json:"captureDestination"`
	Hotkey             string `json:"hotkey,omitempty"`
}

func DefaultNotesSettings() NotesSettings {
	return NotesSettings{DailyMask: DefaultDailyMask, CaptureDestination: CaptureInbox}
}

func validTemplateFileName(name string) bool {
	return name != "" && path.Base(name) == name && strings.EqualFold(path.Ext(name), ".md") &&
		len(name) > len(path.Ext(name)) && allowedName(name)
}

func ValidateNotesSettings(settings NotesSettings) error {
	if err := ValidateDailyMask(settings.DailyMask); err != nil {
		return ErrDailyMask
	}
	if settings.DailyTemplate != "" && !validTemplateFileName(settings.DailyTemplate) {
		return ErrDailyTemplate
	}
	if settings.CaptureDestination != CaptureInbox && settings.CaptureDestination != CaptureToday {
		return ErrCaptureDestination
	}
	if settings.Hotkey != "" {
		if _, err := platform.ParseHotkey(settings.Hotkey); err != nil {
			return ErrHotkey
		}
	}
	return nil
}

func ReadNotesSettings(home string) (NotesSettings, error) {
	result := DefaultNotesSettings()
	fields, err := ReadConfig(home)
	if err != nil {
		return result, err
	}
	raw, present := fields["notes"]
	if !present {
		return result, nil
	}
	var stored struct {
		DailyMask          *string `json:"dailyMask"`
		DailyTemplate      *string `json:"dailyTemplate"`
		CaptureDestination *string `json:"captureDestination"`
		Hotkey             *string `json:"hotkey"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return result, ErrConfig
	}
	if stored.DailyMask != nil {
		result.DailyMask = *stored.DailyMask
	}
	if stored.DailyTemplate != nil {
		result.DailyTemplate = *stored.DailyTemplate
	}
	if stored.CaptureDestination != nil {
		result.CaptureDestination = *stored.CaptureDestination
	}
	if stored.Hotkey != nil {
		result.Hotkey = *stored.Hotkey
	}
	if err := ValidateNotesSettings(result); err != nil {
		return DefaultNotesSettings(), fmt.Errorf("%w: %v", ErrConfig, err)
	}
	return result, nil
}

func WriteNotesSettings(home string, settings NotesSettings) error {
	if err := ValidateNotesSettings(settings); err != nil {
		return fmt.Errorf("%w: %v", ErrConfig, err)
	}
	fields, err := ReadConfig(home)
	if err != nil {
		return err
	}
	if fields == nil {
		fields = map[string]json.RawMessage{"schemaVersion": json.RawMessage("1")}
	}
	if _, present := fields["schemaVersion"]; !present {
		fields["schemaVersion"] = json.RawMessage("1")
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	fields["notes"] = encoded
	return WriteConfig(home, fields)
}
