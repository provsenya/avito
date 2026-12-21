package interceptor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/provsenya/avito/internal/grpc/interceptor"
)

func TestInterceptors(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() {
		if err := tp.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	t.Cleanup(func() {
		if err := mp.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	var logs bytes.Buffer
	chain, err := interceptor.New(slog.New(slog.NewJSONHandler(&logs, nil)), mp.Meter("test"), tp.Tracer("test"))
	if err != nil {
		t.Fatal(err)
	}
	handler := grpc.UnaryHandler(func(context.Context, any) (any, error) { panic("secret panic") })
	info := &grpc.UnaryServerInfo{FullMethod: "/tripgo.trip.v1.TripService/GetTrip"}
	for i := len(chain) - 1; i >= 0; i-- {
		next, current := handler, chain[i]
		handler = func(ctx context.Context, r any) (any, error) { return current(ctx, r, info, next) }
	}
	_, err = handler(context.Background(), nil)
	if status.Code(err) != codes.Internal || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error=%v", err)
	}
	var record map[string]any
	if err := json.Unmarshal(logs.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	spans := recorder.Ended()
	if len(spans) != 1 || !spans[0].SpanContext().IsValid() || record["level"] != "ERROR" || record["stack"] == nil {
		t.Fatalf("log=%v spans=%v", record, spans)
	}
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name == "rpc.server.duration" {
				hist, ok := m.Data.(metricdata.Histogram[float64])
				if !ok {
					t.Fatal("wrong metric")
				}
				found = len(hist.DataPoints) == 1 && hist.DataPoints[0].Count == 1
			}
		}
	}
	if !found {
		t.Fatal("RPC metric missing")
	}
}
