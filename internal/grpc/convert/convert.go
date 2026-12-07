package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/provsenya/avito/internal/domain/trip"
	pb "github.com/provsenya/avito/internal/generated/trip/v1"
	"github.com/provsenya/avito/internal/model"
)

func ID(value, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, &trip.ValidationError{Field: field, Message: "must be a nonempty UUID"}
	}
	return id, nil
}

func coordinates(value *pb.Coordinates, field string) (trip.Coordinates, error) {
	if value == nil {
		return trip.Coordinates{}, &trip.ValidationError{Field: field, Message: "is required"}
	}
	return trip.Coordinates{Latitude: value.Latitude, Longitude: value.Longitude}, nil
}

func Create(value *pb.CreateTripRequest) (model.CreateTrip, error) {
	var input model.CreateTrip
	var err error
	if input.UserID, err = ID(value.GetUserId(), "user_id"); err != nil {
		return input, err
	}
	if input.DriverID, err = ID(value.GetDriverId(), "driver_id"); err != nil {
		return input, err
	}
	if input.StartPoint, err = coordinates(value.GetStartPoint(), "start_point"); err != nil {
		return input, err
	}
	if input.EndPoint, err = coordinates(value.GetEndPoint(), "end_point"); err != nil {
		return input, err
	}
	input.Price = value.GetPrice()
	return input, nil
}

func Add(value *pb.AddPositionRequest) (model.Position, error) {
	var input model.Position
	var err error
	if input.TripID, err = ID(value.GetTripId(), "trip_id"); err != nil {
		return input, err
	}
	if input.Coordinates, err = coordinates(value.GetCoordinates(), "coordinates"); err != nil {
		return input, err
	}
	if value.GetRecordedAt() == nil || value.GetRecordedAt().CheckValid() != nil {
		return input, &trip.ValidationError{Field: "recorded_at", Message: "must be a valid timestamp"}
	}
	input.RecordedAt = value.RecordedAt.AsTime()
	return input, nil
}

func timestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value)
}

func nullable(value *time.Time) *timestamppb.Timestamp {
	if value == nil {
		return nil
	}
	return timestamp(*value)
}

func Trip(value model.Trip) *pb.Trip {
	status := pb.TripStatus_TRIP_STATUS_UNSPECIFIED
	switch value.Status {
	case trip.StatusActive:
		status = pb.TripStatus_TRIP_STATUS_ACTIVE
	case trip.StatusCompleted:
		status = pb.TripStatus_TRIP_STATUS_COMPLETED
	}
	return &pb.Trip{Id: value.ID.String(), UserId: value.UserID.String(), DriverId: value.DriverID.String(), StartPoint: &pb.Coordinates{Latitude: value.StartPoint.Latitude, Longitude: value.StartPoint.Longitude}, EndPoint: &pb.Coordinates{Latitude: value.EndPoint.Latitude, Longitude: value.EndPoint.Longitude}, Price: value.Price, Status: status, StartedAt: timestamp(value.StartedAt), FinishedAt: nullable(value.FinishedAt), LastPositionAt: nullable(value.LastPositionAt)}
}

func Position(value model.Position) *pb.Position {
	return &pb.Position{Id: value.ID, TripId: value.TripID.String(), Coordinates: &pb.Coordinates{Latitude: value.Coordinates.Latitude, Longitude: value.Coordinates.Longitude}, RecordedAt: timestamp(value.RecordedAt)}
}
