//go:build integration

package tripcommands_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/consumer/tripcommands"
	"github.com/provsenya/avito/internal/infra/kafka"
	"github.com/provsenya/avito/internal/infra/postgres/transaction"
	"github.com/provsenya/avito/internal/infra/resilience"
	"github.com/provsenya/avito/internal/model"
	triprepo "github.com/provsenya/avito/internal/repository/trip"
	"github.com/provsenya/avito/internal/testutil/database"
	"github.com/provsenya/avito/internal/usecase/trip/create"
	"github.com/provsenya/avito/internal/usecase/trip/createcommand"
)

type events struct{}

func (events) Record(context.Context, string) {}

type observed struct {
	handler *tripcommands.Handler
	done    chan struct{}
}

func (o *observed) Handle(ctx context.Context, m model.Message) error {
	err := o.handler.Handle(ctx, m)
	if err == nil {
		o.done <- struct{}{}
	}
	return err
}

func TestKafkaCommandIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := database.New(t)
	meter := noop.NewMeterProvider().Meter("test")
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg := config.KafkaConfig{Brokers: strings.Split(os.Getenv("BROKER_BROKERS"), ","), CommandsTopic: "test.commands." + suffix, DLQTopic: "test.dlq." + suffix, Group: "test-group-" + suffix, Workers: 2, Timeout: 3 * time.Second, ProcessingTimeout: 10 * time.Second}
	adminClient, err := kgo.NewClient(kgo.SeedBrokers(cfg.Brokers...))
	if err != nil {
		t.Fatal(err)
	}
	defer adminClient.Close()
	admin := kadm.NewClient(adminClient)
	created, err := admin.CreateTopics(ctx, 2, 1, nil, cfg.CommandsTopic, cfg.DLQTopic)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range created {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		groups, err := admin.DeleteGroups(cleanup, cfg.Group)
		if err != nil {
			t.Error(err)
		}
		for _, group := range groups {
			if group.Err != nil {
				t.Error(group.Err)
			}
		}
		_, err = admin.DeleteTopics(cleanup, cfg.CommandsTopic, cfg.DLQTopic)
		if err != nil {
			t.Error(err)
		}
	}()
	writer, err := kafka.NewWriter(cfg, resilience.Policy{Attempts: 1}, meter)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	tx := transaction.NewTxManager(pool, 3*time.Second)
	repo := triprepo.NewTripRepository(pool, 3*time.Second)
	history := triprepo.NewStatusHistoryRepository(pool, 3*time.Second)
	creator := create.New(repo, history, tx, logger, events{})
	command := createcommand.New(repo, creator, tx, logger, events{})
	handler, err := tripcommands.New(command, writer, cfg.DLQTopic, logger, meter)
	if err != nil {
		t.Fatal(err)
	}
	seen := &observed{handler: handler, done: make(chan struct{}, 8)}
	consumer, err := kafka.NewConsumer(cfg, seen, logger, meter)
	if err != nil {
		t.Fatal(err)
	}
	consumer.Start(context.Background())
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := consumer.Shutdown(cleanup); err != nil {
			t.Error(err)
		}
	}()
	id, driver := uuid.New(), uuid.New()
	payload := body(t, id, driver)
	for _, value := range [][]byte{payload, payload, []byte("invalid json")} {
		if err := writer.Publish(ctx, model.Message{Topic: cfg.CommandsTopic, Key: []byte(driver.String()), Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	nextDriver := uuid.New()
	if err := writer.Publish(ctx, model.Message{Topic: cfg.CommandsTopic, Key: []byte(driver.String()), Value: body(t, uuid.New(), driver)}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Publish(ctx, model.Message{Topic: cfg.CommandsTopic, Key: []byte(nextDriver.String()), Value: body(t, uuid.New(), nextDriver)}); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		select {
		case <-seen.done:
		case <-ctx.Done():
			t.Fatal("consumer did not finish", ctx.Err())
		}
	}
	var trips, commands int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips").Scan(&trips); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM processed_commands").Scan(&commands); err != nil {
		t.Fatal(err)
	}
	if trips != 2 || commands != 2 {
		t.Fatalf("trips=%d commands=%d", trips, commands)
	}
	reader, err := kgo.NewClient(kgo.SeedBrokers(cfg.Brokers...), kgo.ConsumeTopics(cfg.DLQTopic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	dlq := reader.PollRecords(ctx, 2).Records()
	if len(dlq) == 0 {
		t.Fatal("DLQ is empty")
	}
	headers := map[string]string{}
	for _, h := range dlq[0].Headers {
		headers[h.Key] = string(h.Value)
	}
	if headers["dlq.reason"] == "" || headers["dlq.original_offset"] == "" {
		t.Fatal(headers)
	}
	assertConcurrentInbox(t, ctx, pool, command)
}

func assertConcurrentInbox(t *testing.T, ctx context.Context, pool *pgxpool.Pool, command *createcommand.Usecase) {
	t.Helper()
	commandID := uuid.New()
	input := model.CreateTrip{UserID: uuid.New(), DriverID: uuid.New()}
	results := make(chan bool, 2)
	failures := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			duplicate, err := command.Execute(ctx, commandID, input)
			results <- duplicate
			failures <- err
		})
	}
	wg.Wait()
	close(results)
	close(failures)
	duplicateCount := 0
	for duplicate := range results {
		if duplicate {
			duplicateCount++
		}
	}
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	if duplicateCount != 1 {
		t.Fatalf("duplicates=%d", duplicateCount)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips WHERE driver_id=$1", input.DriverID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d error=%v", count, err)
	}
}
