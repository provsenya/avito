package list_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/domain/trip"
	"github.com/provsenya/avito/internal/model"
	"github.com/provsenya/avito/internal/usecase/position/list"
)

func TestList(t *testing.T) {
	for _, tc := range []struct{ fetch, positions error }{{}, {fetch: trip.ErrNotFound}, {positions: errors.New("database failure")}} {
		ctrl := gomock.NewController(t)
		repo := NewMocktripRepository(ctrl)
		id := uuid.New()
		repo.EXPECT().GetByID(gomock.Any(), id).Return(model.Trip{}, tc.fetch)
		values := []model.Position{{ID: 42, TripID: id}}
		if tc.fetch == nil {
			repo.EXPECT().ListPositions(gomock.Any(), id).Return(values, tc.positions)
		}
		got, err := list.New(repo).Execute(context.Background(), id)
		want := tc.fetch
		if want == nil {
			want = tc.positions
		}
		if !errors.Is(err, want) {
			t.Fatalf("error=%v", err)
		}
		if want == nil && (len(got) != 1 || got[0].ID != 42) {
			t.Fatalf("positions=%+v", got)
		}
	}
}
