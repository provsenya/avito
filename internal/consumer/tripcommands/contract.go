//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package tripcommands_test
package tripcommands

import (
	"context"

	"github.com/google/uuid"

	"github.com/provsenya/avito/internal/model"
)

type creator interface {
	Execute(context.Context, uuid.UUID, model.CreateTrip) (bool, error)
}
type writer interface {
	Publish(context.Context, model.Message) error
}
