package spell

import (
	"context"
	"errors"
	"sync"
)

const maxConcurrentChecks = 2

type Service struct {
	engine *Engine
	sem    chan struct{}
	mu     sync.Mutex
	jobs   map[string]*jobToken
}

type jobToken struct {
	cancel context.CancelFunc
}

func NewService(ctx context.Context) (*Service, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	engine, err := Load()
	if err != nil {
		return nil, err
	}
	return &Service{engine: engine, sem: make(chan struct{}, maxConcurrentChecks), jobs: map[string]*jobToken{}}, nil
}

func (s *Service) Manifest() Manifest {
	return s.engine.Manifest()
}

func (s *Service) Check(ctx context.Context, key, text, language string, custom []string) (CheckResult, error) {
	if err := ctx.Err(); err != nil {
		return CheckResult{}, err
	}
	if key == "" {
		key = "document"
	}
	jobCtx, cancel := context.WithCancel(ctx)
	token := &jobToken{cancel: cancel}
	s.mu.Lock()
	if previous := s.jobs[key]; previous != nil {
		previous.cancel()
	}
	s.jobs[key] = token
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		if s.jobs[key] == token {
			delete(s.jobs, key)
		}
		s.mu.Unlock()
	}()
	select {
	case s.sem <- struct{}{}:
	case <-jobCtx.Done():
		return CheckResult{}, errors.Join(jobCtx.Err())
	}
	defer func() { <-s.sem }()
	if err := jobCtx.Err(); err != nil {
		return CheckResult{}, err
	}
	return s.engine.CheckText(jobCtx, text, language, custom)
}
