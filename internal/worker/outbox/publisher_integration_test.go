//go:build integration

package outbox_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/infra/postgres/transaction"
	"github.com/provsenya/avito/internal/infra/resilience"
	"github.com/provsenya/avito/internal/model"
	repo "github.com/provsenya/avito/internal/repository/outbox"
	trips "github.com/provsenya/avito/internal/repository/trip"
	"github.com/provsenya/avito/internal/testutil/database"
	"github.com/provsenya/avito/internal/usecase/trip/finish"
	"github.com/provsenya/avito/internal/worker/outbox"
)

type counter struct{}

func (counter) Record(context.Context, string) {}

type send func(context.Context, model.Message) error

func (f send) Publish(ctx context.Context, m model.Message) error { return f(ctx, m) }
func TestAtomicFinishAndDelivery(t *testing.T) {
	pool := database.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx := transaction.NewTxManager(pool, time.Second)
	store := repo.New(pool, time.Second)
	tripRepo := trips.NewTripRepository(pool, time.Second)
	uc := finish.New(tripRepo, trips.NewStatusHistoryRepository(pool, time.Second), tx, slog.Default(), counter{}, store)
	id := uuid.New()
	if err := tripRepo.Create(ctx, model.Trip{ID: id, UserID: uuid.New(), DriverID: uuid.New(), Status: "active", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec("ALTER TABLE outbox_events ADD CONSTRAINT force_failure CHECK(false)")
	if _, err := uc.Execute(ctx, id); err == nil {
		t.Fatal("expected outbox insert failure")
	}
	v, err := tripRepo.GetByID(ctx, id)
	if err != nil || v.Status != "active" {
		t.Fatalf("status=%s err=%v", v.Status, err)
	}
	exec("ALTER TABLE outbox_events DROP CONSTRAINT force_failure")
	if _, err := uc.Execute(ctx, id); err != nil {
		t.Fatal(err)
	}
	worker := func(s send) *outbox.Publisher {
		t.Helper()
		p, err := outbox.New(store, tx, s, config.OutboxConfig{Batch: 10}, "events", resilience.Policy{Initial: time.Hour, Max: time.Hour, Multiplier: 2}, noop.NewMeterProvider().Meter("test"))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	var original string
	unavailable := worker(func(_ context.Context, m model.Message) error {
		original = string(m.Value)
		return errors.New("broker down")
	})
	if err := unavailable.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	var saved bool
	if err := pool.QueryRow(ctx, `SELECT published_at IS NULL AND attempts=1 AND last_error='broker down' AND next_attempt_at>now() FROM outbox_events WHERE aggregate_id=$1`, id).Scan(&saved); err != nil || !saved {
		t.Fatalf("saved=%t err=%v", saved, err)
	}
	exec("UPDATE outbox_events SET next_attempt_at=now()")
	entered := make(chan struct{})
	release := make(chan struct{})
	first := worker(func(ctx context.Context, m model.Message) error {
		if string(m.Value) != original {
			return errors.New("event changed on redelivery")
		}
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	done := make(chan error, 1)
	go func() { done <- first.Poll(ctx) }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	second := worker(func(context.Context, model.Message) error { t.Error("duplicate publication"); return nil })
	err = second.Poll(ctx)
	close(release)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := store.Stats(ctx)
	if err != nil || n != 0 {
		t.Fatalf("pending=%d err=%v", n, err)
	}
}

func TestHeadOfTripBlocksLaterEvents(t *testing.T) {
	pool := database.New(t)
	ctx := t.Context()
	store := repo.New(pool, time.Second)
	tripID := uuid.New()
	insert := func(seconds, delay int) uuid.UUID {
		t.Helper()
		id := uuid.New()
		_, err := pool.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,event_type,payload,created_at,next_attempt_at)
   VALUES($1,'trip',$2,'test','{}',now()+$3 * interval '1 second',now()+$4 * interval '1 second')`, id, tripID, seconds, delay)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := insert(-2, 3600)
	second := insert(-1, -1)
	check := func(want ...uuid.UUID) {
		t.Helper()
		batch, err := store.Claim(ctx, 10)
		if err != nil || len(batch) != len(want) {
			t.Fatalf("claim=%v err=%v", batch, err)
		}
		for i, id := range want {
			if batch[i].ID != id {
				t.Fatal(batch)
			}
		}
	}
	check()
	if _, err := pool.Exec(ctx, "UPDATE outbox_events SET next_attempt_at=now() WHERE id=$1", first); err != nil {
		t.Fatal(err)
	}
	check(first)
	if err := store.Published(ctx, first); err != nil {
		t.Fatal(err)
	}
	check(second)
}
