package listpositions_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/provsenya/avito/internal/domain/trip"
	pb "github.com/provsenya/avito/internal/generated/trip/v1"
	"github.com/provsenya/avito/internal/grpc/trip/listpositions"
	"github.com/provsenya/avito/internal/model"
)

func TestHandler(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code codes.Code
	}{{nil, codes.OK}, {&trip.ValidationError{Field: "field", Message: "invalid"}, codes.InvalidArgument}, {trip.ErrNotFound, codes.NotFound}, {trip.ErrCompleted, codes.FailedPrecondition}, {trip.ErrDriverBusy, codes.AlreadyExists}, {errors.New("secret database"), codes.Internal}} {
		t.Run(tc.code.String(), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			u := NewMockusecase(ctrl)
			id := uuid.New()
			value := []model.Position{{ID: 42, TripID: id}}
			u.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(value, tc.err)
			response, err := listpositions.New(u).ListPositions(context.Background(), &pb.ListPositionsRequest{TripId: id.String()})
			if status.Code(err) != tc.code {
				t.Fatalf("error=%v", err)
			}
			if err == nil && response == nil {
				t.Fatal("missing response")
			}
			if err != nil && strings.Contains(err.Error(), "secret") {
				t.Fatal("internal detail exposed")
			}
		})
	}
}

func TestInvalidRequest(t *testing.T) {
	ctrl := gomock.NewController(t)
	u := NewMockusecase(ctrl)
	_, err := listpositions.New(u).ListPositions(context.Background(), nil)
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("error=%v", err)
	}
}
