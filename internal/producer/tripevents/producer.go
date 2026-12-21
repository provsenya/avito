package tripevents

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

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
type Producer struct {
	writer    writer
	topic     string
	published metric.Int64Counter
}

func New(writer writer, topic string, meter metric.Meter) (*Producer, error) {
	counter, err := meter.Int64Counter("tripgo.events.published")
	if err != nil {
		return nil, err
	}
	return &Producer{writer: writer, topic: topic, published: counter}, nil
}

func (p *Producer) PublishCompleted(ctx context.Context, trip model.Trip) error {
	err := p.publish(ctx, trip)
	result := "ok"
	if err != nil {
		result = "error"
	}
	p.published.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
	return err
}

func (p *Producer) publish(ctx context.Context, trip model.Trip) error {
	if trip.FinishedAt == nil {
		return fmt.Errorf("completed trip has no finished_at")
	}
	event := Event{EventID: uuid.New(), EventType: "trip.completed", TripID: trip.ID, UserID: trip.UserID, DriverID: trip.DriverID, Price: trip.Price, StartedAt: trip.StartedAt.UTC(), FinishedAt: trip.FinishedAt.UTC(), OccurredAt: time.Now().UTC()}
	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode completed event: %w", err)
	}
	message := model.Message{Topic: p.topic, Key: []byte(trip.ID.String()), Value: body, Headers: []model.Header{{Key: "event_type", Value: []byte(event.EventType)}, {Key: "event_id", Value: []byte(event.EventID.String())}, {Key: "content-type", Value: []byte("application/json")}}}
	if err := p.writer.Publish(ctx, message); err != nil {
		return fmt.Errorf("publish completed event: %w", err)
	}
	return nil
}
