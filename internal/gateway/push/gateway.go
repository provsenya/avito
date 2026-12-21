package push

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pb "github.com/provsenya/avito/internal/generated/push/v1"
	"github.com/provsenya/avito/internal/model"
)

type Gateway struct {
	conn    *grpc.ClientConn
	client  pb.PushServiceClient
	timeout time.Duration
}

func New(address string, timeout time.Duration, meter metric.Meter) (*Gateway, error) {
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
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithStatsHandler(otelgrpc.NewClientHandler()), grpc.WithUnaryInterceptor(interceptor), grpc.WithDisableRetry())
	if err != nil {
		return nil, fmt.Errorf("create push connection: %w", err)
	}
	return &Gateway{conn: conn, client: pb.NewPushServiceClient(conn), timeout: timeout}, nil
}

func (g *Gateway) RequestPosition(ctx context.Context, value model.PositionRequest) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	_, err := g.client.SendPush(ctx, &pb.SendPushRequest{RequestId: uuid.NewString(), RecipientId: value.DriverID.String(), Kind: pb.PushKind_PUSH_KIND_REQUEST_POSITION, Data: map[string]string{"trip_id": value.TripID.String()}})
	if err != nil {
		return fmt.Errorf("request position: %w", err)
	}
	return nil
}
func (g *Gateway) Close() error { return g.conn.Close() }
