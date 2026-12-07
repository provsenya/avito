package tripcommands_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/consumer/tripcommands"
	"github.com/provsenya/avito/internal/model"
)

func body(t *testing.T, id, driver uuid.UUID) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"command_id": id, "user_id": uuid.New(), "driver_id": driver, "start_point": map[string]int{"latitude": 0, "longitude": 0}, "end_point": map[string]int{"latitude": 0, "longitude": 0}, "price": 0, "issued_at": "2026-12-07T12:00:00Z", "future_field": "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMessages(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		duplicate, invalid, dlqFailure bool
		failure                        error
	}{{name: "valid"}, {name: "duplicate", duplicate: true}, {name: "invalid", invalid: true}, {name: "repository error", failure: errors.New("database failure")}, {name: "DLQ unavailable", invalid: true, dlqFailure: true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			creator := NewMockcreator(ctrl)
			writer := NewMockwriter(ctrl)
			id, driver := uuid.New(), uuid.New()
			payload := body(t, id, driver)
			if tc.invalid {
				payload = []byte("invalid json")
			}
			if !tc.invalid {
				creator.EXPECT().Execute(gomock.Any(), id, gomock.Any()).Return(tc.duplicate, tc.failure)
			}
			message := model.Message{Topic: "commands", Partition: 2, Offset: 42, Key: []byte(driver.String()), Value: payload, Headers: []model.Header{{Key: "source", Value: []byte("test")}}}
			if tc.invalid || tc.failure != nil {
				writer.EXPECT().Publish(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, dlq model.Message) error {
					headers := map[string]string{}
					for _, h := range dlq.Headers {
						headers[h.Key] = string(h.Value)
					}
					if dlq.Topic != "dlq" || string(dlq.Value) != string(payload) || string(dlq.Key) != string(message.Key) || headers["source"] != "test" || headers["dlq.original_topic"] != "commands" || headers["dlq.original_partition"] != "2" || headers["dlq.original_offset"] != "42" || headers["dlq.reason"] == "" || headers["dlq.error"] == "" || headers["dlq.occurred_at"] == "" {
						t.Fatalf("DLQ=%+v", dlq)
					}
					if tc.dlqFailure {
						return errors.New("DLQ unavailable")
					}
					return nil
				})
			}
			h, err := tripcommands.New(creator, writer, "dlq", slog.New(slog.NewJSONHandler(io.Discard, nil)), noop.NewMeterProvider().Meter("test"))
			if err != nil {
				t.Fatal(err)
			}
			err = h.Handle(context.Background(), message)
			if (err != nil) != tc.dlqFailure {
				t.Fatalf("error=%v", err)
			}
		})
	}
}
