package model

import (
	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/domain/trip"
)

type (
	Trip       = trip.Trip
	CreateTrip = trip.CreateInput
)

type (
	Position        = trip.Position
	PositionRequest struct{ TripID, DriverID uuid.UUID }
)
