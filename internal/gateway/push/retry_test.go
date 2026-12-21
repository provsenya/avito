package push

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestStatusDecision(t *testing.T) {
	for _, code := range []codes.Code{codes.InvalidArgument, codes.PermissionDenied, codes.NotFound, codes.Canceled} {
		if decision(status.Error(code, "failed"), nil).Retry {
			t.Fatal(code)
		}
	}
	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted, codes.Internal} {
		if !decision(status.Error(code, "temporary"), nil).Retry {
			t.Fatal(code)
		}
	}
	d := decision(status.Error(codes.ResourceExhausted, "busy"), metadata.Pairs("retry-after", "8"))
	if !d.Retry || !d.Explicit || d.After != 8*time.Second {
		t.Fatal(d)
	}
}
