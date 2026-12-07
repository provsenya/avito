//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package tripevents_test
package tripevents

import (
	"context"

	"github.com/provsenya/avito/internal/model"
)

type writer interface {
	Publish(context.Context, model.Message) error
}
