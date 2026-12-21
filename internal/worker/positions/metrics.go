package positions

import "go.opentelemetry.io/otel/metric"

type instruments struct {
	checks, requests metric.Int64Counter
	queue, active    metric.Int64Gauge
	duration         metric.Float64Histogram
}

func newInstruments(meter metric.Meter) (instruments, error) {
	var m instruments
	var err error
	if m.checks, err = meter.Int64Counter("tripgo.stale_checks"); err != nil {
		return m, err
	}
	if m.requests, err = meter.Int64Counter("tripgo.position_requests"); err != nil {
		return m, err
	}
	if m.queue, err = meter.Int64Gauge("tripgo.position_requests.queue.size"); err != nil {
		return m, err
	}
	if m.active, err = meter.Int64Gauge("tripgo.position_requests.workers.active"); err != nil {
		return m, err
	}
	if m.duration, err = meter.Float64Histogram("tripgo.position_requests.duration", metric.WithUnit("s")); err != nil {
		return m, err
	}
	return m, nil
}
