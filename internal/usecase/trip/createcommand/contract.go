//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package createcommand_test
package createcommand

import (
	"context"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/model"
)

type inbox interface {
	ReserveCommand(context.Context, uuid.UUID, uuid.UUID) (bool, error)
}
type creator interface {
	Save(context.Context, uuid.UUID, model.CreateTrip) (model.Trip, error)
}
type txManager interface {
	Do(context.Context, func(context.Context) error) error
}
type events interface{ Record(context.Context, string) }
