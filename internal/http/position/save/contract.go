//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package save_test
package save

import (
	"context"

	"github.com/provsenya/avito/internal/model"
)

type usecase interface {
	Execute(context.Context, model.Position) (model.Position, error)
}
