package render

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	MaxSource = 128 << 10
	MaxPNG    = 16 << 20
	MaxPixels = 16_000_000
	Timeout   = 10 * time.Second
)

var (
	ErrBusy      = errors.New("render queue full or request already active")
	ErrCancelled = errors.New("render cancelled")
	ErrTimeout   = errors.New("render timed out")
	ErrLimit     = errors.New("renderer limit exceeded")
	ErrEngine    = errors.New("renderer unavailable")
	ErrSyntax    = errors.New("invalid diagram source")
	ErrSVG       = errors.New("unsupported SVG")
	ErrPassword  = errors.New("PDF is password protected")
	ErrFormat    = errors.New("invalid PDF document")
	ErrPage      = errors.New("invalid PDF page")
)

type Picture struct {
	PNG    []byte
	Width  int
	Height int
}

type Diagnostic struct {
	Cause error
	Line  int
}

func (d Diagnostic) Error() string { return d.Cause.Error() }
func (d Diagnostic) Unwrap() error { return d.Cause }

type Queue struct {
	ctx     context.Context
	stop    context.CancelFunc
	mu      sync.Mutex
	jobs    map[string]context.CancelFunc
	recent  map[string]struct{}
	order   []string
	workers sync.WaitGroup
	web     chan struct{}
	java    chan struct{}
	timeout time.Duration
}

func NewQueue(ctx context.Context) *Queue {
	ctx, cancel := context.WithCancel(ctx)
	return &Queue{ctx: ctx, stop: cancel, jobs: make(map[string]context.CancelFunc), recent: make(map[string]struct{}),
		web: make(chan struct{}, 1), java: make(chan struct{}, 2), timeout: Timeout}
}

func (q *Queue) Pending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.jobs)
}

func (q *Queue) Run(id, engine string, run func(context.Context) (Picture, error)) (Picture, error) {
	q.mu.Lock()
	if q.ctx.Err() != nil {
		q.mu.Unlock()
		return Picture{}, ErrCancelled
	}
	if _, closed := q.recent[id]; closed {
		q.mu.Unlock()
		return Picture{}, ErrCancelled
	}
	if len(q.jobs) >= 24 || q.jobs[id] != nil {
		q.mu.Unlock()
		return Picture{}, ErrBusy
	}
	ctx, cancel := context.WithCancel(q.ctx)
	q.jobs[id] = cancel
	q.workers.Add(1)
	q.mu.Unlock()
	defer func() {
		cancel()
		q.mu.Lock()
		delete(q.jobs, id)
		q.remember(id)
		q.mu.Unlock()
		q.workers.Done()
	}()
	lane := q.web
	if engine == "plantuml" {
		lane = q.java
	}
	select {
	case <-ctx.Done():
		return Picture{}, ErrCancelled
	case lane <- struct{}{}:
	}
	defer func() { <-lane }()
	if ctx.Err() != nil {
		return Picture{}, ErrCancelled
	}
	deadline, stop := context.WithTimeout(ctx, q.timeout)
	defer stop()
	picture, err := run(deadline)
	if ctx.Err() != nil {
		return Picture{}, ErrCancelled
	}
	if errors.Is(deadline.Err(), context.DeadlineExceeded) {
		return Picture{}, ErrTimeout
	}
	return picture, err
}

func (q *Queue) Cancel(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if cancel := q.jobs[id]; cancel != nil {
		cancel()
	} else {
		q.remember(id)
	}
}

func (q *Queue) remember(id string) {
	if _, exists := q.recent[id]; exists {
		return
	}
	if len(q.order) == 128 {
		delete(q.recent, q.order[0])
		q.order = q.order[1:]
	}
	q.order = append(q.order, id)
	q.recent[id] = struct{}{}
}

func (q *Queue) Close() {
	q.mu.Lock()
	q.stop()
	q.mu.Unlock()
	q.workers.Wait()
}
