package convert_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/provsenya/avito/internal/domain/trip"
	pb "github.com/provsenya/avito/internal/generated/trip/v1"
	"github.com/provsenya/avito/internal/grpc/convert"
	"github.com/provsenya/avito/internal/model"
)

func TestTripAndTimes(t *testing.T) {
	id := uuid.New()
	at := time.Now().UTC()
	v := model.Trip{ID: id, UserID: uuid.New(), DriverID: uuid.New(), Price: 1450, Status: trip.StatusCompleted, StartedAt: at, FinishedAt: &at, LastPositionAt: &at, StartPoint: trip.Coordinates{Latitude: 12, Longitude: 34}}
	got := convert.Trip(v)
	if got.Id != id.String() || got.UserId != v.UserID.String() || got.DriverId != v.DriverID.String() || got.Price != 1450 || got.Status != pb.TripStatus_TRIP_STATUS_COMPLETED || !got.StartedAt.AsTime().Equal(at) || !got.FinishedAt.AsTime().Equal(at) || got.StartPoint.Latitude != 12 || !got.LastPositionAt.AsTime().Equal(at) {
		t.Fatalf("trip=%v", got)
	}
	zero := time.Time{}
	empty := convert.Trip(model.Trip{FinishedAt: &zero})
	if empty.StartedAt != nil || empty.FinishedAt != nil || empty.LastPositionAt != nil || empty.Status != pb.TripStatus_TRIP_STATUS_UNSPECIFIED {
		t.Fatal(empty)
	}
	active := convert.Trip(model.Trip{Status: trip.StatusActive})
	if active.Status != pb.TripStatus_TRIP_STATUS_ACTIVE {
		t.Fatal(active)
	}
	point := convert.Position(model.Position{ID: 42, TripID: id, RecordedAt: at})
	if point.Id != 42 || point.TripId != id.String() || !point.RecordedAt.AsTime().Equal(at) {
		t.Fatal(point)
	}
	if convert.Position(model.Position{}).RecordedAt != nil {
		t.Fatal("zero time must be absent")
	}
}

func TestRequests(t *testing.T) {
	id, driver := uuid.New(), uuid.New()
	request := &pb.CreateTripRequest{UserId: id.String(), DriverId: driver.String(), StartPoint: &pb.Coordinates{Latitude: 1}, EndPoint: &pb.Coordinates{Longitude: 2}, Price: 42}
	got, err := convert.Create(request)
	if err != nil || got.UserID != id || got.DriverID != driver || got.StartPoint.Latitude != 1 || got.EndPoint.Longitude != 2 || got.Price != 42 {
		t.Fatalf("input=%+v err=%v", got, err)
	}
	for _, request := range []*pb.CreateTripRequest{nil, {}, {UserId: id.String(), DriverId: driver.String()}, {UserId: id.String(), DriverId: "bad"}, {UserId: id.String(), DriverId: driver.String(), StartPoint: &pb.Coordinates{}}} {
		if _, err := convert.Create(request); err == nil {
			t.Fatal("invalid create accepted")
		}
	}
	point := &pb.AddPositionRequest{TripId: id.String(), Coordinates: &pb.Coordinates{Latitude: 1}, RecordedAt: timestamppb.New(time.Unix(0, 0))}
	value, err := convert.Add(point)
	if err != nil || value.TripID != id || !value.RecordedAt.Equal(time.Unix(0, 0)) {
		t.Fatalf("point=%+v err=%v", value, err)
	}
	for _, request := range []*pb.AddPositionRequest{nil, {}, {TripId: id.String()}, {TripId: id.String(), Coordinates: &pb.Coordinates{}}, {TripId: id.String(), Coordinates: &pb.Coordinates{}, RecordedAt: &timestamppb.Timestamp{Seconds: 253402300800}}} {
		if _, err := convert.Add(request); err == nil {
			t.Fatal("invalid position accepted")
		}
	}
}
