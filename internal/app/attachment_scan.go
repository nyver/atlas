package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"atlas/internal/vault"
	"github.com/google/uuid"
)

type AttachmentScanStatus struct {
	JobID        string `json:"jobId"`
	State        string `json:"state"`
	Running      bool   `json:"running"`
	Available    bool   `json:"available"`
	Stale        bool   `json:"stale"`
	Partial      bool   `json:"partial"`
	Phase        string `json:"phase,omitempty"`
	ScannedNotes int    `json:"scannedNotes"`
	ScannedFiles int    `json:"scannedFiles"`
	Buffers      int    `json:"buffers"`
	Seq          uint64 `json:"seq"`
	Code         string `json:"code,omitempty"`
}

type AttachmentScanEvent struct {
	SessionID string               `json:"sessionId"`
	JobID     string               `json:"jobId"`
	Topic     string               `json:"topic"`
	Seq       uint64               `json:"seq"`
	Data      AttachmentScanStatus `json:"data"`
}

type attachmentPageCursor struct {
	key    string
	offset int
}

type attachmentScanTask struct {
	id        string
	sessionID string
	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	publish   func(AttachmentScanEvent)
	mu        sync.Mutex
	status    AttachmentScanStatus
	result    *vault.AttachmentAnalysisResult
	valid     bool
	stale     bool
	seq       uint64
	cursors   map[string]attachmentPageCursor
	lastEmit  time.Time
}

func (t *attachmentScanTask) snapshotStatus() AttachmentScanStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

func (t *attachmentScanTask) emit(topic string, update func(*AttachmentScanStatus), force bool) {
	t.mu.Lock()
	now := time.Now()
	if update != nil {
		update(&t.status)
	}
	if !force && now.Sub(t.lastEmit) < 100*time.Millisecond {
		t.mu.Unlock()
		return
	}
	t.lastEmit = now
	t.seq++
	t.status.Seq = t.seq
	data := t.status
	event := AttachmentScanEvent{SessionID: t.sessionID, JobID: t.id, Topic: topic, Seq: t.seq, Data: data}
	publish := t.publish
	t.mu.Unlock()
	if publish != nil {
		publish(event)
	}
}

func (t *attachmentScanTask) invalidate() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stale = true
	t.valid = false
	t.result = nil
	t.cursors = map[string]attachmentPageCursor{}
	if t.status.Running {
		t.status.Stale = true
		t.status.Partial = true
	} else {
		t.status.Available = false
		t.status.Stale = true
		t.status.Partial = true
	}
}

func (t *attachmentScanTask) run(plan vault.AttachmentScanPlan) {
	defer close(t.done)
	t.emit("attachments.progress", func(status *AttachmentScanStatus) {
		status.State = "running"
		status.Running = true
		status.Available = false
		status.Stale = false
	}, true)
	result, err := plan.Run(t.ctx, func(progress vault.AttachmentScanProgress) {
		t.emit("attachments.progress", func(status *AttachmentScanStatus) {
			status.Phase = progress.Phase
			status.ScannedNotes = progress.ScannedNotes
			status.ScannedFiles = progress.ScannedFiles
			status.Buffers = progress.Buffers
		}, false)
	})
	if errors.Is(err, context.Canceled) {
		t.emit("attachments.ready", func(status *AttachmentScanStatus) {
			status.State = "cancelled"
			status.Running = false
			status.Available = false
			status.Code = "CANCELLED"
		}, true)
		return
	}
	if err != nil {
		t.emit("attachments.failed", func(status *AttachmentScanStatus) {
			status.State = "error"
			status.Running = false
			status.Available = false
			status.Code = "SCAN_FAILED"
		}, true)
		return
	}
	t.mu.Lock()
	stale := t.stale
	var stored *vault.AttachmentAnalysisResult
	if !stale {
		copied := result
		stored = &copied
	}
	t.result = stored
	t.valid = !stale
	t.status.Running = false
	t.status.State = "ready"
	t.status.Available = !stale
	t.status.Stale = stale
	t.status.Partial = result.Partial || stale
	t.status.ScannedNotes = result.ScannedNotes
	t.status.ScannedFiles = result.ScannedFiles
	t.status.Buffers = result.Buffers
	t.status.Phase = "done"
	t.status.Seq = t.seq
	t.mu.Unlock()
	t.emit("attachments.ready", nil, true)
}

