//go:generate go tool mockgen -source contract.go -destination mocks_test.go -package kafka
package kafka

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/provsenya/avito/internal/model"
)

type handler interface {
	Handle(context.Context, model.Message) error
}

type client interface {
	PollRecords(context.Context, int) kgo.Fetches
	CommitRecords(context.Context, ...*kgo.Record) error
	AllowRebalance()
	SetOffsets(map[string]map[int32]kgo.EpochOffset)
	LeaveGroupContext(context.Context) error
	CloseAllowingRebalance()
}
