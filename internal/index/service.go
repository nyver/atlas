package index

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"atlas/internal/document"
	"atlas/internal/platform"
	"atlas/internal/search"
	"atlas/internal/vault"
	"github.com/fsnotify/fsnotify"
	"github.com/google/uuid"
)

const (
	queueLimit     = 4096
	debounce       = 300 * time.Millisecond
	reconcileEvery = 5 * time.Minute
)

type Source interface {
	Relative(absolute string) (string, bool)
	Enumerate(context.Context, string, func(string), func(vault.IndexEntry) error) error
	Inspect(relative string) (vault.IndexEntry, error)
	Read(context.Context, string) (document.Snapshot, error)
}

type Status struct {
	JobID      string `json:"jobId"`
	State      string `json:"state"`
	Running    bool   `json:"running"`
	Available  bool   `json:"available"`
	Partial    bool   `json:"partial"`
	Scanned    int    `json:"scanned"`
	Indexed    int    `json:"indexed"`
	Skipped    int    `json:"skipped"`
	Failed     int    `json:"failed"`
	Generation uint64 `json:"generation"`
	Seq        uint64 `json:"seq"`
	Code       string `json:"code"`
}

type Event struct {
	SessionID string `json:"sessionId"`
	JobID     string `json:"jobId"`
	Topic     string `json:"topic"`
	Seq       uint64 `json:"seq"`
	Data      Status `json:"data"`
}

type SearchPage struct {
	Items      []Hit  `json:"items"`
	NextCursor string `json:"nextCursor"`
	Generation uint64 `json:"generation"`
	Partial    bool   `json:"partial"`
}

type SearchInput struct {
	Raw, Scope, ExactPath, Cursor, ExactTag string
	Limit                                   int
	NamesOnly                               bool
}

type pageCursor struct {
	key        string
	generation uint64
	offset     int
	kind       string
	target     string
}

type job struct {
	ctx      context.Context
	cancel   context.CancelFunc
	id, kind string
}

type refreshRequest struct {
	ctx   context.Context
	paths []string
	reply chan error
}

type Service struct {
	ctx             context.Context
	cancel          context.CancelFunc
	done            chan struct{}
	sessionID, home string
	source          Source
	emit            func(Event)

	dbMu       sync.RWMutex
	active     *store
	loadErr    error
	generation uint64
	pointer    databasePointer

	mu          sync.Mutex
	lastSuccess time.Time
	status      Status
	current     *job
	protected   bool
	pending     map[string]string
	opened      map[string]int64
	overflow    bool
	cursors     map[string]pageCursor
	wake        chan struct{}
	requests    chan *job
	refreshes   chan refreshRequest

	cmdMu    sync.Mutex
	commands map[string]CommandEntry

	mentionMu sync.Mutex
	mentions  map[string]*mentionTask
	mentionWG sync.WaitGroup
}

// CommandEntry is a user AI command observed during the scan pass. The
// registry lives in session memory and follows the index, not the database.
type CommandEntry struct {
	Path     string           `json:"path"`
	Revision string           `json:"revision"`
	Command  document.Command `json:"command"`
}

func (s *Service) rememberCommand(path string, snapshot *document.Snapshot) {
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	if snapshot == nil || snapshot.Command == nil {
		delete(s.commands, path)
		return
	}
	if s.commands == nil {
		s.commands = make(map[string]CommandEntry)
	}
	s.commands[path] = CommandEntry{Path: path, Revision: snapshot.Revision, Command: *snapshot.Command}
}

// Commands lists the command files seen by the latest scan and refreshes.
func (s *Service) Commands() []CommandEntry {
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	entries := make([]CommandEntry, 0, len(s.commands))
	for _, entry := range s.commands {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b CommandEntry) int { return strings.Compare(a.Path, b.Path) })
	return entries
}

func Start(ctx context.Context, sessionID, home string, source Source, emit func(Event)) *Service {
	ctx, cancel := context.WithCancel(ctx)
	s := &Service{
		ctx: ctx, cancel: cancel, done: make(chan struct{}), sessionID: sessionID, home: home,
		source: source, emit: emit, pending: make(map[string]string), opened: make(map[string]int64), cursors: make(map[string]pageCursor),
		wake: make(chan struct{}, 1), requests: make(chan *job, 1), refreshes: make(chan refreshRequest, 1),
	}
	first := s.newJob("scanning")
	go s.run(first)
	return s
}

