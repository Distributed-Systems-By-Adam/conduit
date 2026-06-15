package gateway

import (
	"testing"

	"conduit/internal/config"
)

func TestRouterLongestPrefixMatch(t *testing.T) {
	router, err := NewRouter([]config.Route{
		{Path: "/api/*", Upstream: "http://localhost:3001"},
		{Path: "/api/v1/*", Upstream: "http://localhost:3002"},
		{Path: "/health", Upstream: "http://localhost:3999"},
	})
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	tests := []struct {
		path       string
		wantTarget string
	}{
		{path: "/api/users", wantTarget: "http://localhost:3001"},
		{path: "/api/v1/users", wantTarget: "http://localhost:3002"},
		{path: "/health", wantTarget: "http://localhost:3999"},
		{path: "/missing", wantTarget: ""},
		{path: "/api", wantTarget: ""},
	}

	for _, tt := range tests {
		matched, ok := router.Match(tt.path)
		if tt.wantTarget == "" {
			if ok {
				t.Errorf("Match(%q) = %v, want no match", tt.path, matched.Route.Upstream)
			}
			continue
		}
		if !ok {
			t.Fatalf("Match(%q) = false, want match", tt.path)
		}
		if matched.Route.Upstream != tt.wantTarget {
			t.Errorf("Match(%q).Upstream = %q, want %q", tt.path, matched.Route.Upstream, tt.wantTarget)
		}
	}
}

func TestRouterStripPrefixForWildcard(t *testing.T) {
	router, err := NewRouter([]config.Route{
		{Path: "/api/*", Upstream: "http://localhost:3001"},
	})
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	matched, ok := router.Match("/api/users/list")
	if !ok {
		t.Fatal("Match() = false, want true")
	}
	if matched.StripPrefix != "/api" {
		t.Errorf("StripPrefix = %q, want /api", matched.StripPrefix)
	}
}

func TestRouterExactMatchHasNoStripPrefix(t *testing.T) {
	router, err := NewRouter([]config.Route{
		{Path: "/health", Upstream: "http://localhost:3999"},
	})
	if err != nil {
		t.Fatalf("NewRouter() error = %v", err)
	}

	matched, ok := router.Match("/health")
	if !ok {
		t.Fatal("Match() = false, want true")
	}
	if matched.StripPrefix != "" {
		t.Errorf("StripPrefix = %q, want empty", matched.StripPrefix)
	}
}
