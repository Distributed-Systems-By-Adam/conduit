package gateway

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"conduit/internal/config"
)

func TestServerProxiesMatchedRoute(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users" {
			t.Errorf("upstream path = %q, want /users", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	cfg := &config.Config{
		Listen: ":0",
		Routes: []config.Route{
			{Path: "/api/*", Upstream: upstream.URL},
		},
	}

	server, err := NewServer(cfg, slog.Default())
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	gateway := httptest.NewServer(server)
	defer gateway.Close()

	response, err := http.Get(gateway.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", response.StatusCode)
	}

	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}
	if string(body) != "ok" {
		t.Errorf("body = %q, want ok", string(body))
	}
}

func TestServerReturnsNotFoundForUnknownPath(t *testing.T) {
	cfg := &config.Config{
		Listen: ":0",
		Routes: []config.Route{
			{Path: "/api/*", Upstream: "http://localhost:3001"},
		},
	}

	server, err := NewServer(cfg, slog.Default())
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}

	gateway := httptest.NewServer(server)
	defer gateway.Close()

	response, err := http.Get(gateway.URL + "/missing")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", response.StatusCode)
	}
}