func (s *Service) Close() {
	s.cancel()
	<-s.done
	s.stopMentionTasks()
}

func (s *Service) Status(jobID string) (Status, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if jobID != "" && jobID != s.status.JobID {
		return Status{}, ErrCursor
	}
	status := s.status
	if s.active != nil && s.active.corrupt.Load() {
		status.Available, status.Partial, status.Code = false, true, "INDEX_CORRUPT"
	}
	return status, nil
}

func (s *Service) Rebuild() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return Status{}, err
	}
	if s.protected {
		return Status{}, ErrSchema
	}
	if s.current != nil {
		return Status{}, ErrBusy
	}
	s.requests <- s.newJob("rebuilding")
	return s.status, nil
}

func (s *Service) Cancel(jobID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil && jobID == s.status.JobID {
		return nil
	}
	if s.current == nil || jobID != s.current.id {
		return ErrCursor
	}
	s.current.cancel()
	return nil
}

// Notify accepts an advisory relative path from a confirmed save or watcher.
func (s *Service) Notify(relative string) (queued bool) {
	if relative != "." && !vault.IndexPathAllowed(relative) {
		return true
	}
	s.mu.Lock()
	key := fileKey(relative)
	if !s.overflow {
		if _, exists := s.pending[key]; !exists && len(s.pending) >= queueLimit {
			clear(s.pending)
			s.overflow = true
		} else {
			s.pending[key] = relative
		}
	}
	queued = !s.overflow
	s.mu.Unlock()
	s.signal()
	return queued
}

func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) RememberOpened(relative string) {
	if !vault.IndexPathAllowed(relative) {
		return
	}
	s.mu.Lock()
	if len(s.opened) >= 1000 {
		clear(s.opened)
	}
	s.opened[fileKey(relative)] = time.Now().UnixNano()
	s.mu.Unlock()
	s.signal()
}

func (s *Service) drainOpened() map[string]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	opened := s.opened
	s.opened = make(map[string]int64)
	return opened
}

func (s *Service) requestReconcile() {
	s.mu.Lock()
	s.overflow = true
	clear(s.pending)
	s.mu.Unlock()
	s.signal()
}

func (s *Service) Reconcile() {
	s.requestReconcile()
}

func (s *Service) drain() ([]string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]string, 0, len(s.pending))
	for _, name := range s.pending {
		items = append(items, name)
	}
	clear(s.pending)
	full := s.overflow
	s.overflow = false
	slices.Sort(items)
	return items, full
}

// newJob is called by the worker or while mu is held.
func (s *Service) newJob(kind string) *job {
	ctx, cancel := context.WithCancel(s.ctx)
	current := &job{ctx: ctx, cancel: cancel, id: uuid.NewString(), kind: kind}
	s.current = current
	s.status = Status{
		JobID: current.id, State: kind, Running: true, Available: s.status.Available,
		Partial: true, Generation: s.status.Generation,
	}
	return current
}

func (s *Service) statusEvent(kind string, update func(*Status)) {
	s.mu.Lock()
	update(&s.status)
	s.status.Seq++
	status := s.status
	s.mu.Unlock()
	if s.emit != nil && s.ctx.Err() == nil {
		s.emit(Event{s.sessionID, status.JobID, kind, status.Seq, status})
	}
}

func (s *Service) finish(work *job, counts Status, err error) {
	work.cancel()
	s.dbMu.RLock()
	available, generation := s.active != nil && !s.active.corrupt.Load(), s.generation
	s.dbMu.RUnlock()
	s.statusEvent(topic(err), func(status *Status) {
		s.current = nil
		status.Available, status.Generation = available, generation
		status.Running, status.Scanned, status.Indexed = false, counts.Scanned, counts.Indexed
		status.Skipped, status.Failed = counts.Skipped, counts.Failed
		status.State, status.Code = "ready", ""
		status.Partial = counts.Partial
		if err == nil {
			s.lastSuccess = time.Now()
		}
		if err != nil {
			status.Partial = true
			status.State, status.Code = "error", statusCode(err)
			if errors.Is(err, context.Canceled) {
				status.State = "cancelled"
			}
			if errors.Is(err, ErrSchema) {
				s.protected = true
			}
		}
	})
}

func topic(err error) string {
	if err != nil && !errors.Is(err, context.Canceled) {
		return "job.failed"
	}
	return "index.ready"
}

