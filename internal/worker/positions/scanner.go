package positions

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
)

func (p *Pool) scan(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.ticker.Ticks():
			if ctx.Err() != nil {
				return
			}
			p.check(ctx)
		}
	}
}

func (p *Pool) check(ctx context.Context) {
	ctx, span := p.tracer.Start(ctx, "positions.check")
	defer span.End()
	values, err := p.repository.StaleTrips(ctx, p.cfg.StaleAfter)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "stale trips query failed")
		span.SetAttributes(attribute.String("error.type", "database_error"))
		if ctx.Err() == nil {
			p.logger.ErrorContext(ctx, "scan stale trips", "error", err)
		}
		return
	}
	for _, value := range values {
		if ctx.Err() != nil {
			return
		}
		result := p.enqueue(ctx, value)
		p.metrics.checks.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
		if result == dropped {
			p.logger.WarnContext(ctx, "position queue full", "trip_id", value.TripID)
		}
	}
}
