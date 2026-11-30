package triprepo

import (
	"context"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/infra/postgres/transaction"
	"github.com/provsenya/avito/internal/model"
)

func (r *TripRepository) SavePosition(ctx context.Context, value model.Position) (model.Position, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	query, args, err := r.statement.Insert("trip_positions").Columns("trip_id", "latitude", "longitude", "recorded_at").Values(value.TripID, value.Coordinates.Latitude, value.Coordinates.Longitude, value.RecordedAt).Suffix("RETURNING id").ToSql()
	if err != nil {
		return model.Position{}, fmt.Errorf("build position insert: %w", err)
	}
	if err := transaction.ExecutorFromContext(ctx, r.pool).QueryRow(ctx, query, args...).Scan(&value.ID); err != nil {
		return model.Position{}, fmt.Errorf("insert position: %w", err)
	}
	return value, nil
}

func (r *TripRepository) UpdateLastPosition(ctx context.Context, id uuid.UUID, at time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	query, args, err := r.statement.Update("trips").Set("last_position_at", sq.Expr("GREATEST(last_position_at, ?)", at)).Set("updated_at", sq.Expr("now()")).Where(sq.Eq{"id": id}).ToSql()
	if err != nil {
		return fmt.Errorf("build last position update: %w", err)
	}
	if _, err := transaction.ExecutorFromContext(ctx, r.pool).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("update last position: %w", err)
	}
	return nil
}

func (r *TripRepository) ListPositions(ctx context.Context, id uuid.UUID) ([]model.Position, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	query, args, err := r.statement.Select("id", "trip_id", "latitude", "longitude", "recorded_at").From("trip_positions").Where(sq.Eq{"trip_id": id}).OrderBy("recorded_at", "id").ToSql()
	if err != nil {
		return nil, fmt.Errorf("build positions query: %w", err)
	}
	rows, err := transaction.ExecutorFromContext(ctx, r.pool).Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("fetch positions: %w", err)
	}
	defer rows.Close()
	values := make([]model.Position, 0)
	for rows.Next() {
		var value model.Position
		if err := rows.Scan(&value.ID, &value.TripID, &value.Coordinates.Latitude, &value.Coordinates.Longitude, &value.RecordedAt); err != nil {
			return nil, fmt.Errorf("scan position: %w", err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read positions: %w", err)
	}
	return values, nil
}

func (r *TripRepository) StaleTrips(ctx context.Context, after time.Duration) ([]model.PositionRequest, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	query, args, err := r.statement.Select("id", "driver_id").From("trips").Where("status = 'active'").Where("COALESCE(last_position_at, started_at) < now() - (? * interval '1 second')", after.Seconds()).OrderBy("COALESCE(last_position_at, started_at)", "id").ToSql()
	if err != nil {
		return nil, fmt.Errorf("build stale trips query: %w", err)
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("fetch stale trips: %w", err)
	}
	defer rows.Close()
	values := make([]model.PositionRequest, 0)
	for rows.Next() {
		var value model.PositionRequest
		if err := rows.Scan(&value.TripID, &value.DriverID); err != nil {
			return nil, fmt.Errorf("scan stale trip: %w", err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read stale trips: %w", err)
	}
	return values, nil
}
