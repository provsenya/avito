//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package positions
package positions

import (
	"context"
	"time"

	"github.com/provsenya/avito/internal/model"
)

type repository interface {
	StaleTrips(context.Context, time.Duration) ([]model.PositionRequest, error)
}
type gateway interface {
	RequestPosition(context.Context, model.PositionRequest) error
}
type ticker interface {
	Ticks() <-chan time.Time
	Stop()
}