func statusCode(err error) string {
	switch {
	case errors.Is(err, ErrSchema):
		return "INDEX_SCHEMA"
	case errors.Is(err, ErrCorrupt):
		return "INDEX_CORRUPT"
	case errors.Is(err, context.Canceled):
		return "CANCELLED"
	case errors.Is(err, ErrBusy):
		return "INDEX_BUSY"
	default:
		return "INDEX_UNAVAILABLE"
	}
}

func (s *Service) run(first *job) {
	defer close(s.done)
	defer func() {
		s.dbMu.Lock()
		defer s.dbMu.Unlock()
		if s.active != nil {
			_ = s.active.close()
			s.active = nil
		}
	}()
	watcher, err := fsnotify.NewBufferedWatcher(queueLimit)
	if err == nil {
		done := make(chan struct{})
		go s.watch(watcher, done)
		defer func() {
			_ = watcher.Close()
			<-done
		}()
	}
	s.runInitial(first, watcher)

	ticker := time.NewTicker(reconcileEvery)
	defer ticker.Stop()
	timer := time.NewTimer(debounce)
	timer.Stop()
	defer timer.Stop()
	var changes <-chan time.Time
	for {
		select {
		case <-s.ctx.Done():
			return
		case work := <-s.requests:
			counts, err := s.rebuild(work, watcher)
			s.finish(work, counts, err)
		case work := <-s.refreshes:
			work.reply <- s.refresh(work.ctx, work.paths)
		case <-ticker.C:
			s.requestReconcile()
		case <-s.wake:
			if changes == nil {
				timer.Reset(debounce)
				changes = timer.C
			}
		case <-changes:
			changes = nil
			s.update(watcher)
		}
	}
}

func (s *Service) watch(watcher *fsnotify.Watcher, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case <-s.ctx.Done():
			return
		case event, open := <-watcher.Events:
			if !open {
				return
			}
			if relative, ok := s.source.Relative(event.Name); ok {
				// Windows reports the watched parent's timestamp change as a Write
				// alongside the file events. Directory create, rename and removal
				// still trigger reconciliation through their own events.
				if event.Op == fsnotify.Write {
					if relative == "." || slices.ContainsFunc(watcher.WatchList(), func(directory string) bool {
						return strings.EqualFold(directory, event.Name)
					}) {
						continue
					}
					// The initial walk may not have reached this directory yet.
					entry, err := s.source.Inspect(relative)
					if err == nil && entry.Err == nil && entry.Directory {
						continue
					}
				}
				s.Notify(relative)
			}
		case _, open := <-watcher.Errors:
			if !open {
				return
			}
			s.requestReconcile()
		}
	}
}

func (s *Service) runInitial(work *job, watcher *fsnotify.Watcher) {
	catalogue, pointer, err := s.load(work.ctx)
	if err != nil {
		s.dbMu.Lock()
		s.loadErr = err
		s.dbMu.Unlock()
		s.finish(work, Status{}, err)
		return
	}
	s.dbMu.Lock()
	s.active, s.pointer = catalogue, pointer
	s.generation++
	legacy := catalogue.version < currentSchemaVersion
	s.dbMu.Unlock()
	s.statusEvent("index.progress", func(status *Status) { status.Available = true })
	if legacy {
		// Keep the v1 generation readable for existing search consumers while a
		// complete v2 generation is built from Markdown and swapped in atomically.
		// The v1 file is never modified in place and stays available on failure or
		// cancellation, so reopening or Retry can start a fresh rebuild.
		counts, err := s.rebuild(work, watcher)
		s.finish(work, counts, err)
		return
	}
	counts, err := s.scan(work.ctx, catalogue, watcher, true)
	s.finish(work, counts, err)
}

