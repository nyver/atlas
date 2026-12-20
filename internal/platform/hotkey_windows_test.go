package platform

import (
	"errors"
	"testing"
)

func TestParseHotkeyCanonicalAndInvalid(t *testing.T) {
	spec, err := ParseHotkey("ctrl+alt+shift+n")
	if err != nil || spec.Modifiers != modControl|modAlt|modShift || spec.Key != 'N' || spec.Text != "Ctrl+Alt+Shift+N" {
		t.Fatalf("parse ctrl+alt+shift+n: %+v, %v", spec, err)
	}
	spec, err = ParseHotkey("Win+F12")
	if err != nil || spec.Modifiers != modWin || spec.Key != 0x7B || spec.Text != "Win+F12" {
		t.Fatalf("parse win+f12: %+v, %v", spec, err)
	}
	for _, value := range []string{"", "N", "Ctrl+", "Ctrl+Ctrl+N", "Ctrl+Alt", "Ctrl+?", "Ctrl+F25", "Meta+N"} {
		if _, err := ParseHotkey(value); !errors.Is(err, ErrHotkeyInvalid) {
			t.Fatalf("invalid hotkey %q accepted: %v", value, err)
		}
	}
}

func TestHotkeyHandlerLifecycleAndClosedSet(t *testing.T) {
	handler := StartHotkey(func() {})
	if err := handler.Set(""); err != nil {
		t.Fatalf("disable on empty handler: %v", err)
	}
	if err := handler.Set("invalid"); !errors.Is(err, ErrHotkeyInvalid) {
		t.Fatalf("invalid hotkey reached registration: %v", err)
	}
	handler.Close()
	handler.Close()
	if err := handler.Set("Ctrl+Alt+Q"); !errors.Is(err, ErrHotkeyClosed) {
		t.Fatalf("closed handler accepted request: %v", err)
	}
}
