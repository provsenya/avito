package create

import (
	"context"

	pb "github.com/provsenya/avito/internal/generated/trip/v1"
	"github.com/provsenya/avito/internal/grpc/convert"
	"github.com/provsenya/avito/internal/grpc/domainerror"
)

type Handler struct{ usecase usecase }

func New(u usecase) *Handler { return &Handler{usecase: u} }
func (h *Handler) CreateTrip(ctx context.Context, request *pb.CreateTripRequest) (*pb.Trip, error) {
	input, err := convert.Create(request)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	value, err := h.usecase.Execute(ctx, input)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	return convert.Trip(value), nil
}
