package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"conduit/internal/config"
)

func TestCORSHandlePreflight(t *testing.T) {
	cors := NewCORS(&config.CORSConfig{
		AllowedOrigins: []string{"http://localhost:3000"},
	})

	request := httptest.NewRequest(http.MethodOptions, "/api/v2/user", nil)
	request.Header.Set("Origin", "http://localhost:3000")
	request.Header.Set("Access-Control-Request-Method", "POST")
	recorder := httptest.NewRecorder()

	if !cors.HandlePreflight(recorder, request) {
		t.Fatal("HandlePreflight() = false, want true")
	}
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
}

func TestCORSWrapAddsHeadersOnRejectPath(t *testing.T) {
	cors := NewCORS(&config.CORSConfig{
		AllowedOrigins: []string{"http://localhost:3000"},
	})

	request := httptest.NewRequest(http.MethodGet, "/api", nil)
	request.Header.Set("Origin", "http://localhost:3000")
	recorder := httptest.NewRecorder()
	writer := cors.Wrap(recorder, request)

	writer.WriteHeader(http.StatusUnauthorized)
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
}

func TestCORSDisabledWhenUnset(t *testing.T) {
	if NewCORS(nil) != nil {
		t.Fatal("NewCORS(nil) should be nil")
	}
}
