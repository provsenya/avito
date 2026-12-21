package positions

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/model"
)

const dropped = "dropped"

type task struct {
	value  model.PositionRequest
	link   trace.SpanContext
	cancel context.CancelFunc
}
type Pool struct {
	repository            repository
	gateway               gateway
	ticker                ticker
	cfg                   config.PositionConfig
	timeout               time.Duration
	logger                *slog.Logger
	tracer                trace.Tracer
	metrics               instruments
	jobs                  chan *task
	mu                    sync.Mutex
	pending               map[uuid.UUID]*task
	active                int64
	stopScan, stopWorkers context.CancelFunc
	done                  chan struct{}
}

func New(cfg config.PositionConfig, timeout time.Duration, repo repository, gateway gateway, ticker ticker, logger *slog.Logger, meter metric.Meter, tracer trace.Tracer) (*Pool, error) {
	instruments, err := newInstruments(meter)
	if err != nil {
		return nil, err
	}
	return &Pool{repository: repo, gateway: gateway, ticker: ticker, cfg: cfg, timeout: timeout, logger: logger, tracer: tracer, metrics: instruments, jobs: make(chan *task, cfg.QueueSize), pending: make(map[uuid.UUID]*task), done: make(chan struct{})}, nil
}

func (p *Pool) Start(ctx context.Context) {
	scanCtx, stopScan := context.WithCancel(ctx)
	workCtx, stopWorkers := context.WithCancel(context.WithoutCancel(ctx))
	p.stopScan, p.stopWorkers = stopScan, stopWorkers
	p.logger.InfoContext(ctx, "position scanner started", "workers", p.cfg.Workers)
	p.metrics.queue.Record(ctx, 0)
	p.metrics.active.Record(ctx, 0)
	go p.run(scanCtx, workCtx)
}

func (p *Pool) run(scanCtx, workCtx context.Context) {
	var workers sync.WaitGroup
	for range p.cfg.Workers {
		workers.Go(func() { p.worker(workCtx) })
	}
	p.scan(scanCtx)
	p.ticker.Stop()
	p.logger.InfoContext(workCtx, "position scanner stopped")
	close(p.jobs)
	workers.Wait()
	p.mu.Lock()
	clear(p.pending)
	p.mu.Unlock()
	p.stopWorkers()
	p.logger.InfoContext(workCtx, "position workers stopped")
	close(p.done)
}

func (p *Pool) Shutdown(ctx context.Context) error {
	p.stopScan()
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		p.stopWorkers()
		<-p.done
		return fmt.Errorf("stop position workers: %w", ctx.Err())
	}
}

func (p *Pool) enqueue(ctx context.Context, value model.PositionRequest) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.pending[value.TripID]; ok {
		return "duplicate"
	}
	job := &task{value: value, link: trace.SpanContextFromContext(ctx)}
	select {
	case p.jobs <- job:
		p.pending[value.TripID] = job
		p.metrics.queue.Record(ctx, int64(len(p.jobs)))
		return "queued"
	default:
		return dropped
	}
}

func (p *Pool) Cancel(id uuid.UUID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if job, ok := p.pending[id]; ok {
		if job.cancel != nil {
			job.cancel()
		}
		delete(p.pending, id)
	}
}

func (p *Pool) claim(ctx context.Context, job *task) (context.Context, context.CancelFunc, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.metrics.queue.Record(ctx, int64(len(p.jobs)))
	if p.pending[job.value.TripID] != job || ctx.Err() != nil {
		return ctx, nil, false
	}
	taskCtx, cancel := context.WithTimeout(ctx, p.timeout)
	job.cancel = cancel
	p.active++
	p.metrics.active.Record(ctx, p.active)
	return taskCtx, cancel, true
}

func (p *Pool) release(ctx context.Context, job *task) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending[job.value.TripID] == job {
		delete(p.pending, job.value.TripID)
	}
	p.active--
	p.metrics.active.Record(ctx, p.active)
}
