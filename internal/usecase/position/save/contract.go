//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package save_test
package save

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/model"
)

type tripRepository interface {
	GetForUpdate(context.Context, uuid.UUID) (model.Trip, error)
	SavePosition(context.Context, model.Position) (model.Position, error)
	UpdateLastPosition(context.Context, uuid.UUID, time.Time) error
}
type txManager interface {
	Do(context.Context, func(context.Context) error) error
}
type (
	queue  interface{ Cancel(uuid.UUID) }
	clock  interface{ Now() time.Time }
	events interface{ Record(context.Context, string) }
)
