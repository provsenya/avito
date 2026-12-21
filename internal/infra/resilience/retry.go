package resilience

import (
	"context"
	"math"
	"math/rand/v2"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type Policy struct {
	Attempts           int
	Initial, Max       time.Duration
	Multiplier, Jitter float64
}

func (p Policy) Delay(retry int) time.Duration {
	base := min(float64(p.Max), float64(p.Initial)*math.Pow(p.Multiplier, float64(retry)))
	factor := 1 + p.Jitter*(2*rand.Float64()-1) //nolint:gosec // jitter only
	return time.Duration(min(float64(p.Max), base*factor))
}

type Retry struct {
	policy   Policy
	attempts metric.Int64Counter
}

func NewRetry(policy Policy, meter metric.Meter) (Retry, error) {
	counter, err := meter.Int64Counter("tripgo.retry.attempts")
	return Retry{policy, counter}, err
}

type Decision struct {
	Retry    bool
	After    time.Duration
	Explicit bool
}

func (r Retry) Do(ctx context.Context, operation string, call func() (Decision, error)) error {
	record := func(outcome string) {
		r.attempts.Add(ctx, 1, metric.WithAttributes(attribute.String("operation", operation), attribute.String("outcome", outcome)))
	}
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if attempt > 1 {
			record("retry")
		}
		d, err := call()
		if err == nil {
			record("success")
			return nil
		}
		if !d.Retry {
			return err
		}
		if attempt >= r.policy.Attempts {
			record("exhausted")
			return err
		}
		delay := d.After
		if !d.Explicit {
			delay = r.policy.Delay(attempt - 1)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			if ctx.Err() == context.DeadlineExceeded {
				record("exhausted")
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
}