type AttachmentScanRequest struct {
	SessionRef
	Buffers []vault.OpenNoteBuffer `json:"buffers,omitempty"`
}

func (a *App) StartAttachmentScan(req AttachmentScanRequest) Result[AttachmentScanStatus] {
	return within(a, req.SessionRef, func(s *active) (AttachmentScanStatus, error) {
		plan, err := s.vault.PrepareAttachmentScan(vault.AttachmentAnalysisInput{Buffers: req.Buffers})
		if err != nil {
			return AttachmentScanStatus{}, err
		}
		s.attachmentMu.Lock()
		old := s.attachmentScan
		s.attachmentMu.Unlock()
		if old != nil {
			old.cancel()
			<-old.done
		}
		ctx, cancel := context.WithCancel(s.ctx)
		id := uuid.NewString()
		task := &attachmentScanTask{
			id: id, sessionID: s.id, ctx: ctx, cancel: cancel, done: make(chan struct{}),
			publish: s.publishAttachmentScan, cursors: make(map[string]attachmentPageCursor),
			status: AttachmentScanStatus{JobID: id, State: "running", Running: true},
		}
		s.attachmentMu.Lock()
		s.attachmentScan = task
		s.attachmentMu.Unlock()
		go task.run(plan)
		return task.snapshotStatus(), nil
	})
}

func (a *App) CancelAttachmentScan(req JobRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		if !validOpaqueID(req.JobID) {
			return Done{}, vault.ErrOperation
		}
		s.attachmentMu.Lock()
		task := s.attachmentScan
		s.attachmentMu.Unlock()
		if task == nil {
			return Done{}, vault.ErrCursor
		}
		task.mu.Lock()
		id := task.id
		running := task.status.Running
		task.mu.Unlock()
		if req.JobID != id {
			return Done{}, vault.ErrCursor
		}
		if running {
			task.cancel()
		}
		return Done{}, nil
	})
}

func (a *App) AttachmentScanStatus(req JobRequest) Result[AttachmentScanStatus] {
	return within(a, req.SessionRef, func(s *active) (AttachmentScanStatus, error) {
		s.attachmentMu.Lock()
		task := s.attachmentScan
		s.attachmentMu.Unlock()
		if task == nil {
			return AttachmentScanStatus{State: "idle", Code: "IDLE"}, nil
		}
		if req.JobID != "" && req.JobID != task.id {
			return AttachmentScanStatus{}, vault.ErrCursor
		}
		return task.snapshotStatus(), nil
	})
}

