package save_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/domain/trip"
	"github.com/provsenya/avito/internal/model"
	"github.com/provsenya/avito/internal/usecase/position/save"
)

func TestSave(t *testing.T) {
	failure := errors.New("database failure")
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                         string
		status                       trip.Status
		lock, insert, update, commit error
		invalid                      bool
	}{
		{name: "success", status: trip.StatusActive}, {name: "missing", lock: trip.ErrNotFound}, {name: "completed", status: trip.StatusCompleted}, {name: "insert failure", status: trip.StatusActive, insert: failure}, {name: "update failure", status: trip.StatusActive, update: failure}, {name: "commit failure", status: trip.StatusActive, commit: failure}, {name: "future", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := NewMocktripRepository(ctrl)
			tx := NewMocktxManager(ctrl)
			queue := NewMockqueue(ctrl)
			clock := NewMockclock(ctrl)
			events := NewMockevents(ctrl)
			point := model.Position{TripID: uuid.New(), RecordedAt: now}
			if tc.invalid {
				point.RecordedAt = now.Add(time.Hour)
			}
			clock.EXPECT().Now().Return(now)
			want := tc.lock
			if want == nil && tc.status != trip.StatusActive {
				want = trip.ErrCompleted
			}
			if !tc.invalid {
				tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
					if err := fn(ctx); err != nil {
						return err
					}
					return tc.commit
				})
				repo.EXPECT().GetForUpdate(gomock.Any(), point.TripID).Return(model.Trip{Status: tc.status}, tc.lock)
				if want == nil {
					saved := point
					saved.ID = 42
					repo.EXPECT().SavePosition(gomock.Any(), point).Return(saved, tc.insert)
					want = tc.insert
					if want == nil {
						repo.EXPECT().UpdateLastPosition(gomock.Any(), point.TripID, point.RecordedAt).Return(tc.update)
						want = tc.update
					}
				}
				if want == nil {
					want = tc.commit
				}
				if want == nil {
					queue.EXPECT().Cancel(point.TripID)
					events.EXPECT().Record(gomock.Any(), "position_saved")
				}
			}
			got, err := save.New(repo, tx, queue, clock, events).Execute(context.Background(), point)
			if tc.invalid {
				var validation *trip.ValidationError
				if !errors.As(err, &validation) {
					t.Fatalf("error=%v", err)
				}
				return
			}
			if !errors.Is(err, want) {
				t.Fatalf("error=%v want=%v", err, want)
			}
			if want == nil && (got.ID != 42 || !got.RecordedAt.Equal(now)) {
				t.Fatalf("position=%+v", got)
			}
		})
	}
}
