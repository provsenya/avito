package list

import (
	"net/http"

	"github.com/provsenya/avito/api"
	"github.com/provsenya/avito/internal/http/domainerror"
	"github.com/provsenya/avito/internal/http/response"
)

type Handler struct{ usecase usecase }

func New(u usecase) *Handler { return &Handler{usecase: u} }
func (h *Handler) ListTripPositions(w http.ResponseWriter, r *http.Request, id api.TripId) {
	values, err := h.usecase.Execute(r.Context(), id)
	if err != nil {
		domainerror.Write(w, r, err)
		return
	}
	body := api.TripPositionsResponse{Positions: make([]api.TripPosition, 0, len(values))}
	for _, value := range values {
		body.Positions = append(body.Positions, response.Position(value))
	}
	response.JSON(w, http.StatusOK, body)
}
