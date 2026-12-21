package container

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/consumer/tripcommands"
	"github.com/provsenya/avito/internal/gateway/push"
	grpcapi "github.com/provsenya/avito/internal/grpc"
	grpcmiddleware "github.com/provsenya/avito/internal/grpc/interceptor"
	addgrpc "github.com/provsenya/avito/internal/grpc/trip/addposition"
	creategrpc "github.com/provsenya/avito/internal/grpc/trip/create"
	finishgrpc "github.com/provsenya/avito/internal/grpc/trip/finish"
	getgrpc "github.com/provsenya/avito/internal/grpc/trip/get"
	listgrpc "github.com/provsenya/avito/internal/grpc/trip/listpositions"
	httpapi "github.com/provsenya/avito/internal/http"
	"github.com/provsenya/avito/internal/http/middleware"
	listhttp "github.com/provsenya/avito/internal/http/position/list"
	savehttp "github.com/provsenya/avito/internal/http/position/save"
	createhttp "github.com/provsenya/avito/internal/http/trip/create"
	finishhttp "github.com/provsenya/avito/internal/http/trip/finish"
	gethttp "github.com/provsenya/avito/internal/http/trip/get"
	"github.com/provsenya/avito/internal/infra/kafka"
	"github.com/provsenya/avito/internal/infra/postgres"
	"github.com/provsenya/avito/internal/infra/postgres/transaction"
	"github.com/provsenya/avito/internal/infra/telemetry"
	outboxrepo "github.com/provsenya/avito/internal/repository/outbox"
	triprepo "github.com/provsenya/avito/internal/repository/trip"
	positionlist "github.com/provsenya/avito/internal/usecase/position/list"
	positionsave "github.com/provsenya/avito/internal/usecase/position/save"
	"github.com/provsenya/avito/internal/usecase/trip/create"
	"github.com/provsenya/avito/internal/usecase/trip/createcommand"
	"github.com/provsenya/avito/internal/usecase/trip/finish"
	"github.com/provsenya/avito/internal/usecase/trip/get"
	"github.com/provsenya/avito/internal/worker/outbox"
	"github.com/provsenya/avito/internal/worker/positions"
)

type Container struct {
	outbox    *outbox.Publisher
	workers   *positions.Pool
	ticker    *positions.Ticker
	push      *push.Gateway
	server    *http.Server
	grpc      *grpc.Server
	grpcAddr  string
	pool      *pgxpool.Pool
	telemetry *telemetry.Telemetry
	writer    *kafka.Writer
	consumer  *kafka.Consumer
	timeout   time.Duration
	logger    *slog.Logger
}

func New(ctx context.Context, cfg config.Config) (_ *Container, err error) {
	t, err := telemetry.New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	c := &Container{telemetry: t, timeout: cfg.ShutdownTimeout, grpcAddr: cfg.GRPCAddr, logger: t.Logger}
	defer func() {
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
			defer cancel()
			err = errors.Join(err, c.closeResources(cleanup))
		}
	}()
	c.pool, err = postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		return nil, err
	}
	meter := t.Metrics.Meter("trip-service")
	c.writer, err = kafka.NewWriter(cfg.Kafka, cfg.Retry, meter)
	if err != nil {
		return nil, err
	}
	tx := transaction.NewTxManager(c.pool, cfg.Database.QueryTimeout)
	queue := outboxrepo.New(c.pool, cfg.Database.QueryTimeout)
	c.outbox, err = outbox.New(queue, tx, c.writer, cfg.Outbox, cfg.Kafka.EventsTopic, cfg.Retry, meter)
	if err != nil {
		return nil, err
	}
	trips := triprepo.NewTripRepository(c.pool, cfg.Database.QueryTimeout)
	history := triprepo.NewStatusHistoryRepository(c.pool, cfg.Database.QueryTimeout)
	create := create.New(trips, history, tx, c.logger, t)
	get := get.New(trips)
	finish := finish.New(trips, history, tx, c.logger, t, queue)
	c.push, err = push.New(cfg.Push, cfg.Retry, meter)
	if err != nil {
		return nil, err
	}
	c.ticker = positions.NewTicker(cfg.Positions.CheckInterval)
	c.workers, err = positions.New(cfg.Positions, cfg.Push.RequestTimeout, trips, c.push, c.ticker, c.logger, meter, t.Traces.Tracer("trip-service"))
	if err != nil {
		return nil, err
	}
	save := positionsave.New(trips, tx, c.workers, positions.Clock{}, t)
	list := positionlist.New(trips)
	router := httpapi.New(createhttp.New(create), gethttp.New(get), finishhttp.New(finish), savehttp.New(save), listhttp.New(list), c.pool, cfg.Database.QueryTimeout)
	middleware, err := middleware.New(c.logger, meter)
	if err != nil {
		return nil, err
	}
	c.server = newHTTPServer(cfg, middleware.Wrap(router))
	interceptors, err := grpcmiddleware.New(c.logger, meter, t.Traces.Tracer("trip-service"))
	if err != nil {
		return nil, err
	}
	c.grpc = grpcapi.New(&grpcapi.Handler{Create: creategrpc.New(create), Get: getgrpc.New(get), Finish: finishgrpc.New(finish), Add: addgrpc.New(save), List: listgrpc.New(list)}, interceptors...)
	command := createcommand.New(trips, create, tx, c.logger, t)
	handler, err := tripcommands.New(command, c.writer, cfg.Kafka.DLQTopic, c.logger, meter)
	if err != nil {
		return nil, err
	}
	c.consumer, err = kafka.NewConsumer(cfg.Kafka, handler, c.logger, meter)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Container) closeResources(ctx context.Context) error {
	if c.ticker != nil {
		c.ticker.Stop()
	}
	if c.consumer != nil {
		_ = c.consumer.Close(ctx)
	}
	if c.writer != nil {
		c.writer.Close()
	}
	var err error
	if c.push != nil {
		err = c.push.Close()
	}
	if c.pool != nil {
		c.pool.Close()
	}
	return errors.Join(err, c.telemetry.Shutdown(ctx))
}
