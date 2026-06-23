package gateway

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"conduit/internal/config"
)

func TestProxyStripsHopByHopHeaders(t *testing.T) {
	var received http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "http://gateway.test/api/users", nil)
	request.Header.Set("Connection", "keep-alive, X-Trace")
	request.Header.Set("Keep-Alive", "timeout=5")
	request.Header.Set("X-Trace", "abc")
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("X-Custom", "keep")
	request.RemoteAddr = "203.0.113.10:12345"

	proxy := NewProxy(&config.ProxyConfig{})
	proxy.ServeHTTP(httptest.NewRecorder(), request, &MatchedRoute{Upstream: upstreamURL})

	if received.Get("Keep-Alive") != "" {
		t.Errorf("Keep-Alive = %q, want empty", received.Get("Keep-Alive"))
	}
	if received.Get("Connection") != "" {
		t.Errorf("Connection = %q, want empty", received.Get("Connection"))
	}
	if received.Get("X-Trace") != "" {
		t.Errorf("X-Trace = %q, want empty", received.Get("X-Trace"))
	}
	if received.Get("Authorization") != "Bearer secret" {
		t.Errorf("Authorization = %q, want Bearer secret", received.Get("Authorization"))
	}
	if received.Get("X-Custom") != "keep" {
		t.Errorf("X-Custom = %q, want keep", received.Get("X-Custom"))
	}
}

func TestProxySetsForwardedHeaders(t *testing.T) {
	var received http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "http://gateway.test/api/users", nil)
	request.Header.Set("X-Forwarded-For", "198.51.100.1")
	request.Header.Set("X-Forwarded-Proto", "https")
	request.RemoteAddr = "203.0.113.10:12345"

	proxy := NewProxy(&config.ProxyConfig{})
	proxy.ServeHTTP(httptest.NewRecorder(), request, &MatchedRoute{Upstream: upstreamURL})

	if received.Get("X-Forwarded-For") != "203.0.113.10" {
		t.Errorf("X-Forwarded-For = %q, want 203.0.113.10", received.Get("X-Forwarded-For"))
	}
	if received.Get("X-Forwarded-Proto") != "http" {
		t.Errorf("X-Forwarded-Proto = %q, want http", received.Get("X-Forwarded-Proto"))
	}
}

func TestProxyStripsAuthorizationWhenConfigured(t *testing.T) {
	var received http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()

	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "http://gateway.test/api/users", nil)
	request.Header.Set("Authorization", "Bearer secret")

	proxy := NewProxy(&config.ProxyConfig{StripAuthorization: true})
	proxy.ServeHTTP(httptest.NewRecorder(), request, &MatchedRoute{Upstream: upstreamURL})

	if received.Get("Authorization") != "" {
		t.Errorf("Authorization = %q, want empty", received.Get("Authorization"))
	}
}
