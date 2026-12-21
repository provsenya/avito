package kafka

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/infra/resilience"
	"github.com/provsenya/avito/internal/model"
)

type Writer struct {
	retry    resilience.Retry
	client   *kgo.Client
	timeout  time.Duration
	duration metric.Float64Histogram
}

func NewWriter(cfg config.KafkaConfig, policy resilience.Policy, meter metric.Meter) (*Writer, error) {
	retry, err := resilience.NewRetry(policy, meter)
	if err != nil {
		return nil, err
	}
	duration, err := meter.Float64Histogram("messaging.publish.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	client, err := kgo.NewClient(kgo.SeedBrokers(cfg.Brokers...), kgo.RequiredAcks(kgo.AllISRAcks()), kgo.DisableIdempotentWrite(), kgo.DialTimeout(cfg.Timeout), kgo.ProduceRequestTimeout(cfg.Timeout), kgo.RequestTimeoutOverhead(cfg.Timeout/10), kgo.RecordRetries(0), kgo.RecordDeliveryTimeout(cfg.Timeout))
	if err != nil {
		return nil, fmt.Errorf("create Kafka writer: %w", err)
	}
	return &Writer{retry: retry, client: client, timeout: cfg.Timeout, duration: duration}, nil
}

func (w *Writer) Publish(ctx context.Context, message model.Message) error {
	ctx, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	start := time.Now()
	record := &kgo.Record{Topic: message.Topic, Key: message.Key, Value: message.Value}
	for _, header := range message.Headers {
		record.Headers = append(record.Headers, kgo.RecordHeader{Key: header.Key, Value: header.Value})
	}
	err := w.retry.Do(ctx, "kafka", func() (resilience.Decision, error) {
		attempt := *record
		err := w.client.ProduceSync(ctx, &attempt).FirstErr()
		var network net.Error
		retry := kerr.IsRetriable(err) || errors.Is(err, kgo.ErrRecordTimeout) || errors.Is(err, kgo.ErrRecordRetries) || (errors.As(err, &network) && network.Timeout())
		return resilience.Decision{Retry: retry}, err
	})
	w.duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attribute.String("messaging.destination.name", message.Topic)))
	if err != nil {
		return fmt.Errorf("publish Kafka record: %w", err)
	}
	return nil
}
func (w *Writer) Close() { w.client.Close() }
