package gateway

import (
	"fmt"
	"net/url"
	"strings"

	"conduit/internal/config"
)

// MatchedRoute is a resolved config route ready for proxying.
type MatchedRoute struct {
	Route       config.Route
	Upstream    *url.URL
	StripPrefix string
}

type resolvedRoute struct {
	route       config.Route
	upstream    *url.URL
	isWildcard  bool
	matchPrefix string
	stripPrefix string
}

// Router selects upstream targets using longest-prefix matching.
type Router struct {
	routes []resolvedRoute
}

// NewRouter builds a router from configuration routes.
func NewRouter(routes []config.Route) (*Router, error) {
	resolved := make([]resolvedRoute, 0, len(routes))
	for _, route := range routes {
		parsed, err := resolveRoute(route)
		if err != nil {
			return nil, err
		}
		resolved = append(resolved, parsed)
	}
	return &Router{routes: resolved}, nil
}

func resolveRoute(route config.Route) (resolvedRoute, error) {
	upstream, err := url.Parse(route.Upstream)
	if err != nil {
		return resolvedRoute{}, fmt.Errorf("parse upstream %q: %w", route.Upstream, err)
	}
	if upstream.Scheme == "" || upstream.Host == "" {
		return resolvedRoute{}, fmt.Errorf("upstream %q must include scheme and host", route.Upstream)
	}

	resolved := resolvedRoute{
		route:    route,
		upstream: upstream,
	}
	if strings.HasSuffix(route.Path, "/*") {
		base := strings.TrimSuffix(route.Path, "/*")
		resolved.isWildcard = true
		resolved.matchPrefix = base + "/"
		resolved.stripPrefix = base
		return resolved, nil
	}

	resolved.matchPrefix = route.Path
	return resolved, nil
}

// Match returns the best route for requestPath using longest-prefix rules.
func (router *Router) Match(requestPath string) (*MatchedRoute, bool) {
	var best *resolvedRoute
	bestScore := -1

	for i := range router.routes {
		score, ok := router.routes[i].scoreMatch(requestPath)
		if !ok || score <= bestScore {
			continue
		}
		best = &router.routes[i]
		bestScore = score
	}
	if best == nil {
		return nil, false
	}

	return &MatchedRoute{
		Route:       best.route,
		Upstream:    best.upstream,
		StripPrefix: best.stripPrefix,
	}, true
}

func (route resolvedRoute) scoreMatch(requestPath string) (int, bool) {
	if route.isWildcard {
		if !strings.HasPrefix(requestPath, route.matchPrefix) {
			return 0, false
		}
		return len(route.matchPrefix), true
	}
	if requestPath != route.matchPrefix {
		return 0, false
	}
	return len(route.matchPrefix), true
}
