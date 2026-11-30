package response

import (
	"encoding/json"
	"net/http"

	"github.com/provsenya/avito/api"
	"github.com/provsenya/avito/internal/domain/trip"
)

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func Coordinates(value api.Coordinates) trip.Coordinates {
	return trip.Coordinates{
		Latitude:  value.Latitude,
		Longitude: value.Longitude,
	}
}

func Trip(value trip.Trip) api.Trip {
	return api.Trip{
		Id:       value.ID,
		UserId:   value.UserID,
		DriverId: value.DriverID,
		StartPoint: api.Coordinates{
			Latitude:  value.StartPoint.Latitude,
			Longitude: value.StartPoint.Longitude,
		},
		EndPoint: api.Coordinates{
			Latitude:  value.EndPoint.Latitude,
			Longitude: value.EndPoint.Longitude,
		},
		Price:          value.Price,
		Status:         api.TripStatus(value.Status),
		StartedAt:      value.StartedAt,
		FinishedAt:     value.FinishedAt,
		LastPositionAt: value.LastPositionAt,
	}
}

func Position(value trip.Position) api.TripPosition {
	return api.TripPosition{Id: value.ID, TripId: value.TripID, Coordinates: api.Coordinates{Latitude: value.Coordinates.Latitude, Longitude: value.Coordinates.Longitude}, RecordedAt: value.RecordedAt}
}
