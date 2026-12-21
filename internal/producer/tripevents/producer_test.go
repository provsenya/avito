package tripevents_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/model"
	"github.com/provsenya/avito/internal/producer/tripevents"
)

func TestCompletedMessage(t *testing.T) {
	at := time.Now().UTC()
	trip := model.Trip{ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), Price: 1450, StartedAt: at.Add(-time.Hour), FinishedAt: &at}
	record, err := tripevents.Completed(trip)
	if err != nil {
		t.Fatal(err)
	}
	message := tripevents.Message("events", record)
	var event tripevents.Event
	if err := json.Unmarshal(message.Value, &event); err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{}
	for _, header := range message.Headers {
		headers[header.Key] = string(header.Value)
	}
	if message.Topic != "events" || string(message.Key) != trip.ID.String() || event.EventID == uuid.Nil || event.TripID != trip.ID || event.DriverID != trip.DriverID || event.UserID != trip.UserID || event.Price != 1450 || !event.StartedAt.Equal(trip.StartedAt) || !event.FinishedAt.Equal(at) || event.OccurredAt.IsZero() || headers["event_id"] != event.EventID.String() || headers["event_type"] != "trip.completed" || headers["content-type"] != "application/json" {
		t.Fatalf("message=%+v event=%+v", message, event)
	}
}
