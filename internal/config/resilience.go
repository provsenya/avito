package config

import (
	"fmt"
	"math"
	"strconv"
	"time"
)

type OutboxConfig struct {
	Interval time.Duration
	Batch    int
}

func floatValue(key string) (float64, error) {
	raw, err := required(key)
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid %s", key)
	}
	return v, nil
}

func positiveInt(key string) (int, error) {
	v, err := int32Value(key)
	if err != nil {
		return 0, err
	}
	if v < 1 {
		return 0, fmt.Errorf("%s must be positive", key)
	}
	return int(v), nil
}

func loadResilience(c *Config) error {
	p := &c.Retry
	var err error
	if p.Attempts, err = positiveInt("PUSH_RETRY_MAX_ATTEMPTS"); err != nil {
		return err
	}
	if p.Initial, err = positiveDuration("PUSH_BACKOFF_INITIAL"); err != nil {
		return err
	}
	if p.Max, err = positiveDuration("PUSH_BACKOFF_MAX"); err != nil {
		return err
	}
	if p.Multiplier, err = floatValue("PUSH_BACKOFF_MULTIPLIER"); err != nil {
		return err
	}
	if p.Jitter, err = floatValue("PUSH_BACKOFF_JITTER"); err != nil {
		return err
	}
	if p.Max < p.Initial || p.Multiplier < 1 || p.Jitter < 0 || p.Jitter > 1 {
		return fmt.Errorf("invalid push backoff bounds")
	}
	if c.Push.RPS, err = floatValue("PUSH_RATE_LIMIT_RPS"); err != nil {
		return err
	}
	if c.Push.RPS <= 0 {
		return fmt.Errorf("PUSH_RATE_LIMIT_RPS must be positive")
	}
	if c.Push.Burst, err = positiveInt("PUSH_RATE_LIMIT_BURST"); err != nil {
		return err
	}
	if c.Outbox.Batch, err = positiveInt("OUTBOX_BATCH_SIZE"); err != nil {
		return err
	}
	c.Outbox.Interval, err = positiveDuration("OUTBOX_POLL_INTERVAL")
	return err
}
