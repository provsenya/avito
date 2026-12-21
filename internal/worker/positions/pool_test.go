package positions

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/model"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

type fakeTicker struct {
	ticks   chan time.Time
	stopped chan struct{}
}

func (t *fakeTicker) Ticks() <-chan time.Time { return t.ticks }
func (t *fakeTicker) Stop()                   { close(t.stopped) }
func fixture(t *testing.T, workers, size int) (*Pool, *Mockrepository, *Mockgateway, *fakeTicker) {
	t.Helper()
	ctrl := gomock.NewController(t)
	repo := NewMockrepository(ctrl)
	gateway := NewMockgateway(ctrl)
	ticker := &fakeTicker{ticks: make(chan time.Time), stopped: make(chan struct{})}
	pool, err := New(config.PositionConfig{Workers: workers, QueueSize: size, StaleAfter: time.Minute}, time.Second, repo, gateway, ticker, slog.New(slog.NewJSONHandler(io.Discard, nil)), noop.NewMeterProvider().Meter("test"), tracenoop.NewTracerProvider().Tracer("test"))
	if err != nil {
		t.Fatal(err)
	}
	return pool, repo, gateway, ticker
}

func request() model.PositionRequest {
	return model.PositionRequest{TripID: uuid.New(), DriverID: uuid.New()}
}

func shutdown(t *testing.T, p *Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := p.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func wait[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(time.Second * 3):
		t.Fatal("operation blocked")
		var zero T
		return zero
	}
}

func TestDeduplicationAndOverflow(t *testing.T) {
	p, repo, _, _ := fixture(t, 1, 1)
	first, second := request(), request()
	repo.EXPECT().StaleTrips(gomock.Any(), time.Minute).Return([]model.PositionRequest{first}, nil).Times(2)
	p.check(context.Background())
	p.check(context.Background())
	if len(p.jobs) != 1 || len(p.pending) != 1 {
		t.Fatal("duplicate task was queued")
	}
	done := make(chan string, 1)
	go func() { done <- p.enqueue(context.Background(), second) }()
	if got := wait(t, done); got != "dropped" {
		t.Fatalf("result=%s", got)
	}
}

func TestCancelBeforeProcessing(t *testing.T) {
	p, _, _, _ := fixture(t, 1, 2)
	job := request()
	if p.enqueue(context.Background(), job) != "queued" {
		t.Fatal("not queued")
	}
	p.Cancel(job.TripID)
	p.Start(context.Background())
	shutdown(t, p)
	if len(p.jobs) != 0 || len(p.pending) != 0 {
		t.Fatal("cancelled task retained")
	}
}

func TestCancelThenRequeue(t *testing.T) {
	p, _, gateway, _ := fixture(t, 1, 2)
	job := request()
	p.enqueue(context.Background(), job)
	p.Cancel(job.TripID)
	p.enqueue(context.Background(), job)
	gateway.EXPECT().RequestPosition(gomock.Any(), job).Return(nil).Times(1)
	p.Start(context.Background())
	shutdown(t, p)
}

func TestFixedWorkerPool(t *testing.T) {
	const workers = 3
	const count = 12
	p, _, gateway, _ := fixture(t, workers, count)
	entered := make(chan struct{}, count)
	release := make(chan struct{})
	var active, maximum, calls atomic.Int64
	gateway.EXPECT().RequestPosition(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, _ model.PositionRequest) error {
		current := active.Add(1)
		defer active.Add(-1)
		calls.Add(1)
		for old := maximum.Load(); current > old && !maximum.CompareAndSwap(old, current); old = maximum.Load() {
		}
		entered <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}).Times(count)
	for range count {
		p.enqueue(context.Background(), request())
	}
	p.Start(context.Background())
	for range workers {
		wait(t, entered)
	}
	if maximum.Load() != workers {
		t.Fatalf("concurrency=%d", maximum.Load())
	}
	close(release)
	shutdown(t, p)
	if calls.Load() != count || maximum.Load() > workers {
		t.Fatalf("calls=%d max=%d", calls.Load(), maximum.Load())
	}
}

func TestGatewayErrorDoesNotStopWorker(t *testing.T) {
	p, _, gateway, _ := fixture(t, 1, 2)
	first, second := request(), request()
	gomock.InOrder(gateway.EXPECT().RequestPosition(gomock.Any(), first).Return(errors.New("push unavailable")), gateway.EXPECT().RequestPosition(gomock.Any(), second).Return(nil))
	p.enqueue(context.Background(), first)
	p.enqueue(context.Background(), second)
	p.Start(context.Background())
	shutdown(t, p)
}

func TestTickerAndCancellation(t *testing.T) {
	p, repo, _, ticker := fixture(t, 2, 2)
	checked := make(chan struct{})
	repo.EXPECT().StaleTrips(gomock.Any(), time.Minute).DoAndReturn(func(context.Context, time.Duration) ([]model.PositionRequest, error) { close(checked); return nil, nil })
	ctx, cancel := context.WithCancel(context.Background())
	p.Start(ctx)
	ticker.ticks <- time.Now()
	wait(t, checked)
	cancel()
	wait(t, p.done)
	wait(t, ticker.stopped)
}

func TestShutdownCancelsInflightRequest(t *testing.T) {
	p, _, gateway, _ := fixture(t, 1, 2)
	entered := make(chan struct{})
	gateway.EXPECT().RequestPosition(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, _ model.PositionRequest) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	})
	p.enqueue(context.Background(), request())
	p.Start(context.Background())
	wait(t, entered)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := p.Shutdown(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
}

func TestCancelInflightTask(t *testing.T) {
	p, _, gateway, _ := fixture(t, 1, 2)
	entered := make(chan struct{})
	job := request()
	gateway.EXPECT().RequestPosition(gomock.Any(), job).DoAndReturn(func(ctx context.Context, _ model.PositionRequest) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	})
	p.enqueue(context.Background(), job)
	p.Start(context.Background())
	wait(t, entered)
	p.Cancel(job.TripID)
	shutdown(t, p)
}

func TestScanDoesNotOverlap(t *testing.T) {
	p, repo, _, ticker := fixture(t, 1, 2)
	entered, release := make(chan struct{}), make(chan struct{})
	repo.EXPECT().StaleTrips(gomock.Any(), time.Minute).DoAndReturn(func(ctx context.Context, _ time.Duration) ([]model.PositionRequest, error) {
		close(entered)
		select {
		case <-release:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	p.Start(context.Background())
	ticker.ticks <- time.Now()
	wait(t, entered)
	select {
	case ticker.ticks <- time.Now():
		t.Fatal("scanner accepted an overlapping tick")
	default:
	}
	close(release)
	shutdown(t, p)
}
