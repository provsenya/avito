package outbox

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/provsenya/avito/internal/infra/postgres/transaction"
	"github.com/provsenya/avito/internal/model"
	"github.com/provsenya/avito/internal/producer/tripevents"
)

type Repository struct {
	pool    transaction.Executor
	timeout time.Duration
}

func New(pool transaction.Executor, timeout time.Duration) *Repository {
	return &Repository{pool, timeout}
}

func (r *Repository) EnqueueCompleted(ctx context.Context, trip model.Trip) error {
	e, err := tripevents.Completed(trip)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	_, err = transaction.ExecutorFromContext(ctx, r.pool).Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,event_type,payload)
 VALUES ($1,'trip',$2,$3,$4)`, e.ID, e.TripID, e.Type, string(e.Payload))
	return err
}

func (r *Repository) Claim(ctx context.Context, limit int) ([]model.OutboxEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	rows, err := transaction.ExecutorFromContext(ctx, r.pool).Query(ctx, `
 SELECT e.id,e.aggregate_id,e.event_type,e.payload,e.attempts FROM outbox_events e
 WHERE e.published_at IS NULL AND e.next_attempt_at <= now()
 AND NOT EXISTS (
   SELECT 1 FROM outbox_events older WHERE older.aggregate_id=e.aggregate_id
   AND older.published_at IS NULL AND (older.created_at,older.id)<(e.created_at,e.id)
 )
 ORDER BY e.created_at,e.id LIMIT $1 FOR UPDATE OF e SKIP LOCKED`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[model.OutboxEvent])
}

func (r *Repository) Published(ctx context.Context, id uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	_, err := transaction.ExecutorFromContext(ctx, r.pool).Exec(ctx, "UPDATE outbox_events SET published_at=clock_timestamp(),last_error=NULL WHERE id=$1", id)
	return err
}

func (r *Repository) Failed(ctx context.Context, id uuid.UUID, reason string, delay time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	_, err := transaction.ExecutorFromContext(ctx, r.pool).Exec(ctx, `UPDATE outbox_events SET attempts=attempts+1,last_error=$2,
 next_attempt_at=clock_timestamp()+$3 * interval '1 second' WHERE id=$1`, id, reason, delay.Seconds())
	return err
}

func (r *Repository) Stats(ctx context.Context) (int64, float64, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var pending int64
	var age float64
	err := r.pool.QueryRow(ctx, `SELECT count(*),coalesce(extract(epoch from now()-min(created_at)),0) FROM outbox_events WHERE published_at IS NULL`).Scan(&pending, &age)
	return pending, age, err
}
