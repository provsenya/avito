package outbox

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/infra/resilience"
	"github.com/provsenya/avito/internal/model"
	"github.com/provsenya/avito/internal/producer/tripevents"
)

type store interface {
	Claim(context.Context, int) ([]model.OutboxEvent, error)
	Published(context.Context, uuid.UUID) error
	Failed(context.Context, uuid.UUID, string, time.Duration) error
	Stats(context.Context) (int64, float64, error)
}
type transaction interface {
	Do(context.Context, func(context.Context) error) error
}
type writer interface {
	Publish(context.Context, model.Message) error
}
type Publisher struct {
	repo              store
	tx                transaction
	writer            writer
	cfg               config.OutboxConfig
	topic             string
	policy            resilience.Policy
	pending           metric.Int64Gauge
	age               metric.Float64Histogram
	published, events metric.Int64Counter
}

func New(repo store, tx transaction, w writer, cfg config.OutboxConfig, topic string, policy resilience.Policy, meter metric.Meter) (*Publisher, error) {
	p := &Publisher{repo: repo, tx: tx, writer: w, cfg: cfg, topic: topic, policy: policy}
	var err error
	if p.pending, err = meter.Int64Gauge("tripgo.outbox.pending"); err != nil {
		return nil, err
	}
	if p.age, err = meter.Float64Histogram("tripgo.outbox.age", metric.WithUnit("s")); err != nil {
		return nil, err
	}
	if p.published, err = meter.Int64Counter("tripgo.outbox.published"); err != nil {
		return nil, err
	}
	p.events, err = meter.Int64Counter("tripgo.events.published")
	return p, err
}

func (p *Publisher) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(p.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := p.Poll(ctx); err != nil && ctx.Err() == nil {
				logger.ErrorContext(ctx, "outbox poll failed", "error", err)
			}
		}
	}
}

func (p *Publisher) Poll(ctx context.Context) error {
	var ok, failed int64
	err := p.tx.Do(ctx, func(ctx context.Context) error {
		batch, err := p.repo.Claim(ctx, p.cfg.Batch)
		if err != nil {
			return err
		}
		for _, event := range batch {
			if err = p.writer.Publish(ctx, tripevents.Message(p.topic, event)); err != nil {
				failed++
				err = p.repo.Failed(ctx, event.ID, err.Error(), p.policy.Delay(event.Attempts))
			} else {
				ok++
				err = p.repo.Published(ctx, event.ID)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for result, count := range map[string]int64{"ok": ok, "error": failed} {
		if count > 0 {
			attrs := metric.WithAttributes(attribute.String("result", result))
			p.published.Add(ctx, count, attrs)
			p.events.Add(ctx, count, attrs)
		}
	}
	pending, age, err := p.repo.Stats(ctx)
	if err == nil {
		p.pending.Record(ctx, pending)
		if pending > 0 {
			p.age.Record(ctx, age)
		}
	}
	return err
}
