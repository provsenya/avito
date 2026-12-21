package kafka

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/metric"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/model"
)

type Consumer struct {
	admin              *kadm.Client
	client             client
	cfg                config.KafkaConfig
	handler            handler
	logger             *slog.Logger
	lag                metric.Int64Gauge
	stopPoll, stopWork context.CancelFunc
	done               chan struct{}
}

func NewConsumer(cfg config.KafkaConfig, handler handler, logger *slog.Logger, meter metric.Meter) (*Consumer, error) {
	lag, err := meter.Int64Gauge("tripgo.consumer.lag")
	if err != nil {
		return nil, err
	}
	client, err := kgo.NewClient(kgo.SeedBrokers(cfg.Brokers...), kgo.ConsumerGroup(cfg.Group), kgo.ConsumeTopics(cfg.CommandsTopic), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.FetchMaxWait(time.Second))
	if err != nil {
		return nil, fmt.Errorf("create Kafka consumer: %w", err)
	}
	return &Consumer{admin: kadm.NewClient(client), client: client, cfg: cfg, handler: handler, logger: logger, lag: lag, done: make(chan struct{})}, nil
}

func (c *Consumer) Start(ctx context.Context) {
	pollCtx, stopPoll := context.WithCancel(ctx)
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	c.stopPoll, c.stopWork = stopPoll, stopWork
	c.logger.InfoContext(ctx, "Kafka consumer started", "group", c.cfg.Group)
	go c.run(pollCtx, workCtx)
}

func (c *Consumer) run(pollCtx, workCtx context.Context) {
	var lag sync.WaitGroup
	lag.Go(func() { c.monitorLag(pollCtx) })
	defer func() {
		c.stopPoll()
		lag.Wait()
		c.client.AllowRebalance()
		cleanup, cancel := context.WithTimeout(workCtx, c.cfg.Timeout)
		defer cancel()
		_ = c.Close(cleanup)
		c.stopWork()
		c.logger.InfoContext(workCtx, "Kafka consumer stopped")
		close(c.done)
	}()
	for pollCtx.Err() == nil {
		fetched := c.client.PollRecords(pollCtx, c.cfg.Workers)
		for _, err := range fetched.Errors() {
			if pollCtx.Err() == nil {
				c.logger.WarnContext(pollCtx, "Kafka fetch failed", "error", err.Err)
			}
		}
		c.process(pollCtx, workCtx, fetched)
		c.client.AllowRebalance()
	}
}

func (c *Consumer) process(pollCtx, workCtx context.Context, fetches kgo.Fetches) {
	var workers sync.WaitGroup
	slots := make(chan struct{}, c.cfg.Workers)
	type retry struct {
		topic     string
		partition int32
		offset    kgo.EpochOffset
	}
	failed := make(chan retry, len(fetches.Records()))
	fetches.EachPartition(func(partition kgo.FetchTopicPartition) {
		select {
		case slots <- struct{}{}:
		case <-pollCtx.Done():
			return
		}
		workers.Go(func() {
			defer func() { <-slots }()
			for _, record := range partition.Records {
				if pollCtx.Err() != nil {
					return
				}
				if err := c.handle(workCtx, record); err != nil {
					c.logger.ErrorContext(workCtx, "Kafka record not committed", "error", err, "topic", record.Topic, "partition", record.Partition, "offset", record.Offset)
					failed <- retry{record.Topic, record.Partition, kgo.EpochOffset{Epoch: record.LeaderEpoch, Offset: record.Offset}}
					return
				}
			}
		})
	})
	workers.Wait()
	close(failed)
	offsets := make(map[string]map[int32]kgo.EpochOffset)
	for record := range failed {
		if offsets[record.topic] == nil {
			offsets[record.topic] = make(map[int32]kgo.EpochOffset)
		}
		offsets[record.topic][record.partition] = record.offset
	}
	c.client.SetOffsets(offsets)
}

func (c *Consumer) handle(ctx context.Context, record *kgo.Record) error {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.ProcessingTimeout)
	defer cancel()
	message := model.Message{Topic: record.Topic, Partition: record.Partition, Offset: record.Offset, Key: record.Key, Value: record.Value}
	for _, header := range record.Headers {
		message.Headers = append(message.Headers, model.Header{Key: header.Key, Value: header.Value})
	}
	if err := c.handler.Handle(ctx, message); err != nil {
		return err
	}
	commitCtx, cancelCommit := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancelCommit()
	if err := c.client.CommitRecords(commitCtx, record); err != nil {
		return fmt.Errorf("commit Kafka offset: %w", err)
	}
	return nil
}

func (c *Consumer) Shutdown(ctx context.Context) error {
	c.stopPoll()
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		c.stopWork()
		<-c.done
		return fmt.Errorf("stop Kafka consumer: %w", ctx.Err())
	}
}

func (c *Consumer) Close(ctx context.Context) error {
	c.client.AllowRebalance()
	err := c.client.LeaveGroupContext(ctx)
	c.client.CloseAllowingRebalance()
	return err
}
