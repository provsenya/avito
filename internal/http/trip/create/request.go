package create

import (
	"net/http"

	"github.com/provsenya/avito/api"
	"github.com/provsenya/avito/internal/http/request"
)

func decodeCreateTripRequest(w http.ResponseWriter, r *http.Request) (api.CreateTripJSONRequestBody, error) {
	var value api.CreateTripJSONRequestBody
	err := request.Decode(w, r, &value, map[string][]string{"user_id": nil, "driver_id": nil, "price": nil, "start_point": {"latitude", "longitude"}, "end_point": {"latitude", "longitude"}})
	return value, err
}
