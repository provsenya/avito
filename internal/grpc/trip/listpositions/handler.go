package listpositions

import (
	"context"

	pb "github.com/provsenya/avito/internal/generated/trip/v1"
	"github.com/provsenya/avito/internal/grpc/convert"
	"github.com/provsenya/avito/internal/grpc/domainerror"
)

type Handler struct{ usecase usecase }

func New(u usecase) *Handler { return &Handler{usecase: u} }
func (h *Handler) ListPositions(ctx context.Context, request *pb.ListPositionsRequest) (*pb.ListPositionsResponse, error) {
	input, err := convert.ID(request.GetTripId(), "trip_id")
	if err != nil {
		return nil, domainerror.Map(err)
	}
	value, err := h.usecase.Execute(ctx, input)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	body := &pb.ListPositionsResponse{Positions: make([]*pb.Position, 0, len(value))}
	for _, position := range value {
		body.Positions = append(body.Positions, convert.Position(position))
	}
	return body, nil
}