type AttachmentPageRequest struct {
	SessionRef
	JobID  string `json:"jobId"`
	Kind   string `json:"kind"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

type AttachmentPageItem struct {
	Type         string                  `json:"type"`
	Path         string                  `json:"path"`
	ExpectedPath string                  `json:"expectedPath,omitempty"`
	Kind         string                  `json:"kind,omitempty"`
	Revision     string                  `json:"revision,omitempty"`
	Used         bool                    `json:"used"`
	Unused       bool                    `json:"unused,omitempty"`
	Ambiguous    bool                    `json:"ambiguous,omitempty"`
	Usages       []vault.AttachmentUsage `json:"usages"`
}

type AttachmentPage struct {
	JobID        string                 `json:"jobId"`
	Kind         string                 `json:"kind"`
	Items        []AttachmentPageItem   `json:"items"`
	NextCursor   string                 `json:"nextCursor"`
	Partial      bool                   `json:"partial"`
	Stale        bool                   `json:"stale"`
	Folders      []string               `json:"folders"`
	Buffers      int                    `json:"buffers"`
	ScannedNotes int                    `json:"scannedNotes"`
	ScannedFiles int                    `json:"scannedFiles"`
	Skipped      []vault.AttachmentSkip `json:"skipped"`
}

func (a *App) AttachmentPage(req AttachmentPageRequest) Result[AttachmentPage] {
	return within(a, req.SessionRef, func(s *active) (AttachmentPage, error) {
		if !validOpaqueID(req.JobID) || req.Limit < 1 || req.Limit > 200 {
			return AttachmentPage{}, vault.ErrOperation
		}
		kind := req.Kind
		if kind == "" {
			kind = "files"
		}
		if kind != "files" && kind != "unused" && kind != "missing" {
			return AttachmentPage{}, vault.ErrOperation
		}
		s.attachmentMu.Lock()
		task := s.attachmentScan
		s.attachmentMu.Unlock()
		if task == nil {
			return AttachmentPage{}, vault.ErrCursor
		}
		task.mu.Lock()
		defer task.mu.Unlock()
		if task.id != req.JobID || !task.valid || task.result == nil || task.stale {
			return AttachmentPage{}, vault.ErrCursor
		}
		result := task.result
		items := make([]AttachmentPageItem, 0)
		switch kind {
		case "files":
			for _, file := range result.Files {
				items = append(items, AttachmentPageItem{Type: "file", Path: file.Path, Kind: file.Kind,
					Revision: file.Revision, Used: file.Used, Unused: file.Unused, Ambiguous: file.Ambiguous,
					Usages: file.Usages})
			}
		case "unused":
			if !result.Partial {
				for _, file := range result.Files {
					if file.Unused && !file.Used && !file.Ambiguous {
						items = append(items, AttachmentPageItem{Type: "file", Path: file.Path, Kind: file.Kind,
							Revision: file.Revision, Unused: true, Usages: file.Usages})
					}
				}
			}
		case "missing":
			for _, missing := range result.Missing {
				items = append(items, AttachmentPageItem{Type: "missing", Path: missing.ExpectedPath,
					ExpectedPath: missing.ExpectedPath, Kind: "missing", Usages: missing.Usages})
			}
		}
		key := "attachments:" + kind
		offset := 0
		if req.Cursor != "" {
			stored, ok := task.cursors[req.Cursor]
			if !ok || stored.key != key {
				return AttachmentPage{}, vault.ErrCursor
			}
			offset = stored.offset
		}
		if offset > len(items) {
			return AttachmentPage{}, vault.ErrCursor
		}
		page := AttachmentPage{JobID: task.id, Kind: kind, Items: []AttachmentPageItem{},
			Partial: result.Partial, Stale: task.stale, Folders: append([]string(nil), result.Folders...),
			Buffers: result.Buffers, ScannedNotes: result.ScannedNotes, ScannedFiles: result.ScannedFiles,
			Skipped: append([]vault.AttachmentSkip{}, result.Skipped...)}
		end := offset + req.Limit
		if end > len(items) {
			end = len(items)
		}
		page.Items = append(page.Items, items[offset:end]...)
		if end < len(items) {
			if len(task.cursors) >= 1000 {
				clear(task.cursors)
			}
			next := uuid.NewString()
			task.cursors[next] = attachmentPageCursor{key: key, offset: end}
			page.NextCursor = next
		}
		return page, nil
	})
}

func (s *active) invalidateAttachmentScanLocked() {
	s.attachmentMu.Lock()
	task := s.attachmentScan
	s.attachmentMu.Unlock()
	if task != nil {
		task.invalidate()
	}
}

func (a *App) invalidateAttachmentFor(s *active) {
	if s.ctx.Err() == nil {
		s.invalidateAttachmentScanLocked()
	}
}
