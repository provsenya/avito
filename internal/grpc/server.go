package grpcapi

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	pb "github.com/provsenya/avito/internal/generated/trip/v1"
	"github.com/provsenya/avito/internal/grpc/trip/addposition"
	"github.com/provsenya/avito/internal/grpc/trip/create"
	"github.com/provsenya/avito/internal/grpc/trip/finish"
	"github.com/provsenya/avito/internal/grpc/trip/get"
	"github.com/provsenya/avito/internal/grpc/trip/listpositions"
)

type Handler struct {
	pb.UnimplementedTripServiceServer
	Create *create.Handler
	Get    *get.Handler
	Finish *finish.Handler
	Add    *addposition.Handler
	List   *listpositions.Handler
}

func (h *Handler) CreateTrip(ctx context.Context, r *pb.CreateTripRequest) (*pb.Trip, error) {
	return h.Create.CreateTrip(ctx, r)
}

func (h *Handler) GetTrip(ctx context.Context, r *pb.GetTripRequest) (*pb.Trip, error) {
	return h.Get.GetTrip(ctx, r)
}

func (h *Handler) FinishTrip(ctx context.Context, r *pb.FinishTripRequest) (*pb.Trip, error) {
	return h.Finish.FinishTrip(ctx, r)
}

func (h *Handler) AddPosition(ctx context.Context, r *pb.AddPositionRequest) (*pb.Position, error) {
	return h.Add.AddPosition(ctx, r)
}

func (h *Handler) ListPositions(ctx context.Context, r *pb.ListPositionsRequest) (*pb.ListPositionsResponse, error) {
	return h.List.ListPositions(ctx, r)
}

func New(handler *Handler, interceptors ...grpc.UnaryServerInterceptor) *grpc.Server {
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(interceptors...))
	pb.RegisterTripServiceServer(server, handler)
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthServer.SetServingStatus("tripgo.trip.v1.TripService", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)
	reflection.Register(server)
	return server
}
