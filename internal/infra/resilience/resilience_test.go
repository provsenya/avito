package resilience

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel/metric/noop"
)

func TestBackoff(t *testing.T) {
	p := Policy{Attempts: 4, Initial: time.Second, Max: 3 * time.Second, Multiplier: 2}
	for i, want := range []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 3 * time.Second} {
		if d := p.Delay(i); d != want {
			t.Fatalf("delay %d: %s", i, d)
		}
	}
	p.Jitter = .2
	for range 100 {
		if d := p.Delay(1); d < 1600*time.Millisecond || d > 2400*time.Millisecond {
			t.Fatal(d)
		}
	}
}

func TestRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, err := NewRetry(Policy{Attempts: 3, Initial: time.Second, Max: 3 * time.Second, Multiplier: 2}, noop.NewMeterProvider().Meter("test"))
		if err != nil {
			t.Fatal(err)
		}
		failure := errors.New("failure")
		for _, tc := range []struct {
			decision Decision
			calls    int
			elapsed  time.Duration
		}{
			{Decision{}, 1, 0}, {Decision{Retry: true}, 3, 3 * time.Second}, {Decision{Retry: true, Explicit: true, After: 5 * time.Second}, 3, 10 * time.Second},
		} {
			start := time.Now()
			calls := 0
			err := r.Do(t.Context(), "test", func() (Decision, error) { calls++; return tc.decision, failure })
			if !errors.Is(err, failure) || calls != tc.calls || time.Since(start) != tc.elapsed {
				t.Fatalf("calls=%d elapsed=%s err=%v", calls, time.Since(start), err)
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- r.Do(ctx, "test", func() (Decision, error) { return Decision{Retry: true}, failure }) }()
		synctest.Wait()
		start := time.Now()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) || time.Since(start) != 0 {
			t.Fatal(err)
		}
	})
}

func TestBucket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := NewBucket(10, 4)
		var allowed atomic.Int32
		var wg sync.WaitGroup
		for range 100 {
			wg.Go(func() {
				if b.Allow() {
					allowed.Add(1)
				}
			})
		}
		wg.Wait()
		if allowed.Load() != 4 {
			t.Fatal(allowed.Load())
		}
		for range 10 {
			time.Sleep(100 * time.Millisecond)
			if !b.Allow() || b.Allow() {
				t.Fatal("expected exactly one token")
			}
		}
		time.Sleep(time.Hour)
		for range 4 {
			if !b.Allow() {
				t.Fatal("burst lost")
			}
		}
		if b.Allow() {
			t.Fatal("burst exceeded")
		}
	})
}
