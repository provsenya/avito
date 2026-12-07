package tripevents_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/model"
	"github.com/provsenya/avito/internal/producer/tripevents"
)

func TestPublish(t *testing.T) {
	for _, failure := range []error{nil, errors.New("broker unavailable")} {
		ctrl := gomock.NewController(t)
		writer := NewMockwriter(ctrl)
		at := time.Now().UTC()
		trip := model.Trip{ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), Price: 1450, StartedAt: at.Add(-time.Hour), FinishedAt: &at}
		writer.EXPECT().Publish(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, message model.Message) error {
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
			return failure
		})
		producer, err := tripevents.New(writer, "events", noop.NewMeterProvider().Meter("test"))
		if err != nil {
			t.Fatal(err)
		}
		if err := producer.PublishCompleted(context.Background(), trip); !errors.Is(err, failure) {
			t.Fatalf("error=%v", err)
		}
	}
}
