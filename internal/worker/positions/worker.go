package positions

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

func (p *Pool) worker(ctx context.Context) {
	for job := range p.jobs {
		taskCtx, cancel, ok := p.claim(ctx, job)
		if !ok {
			p.metrics.requests.Add(ctx, 1, metric.WithAttributes(attribute.String("result", dropped)))
			continue
		}
		p.process(taskCtx, job)
		cancel()
		p.release(ctx, job)
	}
}

func (p *Pool) process(ctx context.Context, job *task) {
	options := []trace.SpanStartOption{trace.WithNewRoot()}
	if job.link.IsValid() {
		options = append(options, trace.WithLinks(trace.Link{SpanContext: job.link}))
	}
	ctx, span := p.tracer.Start(ctx, "positions.request", options...)
	defer span.End()
	started := time.Now()
	err := p.gateway.RequestPosition(ctx, job.value)
	result := "success"
	if err != nil {
		result = "error"
		span.RecordError(err)
		span.SetStatus(codes.Error, "push failed")
		span.SetAttributes(attribute.String("error.type", "push_error"))
		if errors.Is(err, context.Canceled) {
			result = dropped
		} else {
			p.logger.WarnContext(ctx, "position request failed", "trip_id", job.value.TripID, "error", err)
		}
	}
	p.metrics.requests.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
	p.metrics.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(attribute.String("result", result)))
}
