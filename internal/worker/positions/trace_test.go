package positions

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/model"
)

func TestWorkerSpanLinks(t *testing.T) {
	p, repo, gateway, _ := fixture(t, 1, 1)
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() {
		if err := provider.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	p.tracer = provider.Tracer("test")
	job := request()
	repo.EXPECT().StaleTrips(gomock.Any(), time.Minute).Return([]model.PositionRequest{job}, nil)
	gateway.EXPECT().RequestPosition(gomock.Any(), job).Return(nil)
	p.check(context.Background())
	p.Start(context.Background())
	shutdown(t, p)
	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans=%d", len(spans))
	}
	check, worker := spans[0], spans[1]
	if worker.Name() != "positions.request" || worker.Parent().IsValid() || worker.SpanContext().TraceID() == check.SpanContext().TraceID() || len(worker.Links()) != 1 || worker.Links()[0].SpanContext.TraceID() != check.SpanContext().TraceID() || worker.Links()[0].SpanContext.SpanID() != check.SpanContext().SpanID() {
		t.Fatal("worker must start a new trace with a link to the scanner")
	}
}

func TestScanMetrics(t *testing.T) {
	p, repo, _, _ := fixture(t, 1, 1)
	reader := metric.NewManualReader()
	provider := metric.NewMeterProvider(metric.WithReader(reader))
	t.Cleanup(func() {
		if err := provider.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
	instruments, err := newInstruments(provider.Meter("test"))
	if err != nil {
		t.Fatal(err)
	}
	p.metrics = instruments
	first, second := request(), request()
	repo.EXPECT().StaleTrips(gomock.Any(), time.Minute).Return([]model.PositionRequest{first, second}, nil).Times(2)
	p.check(context.Background())
	p.check(context.Background())
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, scope := range data.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name != "tripgo.stale_checks" {
				continue
			}
			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatal("wrong metric type")
			}
			for _, point := range sum.DataPoints {
				result, _ := point.Attributes.Value("result")
				counts[result.AsString()] = point.Value
			}
		}
	}
	if counts["queued"] != 1 || counts["duplicate"] != 1 || counts[dropped] != 2 {
		t.Fatalf("checks=%v", counts)
	}
}
