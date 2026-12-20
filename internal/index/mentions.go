package index

import (
	"context"
	"database/sql"
	"errors"
	"path"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"atlas/internal/search"
	"github.com/google/uuid"
)

const (
	mentionQueueLimit = 4
	mentionPageLimit  = 100
	mentionBatchSize  = 16
	mentionItemLimit  = 5000
	maxMentionTasks   = 16
)

type MentionItem struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
	Snippet  string `json:"snippet"`
	Line     int    `json:"line"`
}

type MentionSnapshot struct {
	TaskID         string `json:"taskId"`
	State          string `json:"state"`
	Code           string `json:"code,omitempty"`
	Title          string `json:"title"`
	TargetRevision string `json:"targetRevision"`
	Processed      int    `json:"processed"`
	Total          int    `json:"total"`
	Partial        bool   `json:"partial"`
	Limited        bool   `json:"limited"`
	Generation     uint64 `json:"generation"`
}

type MentionPage struct {
	MentionSnapshot
	Items      []MentionItem `json:"items"`
	NextCursor string        `json:"nextCursor"`
}

type mentionSource struct {
	id       int64
	path     string
	revision string
}

type mentionTask struct {
	id             string
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	generation     uint64
	targetPath     string
	targetRevision string
	title          string

	mu       sync.Mutex
	snapshot MentionSnapshot
	items    []MentionItem
}

func (t *mentionTask) update(run func(*MentionSnapshot)) MentionSnapshot {
	t.mu.Lock()
	run(&t.snapshot)
	snapshot := t.snapshot
	t.mu.Unlock()
	return snapshot
}

func (t *mentionTask) appendItems(items []MentionItem, limited bool) {
	t.mu.Lock()
	if !limited && len(t.items)+len(items) > mentionItemLimit {
		remaining := mentionItemLimit - len(t.items)
		if remaining > 0 {
			t.items = append(t.items, items[:remaining]...)
		}
		t.snapshot.Limited = true
	} else if limited {
		t.snapshot.Limited = true
	} else {
		t.items = append(t.items, items...)
	}
	t.mu.Unlock()
}

func (t *mentionTask) snapshotCopy() MentionSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.snapshot
}

func (t *mentionTask) itemsCopy() (MentionSnapshot, []MentionItem) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.snapshot, append([]MentionItem{}, t.items...)
}

