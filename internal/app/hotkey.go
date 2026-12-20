package app

import (
	"errors"

	"atlas/internal/platform"
	"atlas/internal/vault"
)

type hotkeyRegistrar interface {
	Set(accelerator string) error
	Close()
}

type CaptureHotkeyEvent struct {
	SessionID string `json:"sessionId"`
	Seq       uint64 `json:"seq"`
}

type CaptureCallSnapshot struct {
	Pending   bool   `json:"pending"`
	SessionID string `json:"sessionId,omitempty"`
	Seq       uint64 `json:"seq,omitempty"`
}

type AcknowledgeCaptureRequest struct {
	SessionRef
	Seq uint64 `json:"seq"`
}

func failurePtr(failure Failure) *Failure {
	return &failure
}

func SetHotkeyPublisher(a *App, publish func(CaptureHotkeyEvent)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.publishHotkey = publish
	if a.current != nil {
		a.current.captureMu.Lock()
		a.current.publishHotkey = publish
		a.current.captureMu.Unlock()
	}
}

func (a *App) startHotkey(s *active) {
	s.publishHotkey = a.publishHotkey
	s.hotkey = a.newHotkeys(func() { a.hotkeyPressed(s) })
	settings, err := vault.ReadNotesSettings(s.vault.DataDir)
	if err != nil {
		s.hotkeyStatus = HotkeyStatus{Problem: failurePtr(failureFor(err))}
		return
	}
	status := HotkeyStatus{Configured: settings.Hotkey}
	if settings.Hotkey != "" {
		if err := s.hotkey.Set(settings.Hotkey); err != nil {
			status.Problem = failurePtr(failureFor(err))
		} else {
			status.Registered = true
		}
	}
	s.hotkeyStatus = status
}

func (a *App) hotkeyPressed(s *active) {
	s.captureMu.Lock()
	if s.hotkeyStopped {
		s.captureMu.Unlock()
		return
	}
	s.captureSeq++
	seq := s.captureSeq
	s.capturePendingSeq = seq
	publisher := s.publishHotkey
	sessionID := s.id
	s.captureMu.Unlock()
	if publisher != nil {
		publisher(CaptureHotkeyEvent{SessionID: sessionID, Seq: seq})
	}
}

func (a *App) CaptureCall(ref SessionRef) Result[CaptureCallSnapshot] {
	return within(a, ref, func(s *active) (CaptureCallSnapshot, error) {
		s.captureMu.Lock()
		defer s.captureMu.Unlock()
		if s.capturePendingSeq == 0 {
			return CaptureCallSnapshot{Pending: false}, nil
		}
		return CaptureCallSnapshot{Pending: true, SessionID: s.id, Seq: s.capturePendingSeq}, nil
	})
}

func (a *App) AcknowledgeCapture(req AcknowledgeCaptureRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		s.captureMu.Lock()
		defer s.captureMu.Unlock()
		if req.Seq != 0 && req.Seq == s.capturePendingSeq {
			s.capturePendingSeq = 0
		}
		return Done{}, nil
	})
}

func normalizeHotkey(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	spec, err := platform.ParseHotkey(value)
	if err != nil {
		return "", errors.Join(vault.ErrHotkey, err)
	}
	return spec.Text, nil
}
