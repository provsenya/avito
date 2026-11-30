package save_test

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/provsenya/avito/internal/domain/trip"
	"github.com/provsenya/avito/internal/http/position/save"
	"github.com/provsenya/avito/internal/model"
)

const invalidRequest = "invalid_request"

func TestHandler(t *testing.T) {
	valid := `{"coordinates":{"latitude":0,"longitude":0},"recorded_at":"2026-11-30T12:00:00Z"}`
	for _, tc := range []struct {
		name, body, code string
		status           int
		err              error
	}{
		{name: "success", status: 201},
		{name: "case-sensitive fields", body: strings.Replace(valid, `"latitude":0`, `"latitude":0,"Latitude":1`, 1), status: 400, code: invalidRequest},
		{name: "not found", status: 404, code: "trip_not_found", err: trip.ErrNotFound},
		{name: "completed", status: 409, code: "trip_completed", err: trip.ErrCompleted},
		{name: "internal", status: 500, code: "internal_error", err: errors.New("secret SQL")},
		{name: "coordinates", status: 400, code: invalidRequest, err: &trip.ValidationError{Field: "coordinates", Message: "invalid"}},
		{name: "missing", body: `{}`, status: 400, code: invalidRequest},
		{name: "null", body: `{"coordinates":null,"recorded_at":"2026-11-30T12:00:00Z"}`, status: 400, code: invalidRequest},
		{name: "timestamp", body: strings.Replace(valid, "2026-11-30T12:00:00Z", "invalid", 1), status: 400, code: invalidRequest},
		{name: "extra", body: strings.Replace(valid, `"latitude":0`, `"latitude":0,"extra":1`, 1), status: 400, code: invalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			u := NewMockusecase(ctrl)
			body := tc.body
			id := uuid.New()
			if body == "" {
				body = valid
				u.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.Position{ID: 42, TripID: id}, tc.err)
			}
			r := httptest.NewRequest("POST", "/api/v1/trips/"+id.String()+"/positions", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			save.New(u).CreateTripPosition(w, r, id)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "secret") {
				t.Fatalf("response=%d %s", w.Code, w.Body.String())
			}
			if tc.code != "" && !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatal(w.Body.String())
			}
		})
	}
}
