package push

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/provsenya/avito/internal/config"
	pb "github.com/provsenya/avito/internal/generated/push/v1"
	"github.com/provsenya/avito/internal/infra/resilience"
	"github.com/provsenya/avito/internal/model"
)

type Gateway struct {
	retry     resilience.Retry
	bucket    *resilience.Bucket
	decisions metric.Int64Counter
	conn      *grpc.ClientConn
	client    pb.PushServiceClient
	timeout   time.Duration
}

func New(cfg config.PushConfig, policy resilience.Policy, meter metric.Meter) (*Gateway, error) {
	retry, err := resilience.NewRetry(policy, meter)
	if err != nil {
		return nil, err
	}
	decisions, err := meter.Int64Counter("tripgo.ratelimit.decisions")
	if err != nil {
		return nil, err
	}
	duration, err := meter.Float64Histogram("rpc.client.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	interceptor := func(ctx context.Context, method string, request, response any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, options ...grpc.CallOption) error {
		start := time.Now()
		err := invoke(ctx, method, request, response, cc, options...)
		code := status.Code(err)
		duration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attribute.String("rpc.method", method), attribute.Int("rpc.grpc.status_code", int(code))))

		return err
	}
	conn, err := grpc.NewClient(cfg.Address, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithStatsHandler(otelgrpc.NewClientHandler()), grpc.WithUnaryInterceptor(interceptor), grpc.WithDisableRetry())
	if err != nil {
		return nil, fmt.Errorf("create push connection: %w", err)
	}
	return &Gateway{conn: conn, client: pb.NewPushServiceClient(conn), timeout: cfg.RequestTimeout, retry: retry, bucket: resilience.NewBucket(cfg.RPS, cfg.Burst), decisions: decisions}, nil
}

func (g *Gateway) RequestPosition(ctx context.Context, value model.PositionRequest) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	req := &pb.SendPushRequest{RequestId: uuid.NewString(), RecipientId: value.DriverID.String(), Kind: pb.PushKind_PUSH_KIND_REQUEST_POSITION, Data: map[string]string{"trip_id": value.TripID.String()}}
	err := g.retry.Do(ctx, "push", func() (resilience.Decision, error) {
		allowed := g.bucket.Allow()
		result := "allowed"
		if !allowed {
			result = "throttled"
		}
		g.decisions.Add(ctx, 1, metric.WithAttributes(attribute.String("operation", "push"), attribute.String("result", result)))
		if !allowed {
			return resilience.Decision{}, status.Error(codes.ResourceExhausted, "local push rate limit")
		}
		var header, trailer metadata.MD
		_, err := g.client.SendPush(ctx, req, grpc.Header(&header), grpc.Trailer(&trailer))
		return decision(err, metadata.Join(header, trailer)), err
	})
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	if err != nil {
		return fmt.Errorf("request position: %w", err)
	}
	return nil
}
func (g *Gateway) Close() error { return g.conn.Close() }

func decision(err error, md metadata.MD) resilience.Decision {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Internal:
		return resilience.Decision{Retry: true}
	case codes.ResourceExhausted:
		for _, value := range md.Get("retry-after") {
			if seconds, e := strconv.ParseUint(value, 10, 32); e == nil {
				return resilience.Decision{Retry: true, Explicit: true, After: time.Duration(seconds) * time.Second}
			}
			if at, e := http.ParseTime(value); e == nil {
				return resilience.Decision{Retry: true, Explicit: true, After: max(0, time.Until(at))}
			}
		}
		for _, detail := range status.Convert(err).Details() {
			if info, ok := detail.(*errdetails.RetryInfo); ok {
				return resilience.Decision{Retry: true, Explicit: true, After: info.GetRetryDelay().AsDuration()}
			}
		}
		return resilience.Decision{Retry: true}
	default:
		return resilience.Decision{}
	}
}
