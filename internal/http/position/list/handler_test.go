package list_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/domain/trip"
	"github.com/provsenya/avito/internal/http/position/list"
)

func TestHandler(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
	}{{nil, 200}, {trip.ErrNotFound, 404}} {
		ctrl := gomock.NewController(t)
		u := NewMockusecase(ctrl)
		id := uuid.New()
		u.EXPECT().Execute(gomock.Any(), id).Return(nil, tc.err)
		w := httptest.NewRecorder()
		list.New(u).ListTripPositions(w, httptest.NewRequest("GET", "/api/v1/trips/"+id.String()+"/positions", nil), id)
		if w.Code != tc.status {
			t.Fatalf("response=%d %s", w.Code, w.Body.String())
		}
		if tc.err == nil && !strings.Contains(w.Body.String(), `"positions":[]`) {
			t.Fatal(w.Body.String())
		}
	}
}
