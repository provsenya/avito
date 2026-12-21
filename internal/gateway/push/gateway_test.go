package push_test

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"
	"go.uber.org/goleak"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/provsenya/avito/internal/config"
	"github.com/provsenya/avito/internal/gateway/push"
	pb "github.com/provsenya/avito/internal/generated/push/v1"
	"github.com/provsenya/avito/internal/infra/resilience"
	"github.com/provsenya/avito/internal/model"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

type stub struct {
	pb.UnimplementedPushServiceServer
	send func(context.Context, *pb.SendPushRequest) (*pb.SendPushResponse, error)
}

func (s *stub) SendPush(ctx context.Context, r *pb.SendPushRequest) (*pb.SendPushResponse, error) {
	return s.send(ctx, r)
}

func fixture(t *testing.T, send func(context.Context, *pb.SendPushRequest) (*pb.SendPushResponse, error)) *push.Gateway {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	pb.RegisterPushServiceServer(server, &stub{send: send})
	done := make(chan struct{})
	go func() { _ = server.Serve(listener); close(done) }()
	t.Cleanup(func() { server.Stop(); <-done })
	gateway, err := push.New(config.PushConfig{Address: listener.Addr().String(), RequestTimeout: time.Second, RPS: 10, Burst: 4}, resilience.Policy{Attempts: 3, Initial: time.Nanosecond, Max: time.Nanosecond, Multiplier: 2}, noop.NewMeterProvider().Meter("test"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := gateway.Close(); err != nil {
			t.Error(err)
		}
	})
	return gateway
}

func TestRequest(t *testing.T) {
	for _, code := range []codes.Code{codes.OK, codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted} {
		t.Run(code.String(), func(t *testing.T) {
			value := model.PositionRequest{TripID: uuid.New(), DriverID: uuid.New()}
			gateway := fixture(t, func(_ context.Context, r *pb.SendPushRequest) (*pb.SendPushResponse, error) {
				if r.RecipientId != value.DriverID.String() || r.Data["trip_id"] != value.TripID.String() || r.Kind != pb.PushKind_PUSH_KIND_REQUEST_POSITION || r.RequestId == "" {
					t.Errorf("request=%v", r)
				}
				return &pb.SendPushResponse{}, status.Error(code, "failure")
			})
			err := gateway.RequestPosition(context.Background(), value)
			if status.Code(err) != code {
				t.Fatalf("code=%v err=%v", code, err)
			}
		})
	}
}

func TestTimeout(t *testing.T) {
	gateway := fixture(t, func(ctx context.Context, _ *pb.SendPushRequest) (*pb.SendPushResponse, error) {
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := gateway.RequestPosition(ctx, model.PositionRequest{}); status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("error=%v", err)
	}
}

func TestRetryReusesRequest(t *testing.T) {
	var ids []string
	var mu sync.Mutex
	gateway := fixture(t, func(_ context.Context, r *pb.SendPushRequest) (*pb.SendPushResponse, error) {
		mu.Lock()
		defer mu.Unlock()
		ids = append(ids, r.RequestId)
		if len(ids) == 1 {
			return nil, status.Error(codes.Unavailable, "temporary")
		}
		return &pb.SendPushResponse{}, nil
	})
	if err := gateway.RequestPosition(t.Context(), model.PositionRequest{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ids) != 2 || ids[0] == "" || ids[0] != ids[1] {
		t.Fatal(ids)
	}
}
