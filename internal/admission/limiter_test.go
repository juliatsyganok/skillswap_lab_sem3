package admission

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
)

func waitTotal(t *testing.T, l *Limiter, want int) {
	t.Helper()

	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()

	for len(l.total) != want {
		select {
		case <-timer.C:
			t.Fatalf("total=%d, want=%d", len(l.total), want)
		default:
			runtime.Gosched()
		}
	}
}

func TestLimiterQueueAndCancellation(t *testing.T) {
	l := NewLimiter(1, 1)

	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result := make(chan error, 1)

	go func() {
		free, err := l.Acquire(ctx)
		if free != nil {
			free()
		}
		result <- err
	}()

	waitTotal(t, l, 2)

	if len(l.active) != 1 {
		t.Fatal("expected one active request")
	}

	_, err = l.Acquire(context.Background())

	if !errors.Is(err, ErrOverloaded) {
		t.Fatalf("expected overload, got %v", err)
	}

	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queued request did not stop")
	}

	waitTotal(t, l, 1)

	release()

	free, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	free()

	if len(l.active) != 0 || len(l.total) != 0 {
		t.Fatal("capacity was not released")
	}
}

func TestLimiterWithoutQueue(t *testing.T) {
	l := NewLimiter(1, 0)

	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	_, err = l.Acquire(context.Background())

	if !errors.Is(err, ErrOverloaded) {
		t.Fatalf("expected overload, got %v", err)
	}
}

func TestLimiterCanceledContext(t *testing.T) {
	l := NewLimiter(2, 2)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := l.Acquire(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}

	if len(l.active) != 0 || len(l.total) != 0 {
		t.Fatal("canceled request occupied capacity")
	}
}

func TestLimiterDoubleRelease(t *testing.T) {
	l := NewLimiter(1, 0)

	release, err := l.Acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	release()
	release()

	if len(l.active) != 0 || len(l.total) != 0 {
		t.Fatal("capacity was not released")
	}
}