func mentionFTSToken(title string) (string, bool) {
	key := strings.TrimSpace(title)
	if key == "" || !utf8.ValidString(key) {
		return "", false
	}
	var best, current strings.Builder
	flush := func() {
		if current.Len() > best.Len() {
			best.Reset()
			best.WriteString(current.String())
		}
		current.Reset()
	}
	for _, r := range key {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			current.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	if best.Len() == 0 {
		return "", false
	}
	return best.String(), true
}

// StartMentions starts a bounded, cancellable mention scan for one indexed
// target note. The task belongs to the index service lifetime and is awaited on
// Close.
func (s *Service) StartMentions(ctx context.Context, targetPath, targetRevision string) (MentionSnapshot, error) {
	s.dbMu.RLock()
	generation := s.generation
	unavailable := s.active == nil || s.active.corrupt.Load()
	s.dbMu.RUnlock()
	if unavailable {
		return MentionSnapshot{}, s.unavailable()
	}
	// Validate the target and select sources under one read transaction.
	sources, targetTitle, indexRevision, err := s.loadMentionSources(ctx, targetPath, targetRevision, generation)
	if err != nil {
		return MentionSnapshot{}, err
	}
	if len(sources) == 0 && targetTitle == "" {
		return MentionSnapshot{}, ErrCursor
	}
	s.mentionMu.Lock()
	if s.mentions == nil {
		s.mentions = make(map[string]*mentionTask)
	}
	running := 0
	for _, task := range s.mentions {
		if task.snapshotCopy().State == "running" {
			running++
		}
	}
	if running >= mentionQueueLimit {
		s.mentionMu.Unlock()
		return MentionSnapshot{}, ErrBusy
	}
	if len(s.mentions) >= maxMentionTasks {
		for id, task := range s.mentions {
			if task.snapshotCopy().State != "running" {
				delete(s.mentions, id)
				if len(s.mentions) < maxMentionTasks {
					break
				}
			}
		}
	}
	taskCtx, cancel := context.WithCancel(s.ctx)
	task := &mentionTask{
		id: uuid.NewString(), ctx: taskCtx, cancel: cancel, done: make(chan struct{}),
		generation: generation, targetPath: targetPath, targetRevision: indexRevision, title: targetTitle,
		snapshot: MentionSnapshot{
			TaskID: uuid.NewString(), State: "running", Title: targetTitle, TargetRevision: indexRevision,
			Partial: false, Generation: generation,
		},
	}
	task.id = task.snapshot.TaskID
	s.mentions[task.id] = task
	s.mentionWG.Add(1)
	s.mentionMu.Unlock()

	go func() {
		defer s.mentionWG.Done()
		defer close(task.done)
		s.runMentions(task, sources)
	}()
	return task.snapshotCopy(), nil
}

func (s *Service) loadMentionSources(ctx context.Context, targetPath, targetRevision string, generation uint64) ([]mentionSource, string, string, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.generation != generation || s.active == nil || s.active.corrupt.Load() {
		return nil, "", "", ErrCursor
	}
	tx, err := s.active.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, "", "", sqliteError(err)
	}
	defer tx.Rollback()
	var targetID int64
	var title, revision string
	err = tx.QueryRowContext(ctx, `SELECT id,title,revision FROM files
		WHERE path_key=? AND kind='md' AND state='ready'`, fileKey(targetPath)).Scan(&targetID, &title, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", "", ErrCursor
	}
	if err != nil {
		return nil, "", "", sqliteError(err)
	}
	if targetRevision != "" && targetRevision != revision {
		return nil, "", "", ErrCursor
	}
	allSources := []mentionSource{}
	rows, err := tx.QueryContext(ctx, `SELECT f.id,f.path,f.revision FROM files f
		WHERE f.kind='md' AND f.state='ready' AND f.id<>?
		  AND NOT EXISTS (
		    SELECT 1 FROM links l JOIN files sf ON sf.id=l.from_id JOIN files tf ON tf.id=l.to_id
		    WHERE l.from_id=f.id AND l.to_id=? AND l.from_id<>l.to_id
		      AND l.state IN ('resolved','missing_anchor')
		      AND sf.kind='md' AND sf.state='ready' AND tf.kind='md' AND tf.state='ready')
		ORDER BY f.path_key`, targetID, targetID)
	if err != nil {
		return nil, "", "", sqliteError(err)
	}
	for rows.Next() {
		var source mentionSource
		if err := rows.Scan(&source.id, &source.path, &source.revision); err != nil {
			rows.Close()
			return nil, "", "", sqliteError(err)
		}
		allSources = append(allSources, source)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, "", "", sqliteError(err)
	}
	candidates := map[int64]bool{}
	if token, ok := mentionFTSToken(title); ok {
		candidateRows, err := tx.QueryContext(ctx, `SELECT DISTINCT c.file_id FROM search_fts
			JOIN chunks c ON c.id=search_fts.rowid WHERE search_fts MATCH ?`, search.QuoteFTS(token))
		if err != nil {
			return nil, "", "", sqliteError(err)
		}
		for candidateRows.Next() {
			var id int64
			if err := candidateRows.Scan(&id); err != nil {
				candidateRows.Close()
				return nil, "", "", sqliteError(err)
			}
			candidates[id] = true
		}
		if err := errors.Join(candidateRows.Err(), candidateRows.Close()); err != nil {
			return nil, "", "", sqliteError(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, "", "", sqliteError(err)
	}
	// Candidate sources are checked first, while all remaining sources are
	// still verified directly in bounded batches for completeness.
	ordered := make([]mentionSource, 0, len(allSources))
	for _, source := range allSources {
		if candidates[source.id] {
			ordered = append(ordered, source)
		}
	}
	for _, source := range allSources {
		if !candidates[source.id] {
			ordered = append(ordered, source)
		}
	}
	return ordered, title, revision, nil
}

func (s *Service) mentionGenerationCurrent(generation uint64) bool {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	return s.generation == generation && s.active != nil && !s.active.corrupt.Load()
}

func (s *Service) runMentions(task *mentionTask, sources []mentionSource) {
	sourcesLeft := sources
	task.update(func(snapshot *MentionSnapshot) {
		snapshot.Total = len(sources)
	})
	items := []MentionItem{}
	partial := false
	limited := false
	state, code := "complete", ""
	process := func(source mentionSource) {
		if task.ctx.Err() != nil {
			return
		}
		snapshot, err := s.source.Read(task.ctx, source.path)
		if err != nil {
			if task.ctx.Err() == nil {
				partial = true
			}
			return
		}
		if snapshot.Revision != source.revision {
			partial = true
		}
		occurrences := snapshot.FindMentions(task.title)
		for _, occurrence := range occurrences {
			items = append(items, MentionItem{
				Path: source.path, Revision: snapshot.Revision, Line: occurrence.Line, Snippet: occurrence.Snippet,
			})
			if len(items) >= mentionItemLimit {
				limited = true
				break
			}
		}
	}
	for len(sourcesLeft) > 0 && !limited {
		if task.ctx.Err() != nil {
			break
		}
		if !s.mentionGenerationCurrent(task.generation) {
			state, code = "stale", "CURSOR_STALE"
			break
		}
		batch := min(mentionBatchSize, len(sourcesLeft))
		for _, source := range sourcesLeft[:batch] {
			if task.ctx.Err() != nil {
				break
			}
			process(source)
			if limited {
				break
			}
		}
		sourcesLeft = sourcesLeft[batch:]
		processed := len(sources) - len(sourcesLeft)
		if limited {
			processed = len(sources)
		}
		task.update(func(snapshot *MentionSnapshot) {
			snapshot.Processed, snapshot.Partial, snapshot.Limited = processed, partial, limited
		})
	}
	if task.ctx.Err() != nil && state == "complete" {
		state, code = "cancelled", "CANCELLED"
	}
	if state == "complete" && !s.mentionGenerationCurrent(task.generation) {
		state, code = "stale", "CURSOR_STALE"
	}
	if state == "stale" || state == "cancelled" || state == "failed" {
		items = nil
	}
	if state == "complete" {
		sort.SliceStable(items, func(i, j int) bool {
			pi, pj := strings.ToLower(items[i].Path), strings.ToLower(items[j].Path)
			if pi != pj {
				return pi < pj
			}
			if items[i].Path != items[j].Path {
				return items[i].Path < items[j].Path
			}
			if items[i].Line != items[j].Line {
				return items[i].Line < items[j].Line
			}
			return items[i].Snippet < items[j].Snippet
		})
	}
	task.mu.Lock()
	task.items = items
	task.snapshot.State, task.snapshot.Code = state, code
	task.snapshot.Partial, task.snapshot.Limited = partial, limited
	if state == "complete" {
		task.snapshot.Processed = task.snapshot.Total
	}
	task.mu.Unlock()
}

func (s *Service) MentionsStatus(taskID string) (MentionSnapshot, error) {
	if _, err := uuid.Parse(taskID); err != nil {
		return MentionSnapshot{}, ErrCursor
	}
	s.mentionMu.Lock()
	task := s.mentions[taskID]
	s.mentionMu.Unlock()
	if task == nil {
		return MentionSnapshot{}, ErrCursor
	}
	return task.snapshotCopy(), nil
}

func (s *Service) MentionsPage(ctx context.Context, taskID, cursor string) (MentionPage, error) {
	if _, err := uuid.Parse(taskID); err != nil {
		return MentionPage{}, ErrCursor
	}
	s.mentionMu.Lock()
	task := s.mentions[taskID]
	s.mentionMu.Unlock()
	if task == nil {
		return MentionPage{}, ErrCursor
	}
	snapshot, items := task.itemsCopy()
	key := "mentions:" + taskID
	s.dbMu.RLock()
	offset, err := s.pageOffset(cursor, key)
	s.dbMu.RUnlock()
	if err != nil {
		return MentionPage{}, err
	}
	page := MentionPage{MentionSnapshot: snapshot, Items: []MentionItem{}}
	if snapshot.State == "stale" || snapshot.State == "failed" {
		return page, nil
	}
	if offset >= len(items) {
		return page, nil
	}
	end := min(len(items), offset+mentionPageLimit)
	page.Items = items[offset:end]
	if end < len(items) {
		page.NextCursor = s.nextPage(key, end)
	}
	return page, nil
}

func (s *Service) CancelMentions(taskID string) error {
	if _, err := uuid.Parse(taskID); err != nil {
		return ErrCursor
	}
	s.mentionMu.Lock()
	task := s.mentions[taskID]
	s.mentionMu.Unlock()
	if task == nil {
		return ErrCursor
	}
	task.cancel()
	select {
	case <-task.done:
	case <-s.ctx.Done():
	}
	return nil
}

func (s *Service) stopMentionTasks() {
	s.mentionMu.Lock()
	for _, task := range s.mentions {
		task.cancel()
	}
	s.mentionMu.Unlock()
	s.mentionWG.Wait()
}

// DocumentTitle returns the indexed title and revision for a ready note.
func (s *Service) DocumentTitle(ctx context.Context, relative string) (string, string, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.active == nil || s.active.corrupt.Load() {
		return "", "", s.unavailable()
	}
	var title, revision string
	err := s.active.reader.QueryRowContext(ctx, `SELECT title,revision FROM files
		WHERE path_key=? AND kind='md' AND state='ready'`, fileKey(relative)).Scan(&title, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", sqliteError(err)
	}
	return title, revision, nil
}

func mentionPathSafe(relative string) bool {
	return relative != "" && path.Clean(relative) == relative
}
