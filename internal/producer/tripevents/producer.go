package tripevents

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/model"
)

type Event struct {
	EventID    uuid.UUID `json:"event_id"`
	EventType  string    `json:"event_type"`
	TripID     uuid.UUID `json:"trip_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	Price      int64     `json:"price"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at"`
	OccurredAt time.Time `json:"occurred_at"`
}

func Completed(trip model.Trip) (model.OutboxEvent, error) {
	if trip.FinishedAt == nil {
		return model.OutboxEvent{}, fmt.Errorf("completed trip has no finished_at")
	}
	event := Event{EventID: uuid.New(), EventType: "trip.completed", TripID: trip.ID, UserID: trip.UserID, DriverID: trip.DriverID, Price: trip.Price, StartedAt: trip.StartedAt.UTC(), FinishedAt: trip.FinishedAt.UTC(), OccurredAt: time.Now().UTC()}
	body, err := json.Marshal(event)
	if err != nil {
		return model.OutboxEvent{}, fmt.Errorf("encode completed event: %w", err)
	}
	return model.OutboxEvent{ID: event.EventID, TripID: trip.ID, Type: event.EventType, Payload: body}, nil
}

func Message(topic string, event model.OutboxEvent) model.Message {
	return model.Message{Topic: topic, Key: []byte(event.TripID.String()), Value: event.Payload, Headers: []model.Header{
		{Key: "event_type", Value: []byte(event.Type)},
		{Key: "event_id", Value: []byte(event.ID.String())},
		{Key: "content-type", Value: []byte("application/json")},
	}}
}
