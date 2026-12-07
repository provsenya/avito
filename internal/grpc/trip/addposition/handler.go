package addposition

import (
	"context"

	pb "github.com/provsenya/avito/internal/generated/trip/v1"
	"github.com/provsenya/avito/internal/grpc/convert"
	"github.com/provsenya/avito/internal/grpc/domainerror"
)

type Handler struct{ usecase usecase }

func New(u usecase) *Handler { return &Handler{usecase: u} }
func (h *Handler) AddPosition(ctx context.Context, request *pb.AddPositionRequest) (*pb.Position, error) {
	input, err := convert.Add(request)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	value, err := h.usecase.Execute(ctx, input)
	if err != nil {
		return nil, domainerror.Map(err)
	}
	return convert.Position(value), nil
}