func (s *Service) update(watcher *fsnotify.Watcher) {
	items, full := s.drain()
	if s.active == nil {
		return
	}
	if s.active.version < currentSchemaVersion {
		// A legacy v1 generation is read-only for the new build: never mutate it
		// in place. A fresh v2 generation is created by Rebuild or the next open.
		return
	}
	opened := s.drainOpened()
	if len(items) == 0 && !full {
		if len(opened) > 0 && s.write(true, func() error { return s.active.markOpened(s.ctx, opened) }) == nil {
			s.statusEvent("index.ready", func(status *Status) { status.Generation = s.generation })
		}
		return
	}
	s.mu.Lock()
	if s.current != nil {
		s.mu.Unlock()
		s.requestReconcile()
		return
	}
	work := s.newJob("updating")
	s.mu.Unlock()
	counts := Status{}
	var err error
	if !full {
		full, err = s.applyEvents(work.ctx, s.active, items, true)
	}
	if err == nil && full {
		counts, err = s.scan(work.ctx, s.active, watcher, true)
	} else if err == nil {
		err = s.active.reader.QueryRowContext(work.ctx, `SELECT count(*),
			coalesce(sum(state='ready'),0),coalesce(sum(state='skipped'),0),coalesce(sum(state IN ('stale','error')),0)
			FROM files`).Scan(&counts.Scanned, &counts.Indexed, &counts.Skipped, &counts.Failed)
		counts.Partial = counts.Failed != 0 || counts.Skipped != 0 || watcher == nil
	}
	if err == nil && len(opened) > 0 {
		err = s.write(true, func() error { return s.active.markOpened(work.ctx, opened) })
	}
	s.finish(work, counts, err)
}

func (s *Service) write(active bool, run func() error) error {
	if !active {
		return run()
	}
	s.dbMu.Lock()
	defer s.dbMu.Unlock()
	if err := run(); err != nil {
		return s.active.checked(err)
	}
	s.generation++
	return nil
}

func (s *Service) scan(ctx context.Context, catalogue *store, watcher *fsnotify.Watcher, active bool) (Status, error) {
	seen := time.Now().UnixNano()
	counts := Status{Partial: watcher == nil}
	var incomplete []string
	dirs := []string{"."}
	batch := make([]change, 0, 64)
	lastProgress := time.Now()
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := s.write(active, func() error { return catalogue.apply(ctx, batch, seen, active) })
		batch = batch[:0]
		if time.Since(lastProgress) >= 200*time.Millisecond {
			lastProgress = time.Now()
			s.statusEvent("index.progress", func(status *Status) {
				status.Scanned, status.Indexed, status.Skipped, status.Failed = counts.Scanned, counts.Indexed, counts.Skipped, counts.Failed
			})
		}
		return err
	}
	for len(dirs) != 0 {
		if err := ctx.Err(); err != nil {
			return counts, err
		}
		relative := dirs[len(dirs)-1]
		dirs = dirs[:len(dirs)-1]
		var entries []vault.IndexEntry
		err := s.source.Enumerate(ctx, relative, func(absolute string) {
			if watcher != nil {
				if err := watcher.Add(absolute); err != nil {
					counts.Partial = true
				}
			}
		}, func(entry vault.IndexEntry) error {
			entries = append(entries, entry)
			return nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return counts, ctx.Err()
			}
			incomplete = append(incomplete, relative)
			counts.Failed++
			continue
		}
		for _, entry := range entries {
			if entry.Directory {
				if entry.Err == nil {
					dirs = append(dirs, entry.Path)
				} else {
					incomplete = append(incomplete, entry.Path)
					counts.Failed++
				}
				continue
			}
			counts.Scanned++
			item := change{path: entry.Path, state: "error", code: "UNREADABLE"}
			var snap document.Snapshot
			var readErr error
			if entry.Err == nil {
				snap, readErr = s.source.Read(ctx, entry.Path)
			}
			switch {
			case entry.Err != nil:
				counts.Failed++
			case readErr == nil:
				item.snapshot = &snap
				counts.Indexed++
			case errors.Is(readErr, vault.ErrExceeded), errors.Is(readErr, vault.ErrUnsupported):
				item.state, item.code = "skipped", "UNSUPPORTED"
				counts.Skipped++
			default:
				counts.Failed++
				if errors.Is(readErr, vault.ErrConflict) {
					s.Notify(entry.Path)
				}
			}
			s.rememberCommand(entry.Path, item.snapshot)
			batch = append(batch, item)
			if len(batch) == cap(batch) {
				if err := flush(); err != nil {
					return counts, err
				}
			}
		}
	}
	if err := flush(); err != nil {
		return counts, err
	}
	unseen, err := catalogue.unseen(ctx, seen)
	if err != nil {
		return counts, err
	}
	for _, missing := range unseen {
		if err := ctx.Err(); err != nil {
			return counts, err
		}
		if slices.ContainsFunc(incomplete, func(branch string) bool { return insideBranch(missing, branch) }) {
			continue
		}
		absent, recheck := s.confirmAbsence(missing)
		if !absent {
			incomplete = append(incomplete, missing)
			counts.Failed++
		} else {
			s.rememberCommand(missing, nil)
		}
		if recheck {
			s.Notify(missing)
		}
	}
	counts.Partial = counts.Partial || counts.Failed != 0 || counts.Skipped != 0
	return counts, s.write(active, func() error { return catalogue.finalizeScan(ctx, seen, incomplete) })
}

