package domainerror

import (
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/provsenya/avito/internal/domain/trip"
)

type mappedError struct {
	cause error
	rpc   *status.Status
}

func (e *mappedError) Error() string              { return e.rpc.Err().Error() }
func (e *mappedError) Unwrap() error              { return e.cause }
func (e *mappedError) GRPCStatus() *status.Status { return e.rpc }
func mapped(err error, code codes.Code, message string) error {
	return &mappedError{cause: err, rpc: status.New(code, message)}
}

func Map(err error) error {
	if err == nil {
		return nil
	}
	var validation *trip.ValidationError
	switch {
	case errors.As(err, &validation):
		return mapped(err, codes.InvalidArgument, validation.Error())
	case errors.Is(err, trip.ErrNotFound):
		return mapped(err, codes.NotFound, "Trip was not found")
	case errors.Is(err, trip.ErrCompleted):
		return mapped(err, codes.FailedPrecondition, "Trip already completed")
	case errors.Is(err, trip.ErrDriverBusy):
		return mapped(err, codes.AlreadyExists, "Driver already has an active trip")
	default:
		return mapped(err, codes.Internal, "Internal server error")
	}
}
