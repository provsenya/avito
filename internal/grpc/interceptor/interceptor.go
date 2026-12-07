package interceptor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type requestState struct {
	err   error
	stack string
}
type stateKey struct{}

func New(logger *slog.Logger, meter metric.Meter, tracer trace.Tracer) ([]grpc.UnaryServerInterceptor, error) {
	duration, err := meter.Float64Histogram("rpc.server.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	tracing := func(ctx context.Context, r any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		carrier := propagation.MapCarrier{}
		for k, v := range md {
			if len(v) > 0 {
				carrier[k] = v[0]
			}
		}
		ctx = otel.GetTextMapPropagator().Extract(ctx, carrier)
		ctx, span := tracer.Start(ctx, info.FullMethod, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		parts := strings.Split(strings.TrimPrefix(info.FullMethod, "/"), "/")
		span.SetAttributes(attribute.String("rpc.system", "grpc"), attribute.String("rpc.method", info.FullMethod))
		if len(parts) == 2 {
			span.SetAttributes(attribute.String("rpc.service", parts[0]))
		}
		response, err := next(ctx, r)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(otelcodes.Error, "RPC failed")
			span.SetAttributes(attribute.String("error.type", status.Code(err).String()))
		}
		return response, err
	}
	logging := func(ctx context.Context, r any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		state := &requestState{}
		ctx = context.WithValue(ctx, stateKey{}, state)
		start := time.Now()
		response, err := next(ctx, r)
		level := slog.LevelInfo
		if status.Code(err) == codes.Internal {
			level = slog.LevelError
		}
		attrs := []any{"method", info.FullMethod, "grpc_code", status.Code(err).String(), "duration_ms", time.Since(start).Milliseconds()}
		if status.Code(err) == codes.Internal && state.err == nil {
			cause := errors.Unwrap(err)
			if cause == nil {
				cause = err
			}
			attrs = append(attrs, "error", cause)
		}
		if state.err != nil {
			attrs = append(attrs, "error", state.err, "stack", state.stack)
		}
		logger.Log(ctx, level, "RPC handled", attrs...)
		return response, err
	}
	metrics := func(ctx context.Context, r any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		start := time.Now()
		response, err := next(ctx, r)
		duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attribute.String("rpc.method", info.FullMethod), attribute.Int("rpc.grpc.status_code", int(status.Code(err)))))
		return response, err
	}
	recoverer := func(ctx context.Context, r any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (response any, err error) {
		defer func() {
			if value := recover(); value != nil {
				state, _ := ctx.Value(stateKey{}).(*requestState)
				if state != nil {
					state.err = fmt.Errorf("panic: %v", value)
					state.stack = string(debug.Stack())
				} else {
					logger.ErrorContext(ctx, "RPC panic", "panic", value, "stack", string(debug.Stack()))
				}
				err = status.Error(codes.Internal, "Internal server error")
			}
		}()
		return next(ctx, r)
	}
	return []grpc.UnaryServerInterceptor{tracing, logging, metrics, recoverer}, nil
}
