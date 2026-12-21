package createcommand

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/model"
)

type Usecase struct {
	inbox   inbox
	creator creator
	tx      txManager
	logger  *slog.Logger
	events  events
}

func New(inbox inbox, creator creator, tx txManager, logger *slog.Logger, events events) *Usecase {
	return &Usecase{inbox: inbox, creator: creator, tx: tx, logger: logger, events: events}
}

func (u *Usecase) Execute(ctx context.Context, commandID uuid.UUID, input model.CreateTrip) (bool, error) {
	if err := input.Validate(); err != nil {
		return false, err
	}
	id := uuid.New()
	inserted := false
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		inserted, err = u.inbox.ReserveCommand(ctx, commandID, id)
		if err != nil || !inserted {
			return err
		}
		_, err = u.creator.Save(ctx, id, input)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("create trip from command: %w", err)
	}
	if inserted {
		u.events.Record(ctx, "created")
		u.logger.InfoContext(ctx, "trip created", "trip_id", id)
	}
	return !inserted, nil
}
