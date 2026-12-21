package save

import (
	"net/http"

	"github.com/provsenya/avito/api"
	"github.com/provsenya/avito/internal/domain/trip"
	"github.com/provsenya/avito/internal/http/domainerror"
	"github.com/provsenya/avito/internal/http/request"
	"github.com/provsenya/avito/internal/http/response"
	"github.com/provsenya/avito/internal/model"
)

type Handler struct{ usecase usecase }

func New(u usecase) *Handler { return &Handler{usecase: u} }
func (h *Handler) CreateTripPosition(w http.ResponseWriter, r *http.Request, id api.TripId) {
	var body api.CreateTripPositionJSONRequestBody
	if err := request.Decode(w, r, &body, map[string][]string{"coordinates": {"latitude", "longitude"}, "recorded_at": nil}); err != nil {
		domainerror.Write(w, r, &trip.ValidationError{Field: "body", Message: err.Error()})
		return
	}
	value, err := h.usecase.Execute(r.Context(), model.Position{TripID: id, Coordinates: response.Coordinates(body.Coordinates), RecordedAt: body.RecordedAt})
	if err != nil {
		domainerror.Write(w, r, err)
		return
	}
	response.JSON(w, http.StatusCreated, response.Position(value))
}
