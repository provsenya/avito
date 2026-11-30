package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	pushapi "github.com/provsenya/avito/internal/generated/push"
	"github.com/provsenya/avito/internal/model"
)

type StatusError struct{ Status int }

func (e *StatusError) Error() string { return fmt.Sprintf("push returned HTTP %d", e.Status) }

type Gateway struct {
	transport *http.Transport
	client    *http.Client
	url       string
}

func New(url string, timeout time.Duration) *Gateway {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = timeout
	transport.TLSHandshakeTimeout = timeout
	return &Gateway{transport: transport, url: strings.TrimRight(url, "/") + "/api/v1/push", client: &http.Client{Timeout: timeout, Transport: otelhttp.NewTransport(transport), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (g *Gateway) RequestPosition(ctx context.Context, value model.PositionRequest) error {
	data := map[string]string{"trip_id": value.TripID.String()}
	body, err := json.Marshal(pushapi.PushRequest{RequestId: uuid.NewString(), RecipientId: value.DriverID, Kind: pushapi.REQUESTPOSITION, Data: &data})
	if err != nil {
		return fmt.Errorf("encode push: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, g.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create push request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := g.client.Do(request)
	if err != nil {
		return fmt.Errorf("push transport: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	_, readErr := io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	if response.StatusCode != http.StatusAccepted {
		return errors.Join(&StatusError{Status: response.StatusCode}, readErr)
	}
	if readErr != nil {
		return fmt.Errorf("read push response: %w", readErr)
	}
	return nil
}
func (g *Gateway) Close() { g.transport.CloseIdleConnections() }
