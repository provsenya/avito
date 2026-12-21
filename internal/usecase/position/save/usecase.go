package save

import (
	"context"
	"fmt"

	"github.com/provsenya/avito/internal/domain/trip"
	"github.com/provsenya/avito/internal/model"
)

type Usecase struct {
	trips  tripRepository
	tx     txManager
	queue  queue
	clock  clock
	events events
}

func New(trips tripRepository, tx txManager, queue queue, clock clock, events events) *Usecase {
	return &Usecase{trips: trips, tx: tx, queue: queue, clock: clock, events: events}
}

func (u *Usecase) Execute(ctx context.Context, value model.Position) (model.Position, error) {
	if err := value.Validate(u.clock.Now()); err != nil {
		return model.Position{}, err
	}
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		t, err := u.trips.GetForUpdate(ctx, value.TripID)
		if err != nil {
			return err
		}
		if t.Status != trip.StatusActive {
			return trip.ErrCompleted
		}
		value, err = u.trips.SavePosition(ctx, value)
		if err != nil {
			return err
		}
		return u.trips.UpdateLastPosition(ctx, value.TripID, value.RecordedAt)
	})
	if err != nil {
		return model.Position{}, fmt.Errorf("save position: %w", err)
	}
	u.queue.Cancel(value.TripID)
	u.events.Record(ctx, "position_saved")
	return value, nil
}