func insideBranch(relative, branch string) bool {
	name, prefix := fileKey(relative), fileKey(branch)
	return prefix == "." || name == prefix || strings.HasPrefix(name, prefix+"/")
}

func (s *Service) confirmAbsence(relative string) (absent, recheck bool) {
	for current := relative; current != "."; current = path.Dir(current) {
		entry, err := s.source.Inspect(current)
		if err == nil {
			return errors.Is(entry.Err, fs.ErrNotExist), current == relative && entry.Err == nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return false, false
		}
	}
	return false, false
}

func (s *Service) applyEvents(ctx context.Context, catalogue *store, paths []string, active bool) (bool, error) {
	generation := time.Now().UnixNano()
	for portion := range slices.Chunk(paths, 64) {
		var entries []change
		for _, relative := range portion {
			if relative == "." {
				return true, nil
			}
			entry, err := s.source.Inspect(relative)
			if entry.Directory || err != nil || errors.Is(entry.Err, platform.ErrBoundary) {
				return true, nil
			}
			item := change{path: relative, state: "error", code: "UNREADABLE"}
			switch {
			case errors.Is(entry.Err, fs.ErrNotExist):
				// This may be a removed directory. Verify its descendants with a full scan.
				var folder int
				key := fileKey(relative)
				if err := catalogue.reader.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM files WHERE path_key>=? AND path_key<?)`,
					key+"/", key+"0").Scan(&folder); err != nil {
					return false, err
				}
				if folder != 0 {
					return true, nil
				}
				item.state = "delete"
			case entry.Err == nil:
				snap, err := s.source.Read(ctx, relative)
				switch {
				case err == nil:
					item.snapshot = &snap
				case errors.Is(err, vault.ErrExceeded), errors.Is(err, vault.ErrUnsupported):
					item.state, item.code = "skipped", "UNSUPPORTED"
				case errors.Is(err, vault.ErrConflict):
					s.Notify(relative)
				}
			}
			s.rememberCommand(relative, item.snapshot)
			entries = append(entries, item)
		}
		if len(entries) != 0 {
			if err := s.write(active, func() error { return catalogue.apply(ctx, entries, generation, true) }); err != nil {
				return false, err
			}
		}
	}
	return false, nil
}

func (s *Service) Search(ctx context.Context, input SearchInput) (SearchPage, error) {
	query, err := parseSearch(input)
	if err != nil {
		return SearchPage{}, err
	}
	if input.Limit < 1 || input.Limit > 30 {
		return SearchPage{}, search.ErrQuery
	}
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.active == nil || s.active.corrupt.Load() {
		return SearchPage{}, s.unavailable()
	}
	key := fmt.Sprintf("search:%t:%q:%q:%q:%q", input.NamesOnly, input.Raw, input.Scope, input.ExactPath, input.ExactTag)
	offset, err := s.pageOffset(input.Cursor, key)
	if err != nil {
		return SearchPage{}, err
	}
	s.mu.Lock()
	partial := s.status.Partial || s.status.Running
	s.mu.Unlock()
	items, err := s.active.search(ctx, query, input.Scope, input.ExactPath, input.Limit+1, offset)
	if err != nil {
		return SearchPage{}, s.active.checked(err)
	}
	result := SearchPage{Items: items, Generation: s.generation, Partial: partial}
	if len(items) > input.Limit {
		result.Items = items[:input.Limit]
		result.NextCursor = s.nextPage(key, offset+input.Limit)
	}
	return result, nil
}

// Both cursor methods require dbMu to be held by the caller.
func (s *Service) pageOffset(cursor, key string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.cursors[cursor]
	if !ok || stored.key != key || stored.generation != s.generation {
		return 0, ErrCursor
	}
	return stored.offset, nil
}

func (s *Service) nextPage(key string, offset int) string {
	id := uuid.NewString()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cursors) >= 1000 {
		clear(s.cursors)
	}
	s.cursors[id] = pageCursor{key: key, generation: s.generation, offset: offset}
	return id
}

func (s *Service) Resolve(ctx context.Context, source, raw string, wiki bool) (Resolution, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.active == nil || s.active.corrupt.Load() {
		return Resolution{}, s.unavailable()
	}
	value, err := s.active.resolve(ctx, source, raw, wiki)
	return value, s.active.checked(err)
}

// IncomingForRewrite lists indexed backlinks of a moved path so the vault can
// rewrite their targets. The index must still describe the pre-move state.
func (s *Service) IncomingForRewrite(ctx context.Context, relative string) ([]vault.IncomingLink, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.active == nil || s.active.corrupt.Load() {
		return nil, s.unavailable()
	}
	items, err := s.active.incomingForRewrite(ctx, relative)
	return items, s.active.checked(err)
}

func (s *Service) Info(ctx context.Context, relative string) (DocumentInfo, error) {
	return readIndex(s, func(store *store, generation uint64, partial bool) (DocumentInfo, error) {
		info, err := store.documentInfo(ctx, relative)
		if err != nil {
			return info, err
		}
		info.Generation, info.Partial = generation, partial
		if len(info.Backlinks) > linkPageLimit {
			info.Backlinks = info.Backlinks[:linkPageLimit]
			info.IncomingCursor = s.nextPage(linkPageKey(relative, info.Revision, true), linkPageLimit)
		}
		if len(info.Outgoing) > linkPageLimit {
			info.Outgoing = info.Outgoing[:linkPageLimit]
			info.OutgoingCursor = s.nextPage(linkPageKey(relative, info.Revision, false), linkPageLimit)
		}
		return info, nil
	})
}

func linkPageKey(relative, revision string, incoming bool) string {
	return fmt.Sprintf("links:%q:%q:%t", fileKey(relative), revision, incoming)
}

func (s *Service) Links(ctx context.Context, relative, revision, cursor string, incoming bool) (LinkPage, error) {
	if cursor == "" {
		return LinkPage{}, ErrCursor
	}
	return readIndex(s, func(store *store, generation uint64, partial bool) (LinkPage, error) {
		key := linkPageKey(relative, revision, incoming)
		offset, err := s.pageOffset(cursor, key)
		if err != nil {
			return LinkPage{}, err
		}
		items, err := store.documentLinkPage(ctx, relative, revision, incoming, offset)
		if err != nil {
			return LinkPage{}, err
		}
		page := LinkPage{Items: items, Revision: revision, Generation: generation, Partial: partial}
		if len(items) > linkPageLimit {
			page.Items = items[:linkPageLimit]
			page.NextCursor = s.nextPage(key, offset+linkPageLimit)
		}
		return page, nil
	})
}

// unavailable is called with dbMu held.
func (s *Service) unavailable() error {
	if s.active != nil && s.active.corrupt.Load() || errors.Is(s.loadErr, ErrCorrupt) {
		return ErrCorrupt
	}
	if errors.Is(s.loadErr, ErrSchema) {
		return ErrSchema
	}
	return ErrDisabled
}

type databasePointer struct {
	Active   string `json:"active"`
	Previous string `json:"previous,omitempty"`
}

const defaultDatabase = "index.sqlite"

func safeDatabase(name string) bool {
	if name == defaultDatabase {
		return true
	}
	if path.Base(name) != name || !strings.HasPrefix(name, "index-") || !strings.HasSuffix(name, ".sqlite") {
		return false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(name, "index-"), ".sqlite")
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

func (s *Service) load(ctx context.Context) (*store, databasePointer, error) {
	pointer := databasePointer{Active: defaultDatabase}
	pointerPath := filepath.Join(s.home, "index-active.json")
	create := false
	if err := vault.ReadJSON(pointerPath, &pointer); err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			pointer = databasePointer{Active: defaultDatabase}
			create = true
		default:
			if backupErr := vault.ReadJSON(filepath.Join(s.home, "index-previous.json"), &pointer); backupErr != nil {
				return nil, databasePointer{}, fmt.Errorf("%w: index pointer", ErrCorrupt)
			}
		}
	}
	if !safeDatabase(pointer.Active) || (pointer.Previous != "" && !safeDatabase(pointer.Previous)) {
		return nil, databasePointer{}, ErrCorrupt
	}
	active, err := s.open(ctx, pointer.Active, create)
	if err == nil {
		return active, pointer, nil
	}
	if !errors.Is(err, ErrCorrupt) && !errors.Is(err, fs.ErrNotExist) {
		return nil, pointer, err
	}
	if errors.Is(err, fs.ErrNotExist) {
		err = fmt.Errorf("%w: %w", ErrCorrupt, err)
	}
	if pointer.Previous == "" {
		return nil, pointer, err
	}
	previous, previousErr := s.open(ctx, pointer.Previous, false)
	if previousErr != nil {
		return nil, pointer, errors.Join(err, previousErr)
	}
	fallback := databasePointer{Active: pointer.Previous}
	return previous, fallback, nil
}

func (s *Service) open(ctx context.Context, name string, create bool) (*store, error) {
	filename := filepath.Join(s.home, name)
	info, err := os.Lstat(filename)
	if err == nil && !info.Mode().IsRegular() {
		return nil, ErrCorrupt
	}
	if err != nil && (!errors.Is(err, fs.ErrNotExist) || !create) {
		return nil, err
	}
	return openStore(ctx, filename)
}

func (s *Service) rebuild(work *job, watcher *fsnotify.Watcher) (Status, error) {
	ctx := work.ctx
	name := "index-" + uuid.NewString() + ".sqlite"
	filename := filepath.Join(s.home, name)
	next, err := openStore(ctx, filename)
	if err != nil {
		return Status{}, err
	}
	swapped := false
	defer func() {
		if !swapped {
			if next != nil {
				_ = next.close()
			}
			s.removeDatabase(name)
			s.requestReconcile()
		}
	}()
	counts, err := s.scan(ctx, next, watcher, false)
	if err != nil {
		return counts, err
	}
	for rounds := 0; ; rounds++ {
		items, full := s.drain()
		if len(items) == 0 && !full {
			break
		}
		if rounds >= 4 {
			return counts, ErrBusy
		}
		if !full {
			full, err = s.applyEvents(ctx, next, items, false)
			if err != nil {
				return counts, err
			}
		}
		if full {
			counts, err = s.scan(ctx, next, watcher, false)
			if err != nil {
				return counts, err
			}
		}
	}
	if s.active != nil && !s.active.corrupt.Load() {
		opened, err := s.active.openedPaths(ctx)
		if err := s.active.checked(err); err != nil && !errors.Is(err, ErrCorrupt) {
			return counts, err
		}
		if err := next.markOpened(ctx, opened); err != nil {
			return counts, err
		}
	}
	if err := next.integrity(ctx); err != nil {
		return counts, err
	}
	if err := next.checkpoint(ctx); err != nil {
		return counts, err
	}
	if err := next.close(); err != nil {
		return counts, err
	}
	next, err = s.open(ctx, name, false)
	if err != nil {
		return counts, err
	}
	s.dbMu.Lock()
	defer s.dbMu.Unlock()
	if err := ctx.Err(); err != nil {
		return counts, err
	}
	previous := s.active
	pointer := databasePointer{Active: name}
	if previous != nil && !previous.corrupt.Load() {
		if err := previous.checked(previous.checkpoint(ctx)); err != nil && !errors.Is(err, ErrCorrupt) {
			return counts, err
		}
	}
	if previous != nil && !previous.corrupt.Load() {
		pointer.Previous = filepath.Base(previous.filename)
		if err := vault.WriteJSON(filepath.Join(s.home, "index-previous.json"), databasePointer{Active: pointer.Previous}); err != nil {
			return counts, err
		}
	}
	if err := vault.WriteJSON(filepath.Join(s.home, "index-active.json"), pointer); err != nil {
		return counts, err
	}
	expired := s.pointer.Previous
	s.active, s.pointer, s.loadErr = next, pointer, nil
	s.generation++
	swapped = true
	if previous != nil {
		if err := previous.close(); err != nil {
			counts.Partial = true
			return counts, nil
		}
	}
	if expired != "" && expired != pointer.Previous {
		s.removeDatabase(expired)
	}
	return counts, nil
}

func (s *Service) removeDatabase(name string) {
	if !safeDatabase(name) {
		return
	}
	for _, suffix := range []string{"-shm", "-wal", ""} {
		_ = os.Remove(filepath.Join(s.home, name+suffix))
	}
}
