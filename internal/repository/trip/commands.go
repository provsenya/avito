package triprepo

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/infra/postgres/transaction"
)

func (r *TripRepository) ReserveCommand(ctx context.Context, commandID, tripID uuid.UUID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()
	query, args, err := r.statement.Insert("processed_commands").Columns("command_id", "trip_id").Values(commandID, tripID).Suffix("ON CONFLICT (command_id) DO NOTHING").ToSql()
	if err != nil {
		return false, fmt.Errorf("build processed command: %w", err)
	}
	tag, err := transaction.ExecutorFromContext(ctx, r.pool).Exec(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("reserve command: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}
