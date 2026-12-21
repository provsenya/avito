//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package list_test
package list

import (
	"context"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/model"
)

type tripRepository interface {
	GetByID(context.Context, uuid.UUID) (model.Trip, error)
	ListPositions(context.Context, uuid.UUID) ([]model.Position, error)
}
