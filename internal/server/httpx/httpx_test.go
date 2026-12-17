package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJSONSetsTypeAndEncodesWithNewline(t *testing.T) {
	rec := httptest.NewRecorder()
	JSON(rec, map[string]int{"a": 1})
	if rec.Header().Get("Content-Type") != "application/json" || rec.Body.String() != "{\"a\":1}\n" {
		t.Fatalf("got %q %q", rec.Header().Get("Content-Type"), rec.Body.String())
	}
}

func TestDecodeBodyIsStrictAndBounded(t *testing.T) {
	var body struct {
		X string `json:"x"`
	}
	if err := DecodeBody(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"x":"y"}`)), &body); err != nil || body.X != "y" {
		t.Fatalf("valid body: %v %+v", err, body)
	}
	if err := DecodeBody(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"z":1}`)), &body); err == nil {
		t.Fatal("unknown field accepted")
	}
	big := `{"x":"` + strings.Repeat("a", MaxJSONBody+10) + `"}`
	if err := DecodeBody(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(big)), &body); err == nil {
		t.Fatal("oversized body decoded")
	}
}
