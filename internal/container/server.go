package container

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"google.golang.org/grpc"

	"github.com/provsenya/avito/internal/config"
)

func newHTTPServer(cfg config.Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadTimeout:       cfg.ReadTimeout,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}
}

func (c *Container) Run(ctx context.Context) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", c.grpcAddr)
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.timeout)
		defer cancel()
		return errors.Join(fmt.Errorf("listen gRPC: %w", err), c.closeResources(cleanup))
	}
	c.workers.Start(context.WithoutCancel(ctx))
	c.consumer.Start(context.WithoutCancel(ctx))
	outboxCtx, stopOutbox := context.WithCancel(context.WithoutCancel(ctx))
	outboxDone := make(chan struct{})
	go func() { defer close(outboxDone); c.outbox.Run(outboxCtx, c.logger) }()
	serverErrors := make(chan error, 2)
	go func() { serverErrors <- c.server.ListenAndServe() }()
	go func() { serverErrors <- c.grpc.Serve(listener) }()
	c.logger.InfoContext(ctx, "servers started", "http_addr", c.server.Addr, "grpc_addr", c.grpcAddr)
	var serveErr error
	select {
	case serveErr = <-serverErrors:
	case <-ctx.Done():
		c.logger.Info("shutdown requested")
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.timeout)
	defer cancel()
	transports := make(chan error, 1)
	go func() {
		err := c.server.Shutdown(shutdownCtx)
		if err != nil {
			err = errors.Join(err, c.server.Close())
		}
		transports <- err
	}()
	grpcDone := make(chan struct{})
	go func() { c.grpc.GracefulStop(); close(grpcDone) }()
	select {
	case <-grpcDone:
	case <-shutdownCtx.Done():
		c.grpc.Stop()
		<-grpcDone
	}
	err = <-transports
	stopOutbox()
	<-outboxDone
	err = errors.Join(err, c.consumer.Shutdown(shutdownCtx), c.workers.Shutdown(shutdownCtx))
	cleanup := make(chan error, 1)
	go func() { cleanup <- c.closeResources(shutdownCtx) }()
	select {
	case cleanupErr := <-cleanup:
		err = errors.Join(err, cleanupErr)
	case <-shutdownCtx.Done():
		err = errors.Join(err, shutdownCtx.Err())
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) && !errors.Is(serveErr, grpc.ErrServerStopped) {
		err = errors.Join(err, serveErr)
	}
	c.logger.Info("servers stopped", "error", err)
	return err
}
