// Package httpx holds the small HTTP seams shared by the handler-group
// subpackages of internal/server (S537). Subpackages must not import
// internal/server; they register routes on a Mux and take their
// dependencies explicitly.
package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// Mux is the route registration surface a handler group needs. The
// server's recording mux satisfies it, so every route stays enumerable.
type Mux interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// JSON writes v as a JSON response body.
func JSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// MaxJSONBody caps a JSON request body.
const MaxJSONBody = 128 << 10

// DecodeBody decodes a strict, size-capped JSON request body.
func DecodeBody(r *http.Request, body any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, MaxJSONBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(body); err != nil {
		return fmt.Errorf("invalid request: %w", err)
	}
	return nil
}

// Error code header and the codes platform routes set (re-exported by
// package server as ErrorCodeHeader and ErrorCodeOlderRelease).
const (
	ErrorCodeHeader       = "X-Homestead-Error"
	ErrorCodeOlderRelease = "older-release-needs-override"
)
