package trip_test

import (
	"errors"
	"testing"
	"time"

	"github.com/provsenya/avito/internal/domain/trip"
)

func TestPositionValidation(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		point trip.Position
		field string
	}{
		{"valid", trip.Position{RecordedAt: now}, ""}, {"boundary", trip.Position{RecordedAt: now.Add(time.Minute)}, ""}, {"future", trip.Position{RecordedAt: now.Add(time.Minute + time.Nanosecond)}, "recorded_at"}, {"missing", trip.Position{}, "recorded_at"}, {"latitude", trip.Position{RecordedAt: now, Coordinates: trip.Coordinates{Latitude: 91}}, "coordinates.latitude"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.point.Validate(now)
			if tc.field == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var validation *trip.ValidationError
			if !errors.As(err, &validation) || validation.Field != tc.field {
				t.Fatalf("error=%v", err)
			}
		})
	}
}
