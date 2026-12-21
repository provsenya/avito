package kafka

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/model"
)

const commandsTopic = "commands"

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }
func fixture(t *testing.T) (*Consumer, *Mockclient, *Mockhandler) {
	t.Helper()
	ctrl := gomock.NewController(t)
	client := NewMockclient(ctrl)
	handler := NewMockhandler(ctrl)
	return &Consumer{client: client, handler: handler, cfg: config.KafkaConfig{Workers: 2, Timeout: time.Second, ProcessingTimeout: time.Second}, logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), done: make(chan struct{})}, client, handler
}

func fetched(partitions ...kgo.FetchPartition) kgo.Fetches {
	return kgo.Fetches{{Topics: []kgo.FetchTopic{{Topic: commandsTopic, Partitions: partitions}}}}
}

func TestOrderedCommit(t *testing.T) {
	c, client, handler := fixture(t)
	first := &kgo.Record{Topic: commandsTopic, Partition: 0, Offset: 0}
	second := &kgo.Record{Topic: commandsTopic, Partition: 0, Offset: 1}
	gomock.InOrder(handler.EXPECT().Handle(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, m model.Message) error {
		if m.Offset != 0 {
			t.Fatal(m.Offset)
		}
		return nil
	}), client.EXPECT().CommitRecords(gomock.Any(), first).Return(nil), handler.EXPECT().Handle(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, m model.Message) error {
		if m.Offset != 1 {
			t.Fatal(m.Offset)
		}
		return nil
	}), client.EXPECT().CommitRecords(gomock.Any(), second).Return(nil))
	client.EXPECT().SetOffsets(gomock.Any())
	c.process(context.Background(), context.Background(), fetched(kgo.FetchPartition{Partition: 0, Records: []*kgo.Record{first, second}}))
}

func TestNoCommitOnFailure(t *testing.T) {
	for _, commitFails := range []bool{false, true} {
		c, client, handler := fixture(t)
		record := &kgo.Record{Topic: commandsTopic, Partition: 0, Offset: 42}
		failure := errors.New("unavailable")
		if commitFails {
			handler.EXPECT().Handle(gomock.Any(), gomock.Any()).Return(nil)
			client.EXPECT().CommitRecords(gomock.Any(), record).Return(failure)
		} else {
			handler.EXPECT().Handle(gomock.Any(), gomock.Any()).Return(failure)
		}
		client.EXPECT().SetOffsets(gomock.Any()).Do(func(offsets map[string]map[int32]kgo.EpochOffset) {
			if offsets[commandsTopic][0].Offset != 42 {
				t.Fatalf("offsets=%v", offsets)
			}
		})
		c.process(context.Background(), context.Background(), fetched(kgo.FetchPartition{Partition: 0, Records: []*kgo.Record{record, {Topic: commandsTopic, Partition: 0, Offset: 43}}}))
	}
}

func TestIndependentPartitions(t *testing.T) {
	c, client, handler := fixture(t)
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan struct{})
	handler.EXPECT().Handle(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, _ model.Message) error {
		started <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}).Times(2)
	client.EXPECT().CommitRecords(gomock.Any(), gomock.Any()).Return(nil).Times(2)
	client.EXPECT().SetOffsets(gomock.Any())
	go func() {
		c.process(context.Background(), context.Background(), fetched(kgo.FetchPartition{Partition: 0, Records: []*kgo.Record{{Topic: commandsTopic, Partition: 0}}}, kgo.FetchPartition{Partition: 1, Records: []*kgo.Record{{Topic: commandsTopic, Partition: 1}}}))
		close(done)
	}()
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("partitions did not run concurrently")
		}
	}
	close(release)
	<-done
}

func TestShutdown(t *testing.T) {
	c, client, _ := fixture(t)
	entered := make(chan struct{})
	client.EXPECT().PollRecords(gomock.Any(), 2).DoAndReturn(func(ctx context.Context, _ int) kgo.Fetches { close(entered); <-ctx.Done(); return nil })
	client.EXPECT().SetOffsets(gomock.Any())
	client.EXPECT().AllowRebalance().AnyTimes()
	client.EXPECT().LeaveGroupContext(gomock.Any()).Return(nil)
	client.EXPECT().CloseAllowingRebalance()
	c.Start(context.Background())
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestShutdownFinishesCurrentMessage(t *testing.T) {
	c, client, handler := fixture(t)
	entered, release := make(chan struct{}), make(chan struct{})
	record := &kgo.Record{Topic: commandsTopic, Partition: 0, Offset: 7}
	client.EXPECT().PollRecords(gomock.Any(), 2).Return(fetched(kgo.FetchPartition{Partition: 0, Records: []*kgo.Record{record}}))
	handler.EXPECT().Handle(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, _ model.Message) error {
		close(entered)
		<-release
		return ctx.Err()
	})
	client.EXPECT().CommitRecords(gomock.Any(), record).Return(nil)
	client.EXPECT().SetOffsets(gomock.Any())
	client.EXPECT().AllowRebalance().AnyTimes()
	client.EXPECT().LeaveGroupContext(gomock.Any()).Return(nil)
	client.EXPECT().CloseAllowingRebalance()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.Start(ctx)
	<-entered
	cancel()
	close(release)
	shutdown, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := c.Shutdown(shutdown); err != nil {
		t.Fatal(err)
	}
}
