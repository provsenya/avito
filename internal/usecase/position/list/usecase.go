package list

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/model"
)

type Usecase struct{ trips tripRepository }

func New(trips tripRepository) *Usecase { return &Usecase{trips: trips} }
func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) ([]model.Position, error) {
	if _, err := u.trips.GetByID(ctx, id); err != nil {
		return nil, fmt.Errorf("get trip: %w", err)
	}
	values, err := u.trips.ListPositions(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list positions: %w", err)
	}
	return values, nil
}
