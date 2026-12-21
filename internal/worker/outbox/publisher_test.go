package outbox

import (
	"context"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }
func TestStopBeforeTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var p Publisher
		p.cfg.Interval = time.Hour
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); p.Run(ctx, slog.Default()) }()
		synctest.Wait()
		cancel()
		<-done
	})
}
