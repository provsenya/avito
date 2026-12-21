//go:build integration

package triprepo_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/infra/postgres/transaction"
	"github.com/provsenya/avito/internal/model"
	triprepo "github.com/provsenya/avito/internal/repository/trip"
)

func TestStaleTrips(t *testing.T) {
	pool := database(t)
	ctx := context.Background()
	repo := triprepo.NewTripRepository(pool, time.Second*5)
	old, fresh, completed, positioned := value(), value(), value(), value()
	old.StartedAt = time.Now().Add(-time.Hour)
	completed.StartedAt = old.StartedAt
	positioned.StartedAt = old.StartedAt
	for _, v := range []model.Trip{old, fresh, completed, positioned} {
		if err := repo.Create(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.Finish(ctx, completed.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateLastPosition(ctx, positioned.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	stale, err := repo.StaleTrips(ctx, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 1 || stale[0].TripID != old.ID || stale[0].DriverID != old.DriverID {
		t.Fatalf("stale=%+v", stale)
	}
}

func TestPositionsAtomicAndOrdered(t *testing.T) {
	pool := database(t)
	ctx := context.Background()
	repo := triprepo.NewTripRepository(pool, time.Second*5)
	tx := transaction.NewTxManager(pool, time.Second*5)
	v := value()
	if err := repo.Create(ctx, v); err != nil {
		t.Fatal(err)
	}
	newer := time.Now().UTC().Truncate(time.Microsecond)
	older := newer.Add(-time.Minute)
	for _, at := range []time.Time{newer, older, older} {
		err := tx.Do(ctx, func(ctx context.Context) error {
			if _, err := repo.SavePosition(ctx, model.Position{TripID: v.ID, RecordedAt: at}); err != nil {
				return err
			}
			return repo.UpdateLastPosition(ctx, v.ID, at)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.GetByID(ctx, v.ID)
	if err != nil || got.LastPositionAt == nil || !got.LastPositionAt.Equal(newer) {
		t.Fatalf("trip=%+v error=%v", got, err)
	}
	points, err := repo.ListPositions(ctx, v.ID)
	if err != nil || len(points) != 3 {
		t.Fatalf("positions=%+v error=%v", points, err)
	}
	if !points[0].RecordedAt.Equal(older) || points[0].ID >= points[1].ID || !points[2].RecordedAt.Equal(newer) {
		t.Fatalf("wrong order=%+v", points)
	}
	sentinel := errors.New("forced rollback")
	err = tx.Do(ctx, func(ctx context.Context) error {
		if _, err := repo.SavePosition(ctx, model.Position{TripID: v.ID, RecordedAt: newer.Add(time.Hour)}); err != nil {
			return err
		}
		if err := repo.UpdateLastPosition(ctx, v.ID, newer.Add(time.Hour)); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("error=%v", err)
	}
	got, err = repo.GetByID(ctx, v.ID)
	if err != nil || !got.LastPositionAt.Equal(newer) {
		t.Fatalf("position time changed: %+v %v", got, err)
	}
	points, err = repo.ListPositions(ctx, v.ID)
	if err != nil || len(points) != 3 {
		t.Fatalf("orphan point: %+v %v", points, err)
	}
	if _, err := repo.ListPositions(ctx, uuid.New()); err != nil {
		t.Fatal(err)
	}
}

func TestPositionUpdateFailureRollsBackInsert(t *testing.T) {
	pool := database(t)
	ctx := context.Background()
	repo := triprepo.NewTripRepository(pool, time.Second*5)
	tx := transaction.NewTxManager(pool, time.Second*5)
	v := value()
	if err := repo.Create(ctx, v); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE trips ADD CONSTRAINT fail_position_update CHECK(last_position_at IS NULL)"); err != nil {
		t.Fatal(err)
	}
	err := tx.Do(ctx, func(ctx context.Context) error {
		if _, err := repo.SavePosition(ctx, model.Position{TripID: v.ID, RecordedAt: time.Now()}); err != nil {
			return err
		}
		return repo.UpdateLastPosition(ctx, v.ID, time.Now())
	})
	if err == nil {
		t.Fatal("expected update failure")
	}
	points, err := repo.ListPositions(ctx, v.ID)
	if err != nil || len(points) != 0 {
		t.Fatalf("orphan points: %+v %v", points, err)
	}
}

func TestPositionMigrationsRollback(t *testing.T) {
	pool := database(t)
	ctx := context.Background()
	for _, name := range []string{"00004_index_stale_trips.sql", "00003_create_trip_positions.sql"} {
		raw, err := os.ReadFile("../../../migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		down := strings.Split(string(raw), "-- +goose Down")[1]
		if _, err := pool.Exec(ctx, down); err != nil {
			t.Fatal(err)
		}
	}
	var hasColumn bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='trips' AND column_name='last_position_at')").Scan(&hasColumn); err != nil {
		t.Fatal(err)
	}
	var table *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('trip_positions')::text").Scan(&table); err != nil {
		t.Fatal(err)
	}
	if hasColumn || table != nil {
		t.Fatalf("column=%v table=%v", hasColumn, table)
	}
}
