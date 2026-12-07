package kafka

import (
	"context"
	"time"
)

func (c *Consumer) monitorLag(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.recordLag(ctx)
		}
	}
}

func (c *Consumer) recordLag(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	lags, err := c.admin.Lag(ctx, c.cfg.Group)
	if err != nil {
		return
	}
	group, ok := lags[c.cfg.Group]
	if !ok || group.Error() != nil {
		return
	}
	var total int64
	for _, partition := range group.Lag.Sorted() {
		if partition.Err != nil {
			return
		}
		total += partition.Lag
	}
	c.lag.Record(ctx, total)
}
