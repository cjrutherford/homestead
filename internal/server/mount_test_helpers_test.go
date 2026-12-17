package server

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"

	"homestead/internal/auth"
)

// opRequest calls a handler directly with an owner session in the context.
func opRequest(method, body string, handler http.HandlerFunc, id string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/x", bytes.NewReader([]byte(body)))
	if id != "" {
		req.SetPathValue("id", id)
	}
	req = req.WithContext(context.WithValue(req.Context(), operatorKey{},
		operatorSession{Token: "t", Session: auth.VerifiedSession{Username: "owner"}}))
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}
