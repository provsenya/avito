package request

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
)

const maxRequestBodySize = 1 << 20

func Decode(
	w http.ResponseWriter,
	r *http.Request,
	value any, required map[string][]string,
) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("content type must be application/json")
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodySize))
	if err != nil {
		return fmt.Errorf("read request body: %w", err)
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return fmt.Errorf("decode request body: %w", err)
	}

	if err := ensureJSONEnd(decoder); err != nil {
		return err
	}
	if err := validateRequiredJSONFields(body, required); err != nil {
		return err
	}

	return nil
}

func ensureJSONEnd(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func validateRequiredJSONFields(body []byte, required map[string][]string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return fmt.Errorf("decode request fields: %w", err)
	}

	names := make([]string, 0, len(required))
	for name := range required {
		names = append(names, name)
	}
	if err := requireFields(fields, names...); err != nil {
		return err
	}
	for name, nested := range required {
		if len(nested) > 0 {
			var children map[string]json.RawMessage
			if err := json.Unmarshal(fields[name], &children); err != nil {
				return fmt.Errorf("%s must be an object", name)
			}
			if err := requireFields(children, nested...); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}

	return nil
}

func requireFields(fields map[string]json.RawMessage, names ...string) error {
	for name := range fields {
		if !slices.Contains(names, name) {
			return fmt.Errorf("unknown field %q", name)
		}
	}
	for _, name := range names {
		value, ok := fields[name]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("field %q is required", name)
		}
	}
	return nil
}
