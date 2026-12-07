package createcommand_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/domain/trip"
	"github.com/provsenya/avito/internal/model"
	"github.com/provsenya/avito/internal/usecase/trip/createcommand"
)

func TestCommand(t *testing.T) {
	for _, tc := range []struct {
		duplicate bool
		err       error
	}{{}, {duplicate: true}, {err: trip.ErrDriverBusy}} {
		ctrl := gomock.NewController(t)
		inbox := NewMockinbox(ctrl)
		creator := NewMockcreator(ctrl)
		tx := NewMocktxManager(ctrl)
		events := NewMockevents(ctrl)
		id := uuid.New()
		input := model.CreateTrip{UserID: uuid.New(), DriverID: uuid.New()}
		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })
		inbox.EXPECT().ReserveCommand(gomock.Any(), id, gomock.Any()).Return(!tc.duplicate, nil)
		if !tc.duplicate {
			creator.EXPECT().Save(gomock.Any(), gomock.Any(), input).Return(model.Trip{}, tc.err)
			if tc.err == nil {
				events.EXPECT().Record(gomock.Any(), "created")
			}
		}
		u := createcommand.New(inbox, creator, tx, slog.New(slog.NewJSONHandler(io.Discard, nil)), events)
		duplicate, err := u.Execute(context.Background(), id, input)
		if !errors.Is(err, tc.err) || duplicate != tc.duplicate {
			t.Fatalf("duplicate=%v error=%v", duplicate, err)
		}
	}
}
