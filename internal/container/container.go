package container

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/gateway/push"
	httpapi "github.com/provsenya/avito/internal/http"
	"github.com/provsenya/avito/internal/http/middleware"
	listhttp "github.com/provsenya/avito/internal/http/position/list"
	savehttp "github.com/provsenya/avito/internal/http/position/save"
	createhttp "github.com/provsenya/avito/internal/http/trip/create"
	finishhttp "github.com/provsenya/avito/internal/http/trip/finish"
	gethttp "github.com/provsenya/avito/internal/http/trip/get"
	"github.com/provsenya/avito/internal/infra/postgres"
	"github.com/provsenya/avito/internal/infra/postgres/transaction"
	"github.com/provsenya/avito/internal/infra/telemetry"
	triprepo "github.com/provsenya/avito/internal/repository/trip"
	positionlist "github.com/provsenya/avito/internal/usecase/position/list"
	positionsave "github.com/provsenya/avito/internal/usecase/position/save"
	"github.com/provsenya/avito/internal/usecase/trip/create"
	"github.com/provsenya/avito/internal/usecase/trip/finish"
	"github.com/provsenya/avito/internal/usecase/trip/get"
	"github.com/provsenya/avito/internal/worker/positions"
)

type Container struct {
	workers   *positions.Pool
	push      *push.Gateway
	server    *http.Server
	pool      *pgxpool.Pool
	telemetry *telemetry.Telemetry
	timeout   time.Duration
	logger    *slog.Logger
}

func New(ctx context.Context, cfg config.Config) (*Container, error) {
	telemetry, err := telemetry.New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	pool, err := postgres.NewPool(ctx, cfg.Database)
	if err != nil {
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(err, telemetry.Shutdown(shutdownCtx))
	}
	tx := transaction.NewTxManager(pool, cfg.Database.QueryTimeout)
	trips := triprepo.NewTripRepository(pool, cfg.Database.QueryTimeout)
	history := triprepo.NewStatusHistoryRepository(pool, cfg.Database.QueryTimeout)
	c := create.New(trips, history, tx, telemetry.Logger, telemetry)
	g := get.New(trips)
	f := finish.New(trips, history, tx, telemetry.Logger, telemetry)
	gateway := push.New(cfg.Push.URL, cfg.Push.RequestTimeout)
	ticker := positions.NewTicker(cfg.Positions.CheckInterval)
	workers, err := positions.New(cfg.Positions, cfg.Push.RequestTimeout, trips, gateway, ticker, telemetry.Logger, telemetry.Metrics.Meter("trip-service"), telemetry.Traces.Tracer("trip-service"))
	if err != nil {
		ticker.Stop()
		gateway.Close()
		pool.Close()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(err, telemetry.Shutdown(shutdownCtx))
	}
	save := positionsave.New(trips, tx, workers, positions.Clock{}, telemetry)
	list := positionlist.New(trips)
	router := httpapi.New(createhttp.New(c), gethttp.New(g), finishhttp.New(f), savehttp.New(save), listhttp.New(list), pool, cfg.Database.QueryTimeout)

	middleware, err := middleware.New(telemetry.Logger, telemetry.Metrics.Meter("trip-service"))
	if err != nil {
		ticker.Stop()
		gateway.Close()
		pool.Close()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		return nil, errors.Join(err, telemetry.Shutdown(shutdownCtx))
	}
	return &Container{workers: workers, push: gateway, server: newHTTPServer(cfg, middleware.Wrap(router)), pool: pool, telemetry: telemetry, timeout: cfg.ShutdownTimeout, logger: telemetry.Logger}, nil
}

func (c *Container) Run(ctx context.Context) error {
	c.workers.Start(context.WithoutCancel(ctx))
	return c.serve(ctx)
}
