package push_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/goleak"

	"github.com/provsenya/avito/internal/gateway/push"
	pushapi "github.com/provsenya/avito/internal/generated/push"
	"github.com/provsenya/avito/internal/model"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func TestRequest(t *testing.T) {
	for _, status := range []int{202, 400, 429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			value := model.PositionRequest{TripID: uuid.New(), DriverID: uuid.New()}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body pushapi.PushRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if r.URL.Path != "/api/v1/push" || r.Method != "POST" || body.Kind != pushapi.REQUESTPOSITION || body.RecipientId != value.DriverID || body.Data == nil || (*body.Data)["trip_id"] != value.TripID.String() || body.RequestId == "" {
					t.Errorf("request=%+v", body)
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			gateway := push.New(server.URL, time.Second)
			defer gateway.Close()
			err := gateway.RequestPosition(context.Background(), value)
			if status == 202 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var statusErr *push.StatusError
			if !errors.As(err, &statusErr) || statusErr.Status != status {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	gateway := push.New(server.URL, 20*time.Millisecond)
	defer gateway.Close()
	err := gateway.RequestPosition(context.Background(), model.PositionRequest{TripID: uuid.New(), DriverID: uuid.New()})
	var statusErr *push.StatusError
	if !errors.Is(err, context.DeadlineExceeded) || errors.As(err, &statusErr) {
		t.Fatalf("error=%v", err)
	}
}
