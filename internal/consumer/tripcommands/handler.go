package tripcommands

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/provsenya/avito/internal/domain/trip"
	"github.com/provsenya/avito/internal/model"
)

type coordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}
type command struct {
	CommandID uuid.UUID    `json:"command_id"`
	UserID    uuid.UUID    `json:"user_id"`
	DriverID  uuid.UUID    `json:"driver_id"`
	Start     *coordinates `json:"start_point"`
	End       *coordinates `json:"end_point"`
	Price     *int64       `json:"price"`
	IssuedAt  time.Time    `json:"issued_at"`
}
type Handler struct {
	creator  creator
	writer   writer
	dlq      string
	logger   *slog.Logger
	consumed metric.Int64Counter
}

func New(creator creator, writer writer, dlq string, logger *slog.Logger, meter metric.Meter) (*Handler, error) {
	counter, err := meter.Int64Counter("tripgo.commands.consumed")
	if err != nil {
		return nil, err
	}
	return &Handler{creator: creator, writer: writer, dlq: dlq, logger: logger, consumed: counter}, nil
}

func (h *Handler) Handle(ctx context.Context, message model.Message) error {
	result, err := h.process(ctx, message)
	if err != nil {
		return err
	}
	h.consumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
	return nil
}

func (h *Handler) process(ctx context.Context, message model.Message) (string, error) {
	id, input, err := decode(message.Value)
	reason := "invalid_request"
	if err == nil {
		if string(message.Key) != input.DriverID.String() {
			err = &trip.ValidationError{Field: "key", Message: "must equal driver_id"}
		} else {
			var duplicate bool
			duplicate, err = h.creator.Execute(ctx, id, input)
			if err == nil {
				if duplicate {
					return "duplicate", nil
				}
				return "ok", nil
			}
			reason = "processing_error"
		}
	}
	headers := append([]model.Header(nil), message.Headers...)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	headers = append(headers, model.Header{Key: "dlq.reason", Value: []byte(reason)}, model.Header{Key: "dlq.error", Value: []byte(err.Error())}, model.Header{Key: "dlq.original_topic", Value: []byte(message.Topic)}, model.Header{Key: "dlq.original_partition", Value: []byte(strconv.Itoa(int(message.Partition)))}, model.Header{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(message.Offset, 10))}, model.Header{Key: "dlq.occurred_at", Value: []byte(now)})
	if publishErr := h.writer.Publish(ctx, model.Message{Topic: h.dlq, Key: message.Key, Value: message.Value, Headers: headers}); publishErr != nil {
		return "", fmt.Errorf("publish DLQ: %w", publishErr)
	}
	h.logger.ErrorContext(ctx, "command sent to DLQ", "reason", reason, "error", err, "topic", message.Topic, "partition", message.Partition, "offset", message.Offset)
	return "dlq", nil
}

func decode(body []byte) (uuid.UUID, model.CreateTrip, error) {
	var value command
	var input model.CreateTrip
	if err := json.Unmarshal(body, &value); err != nil {
		return uuid.Nil, input, fmt.Errorf("decode command: %w", err)
	}
	if value.CommandID == uuid.Nil || value.IssuedAt.IsZero() {
		return uuid.Nil, input, fmt.Errorf("command_id and issued_at are required")
	}
	if value.Start == nil || value.End == nil || value.Start.Latitude == nil || value.Start.Longitude == nil || value.End.Latitude == nil || value.End.Longitude == nil || value.Price == nil {
		return uuid.Nil, input, fmt.Errorf("coordinates and price are required")
	}
	input = model.CreateTrip{UserID: value.UserID, DriverID: value.DriverID, StartPoint: trip.Coordinates{Latitude: *value.Start.Latitude, Longitude: *value.Start.Longitude}, EndPoint: trip.Coordinates{Latitude: *value.End.Latitude, Longitude: *value.End.Longitude}, Price: *value.Price}
	return value.CommandID, input, input.Validate()
}
