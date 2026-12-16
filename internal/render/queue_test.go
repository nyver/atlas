package render

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestQueueCancellationAndDeadline(t *testing.T) {
	q := NewQueue(t.Context())
	q.timeout = 200 * time.Millisecond
	t.Cleanup(q.Close)
	q.Cancel("before-start")
	if _, err := q.Run("before-start", "mermaid", nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("Cancel arrived before the request: %v", err)
	}
	entered, exited := make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := q.Run("first", "mermaid", func(ctx context.Context) (Picture, error) {
			close(entered)
			<-ctx.Done()
			return Picture{}, nil
		})
		exited <- err
	}()
	<-entered
	if _, err := q.Run("first", "mermaid", nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("Duplicate job: %v", err)
	}
	q.Cancel("first")
	q.Cancel("first")
	if err := <-exited; !errors.Is(err, ErrCancelled) {
		t.Fatalf("Cancelled job: %v", err)
	}
	if _, err := q.Run("timeout", "mermaid", func(ctx context.Context) (Picture, error) {
		<-ctx.Done()
		return Picture{}, nil
	}); !errors.Is(err, ErrTimeout) {
		t.Fatalf("Timed-out job: %v", err)
	}
	if _, err := q.Run("next", "mermaid", func(context.Context) (Picture, error) { return Picture{}, nil }); err != nil {
		t.Fatal(err)
	}
}
