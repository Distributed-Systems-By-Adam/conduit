package gateway

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// Proxy forwards requests to upstream services.
type Proxy struct{}

// NewProxy creates a reverse-proxy helper.
func NewProxy() *Proxy {
	return &Proxy{}
}

// ServeHTTP proxies the request to matched.Upstream, stripping StripPrefix when set.
func (proxy *Proxy) ServeHTTP(response http.ResponseWriter, request *http.Request, matched *MatchedRoute) {
	reverseProxy := httputil.NewSingleHostReverseProxy(matched.Upstream)
	reverseProxy.Director = proxyDirector(matched.Upstream, matched.StripPrefix)
	reverseProxy.ErrorHandler = proxyErrorHandler
	reverseProxy.ServeHTTP(response, request)
}

func proxyDirector(upstream *url.URL, stripPrefix string) func(*http.Request) {
	return func(request *http.Request) {
		request.URL.Scheme = upstream.Scheme
		request.URL.Host = upstream.Host
		request.Host = upstream.Host

		if stripPrefix == "" {
			return
		}

		trimmed := strings.TrimPrefix(request.URL.Path, stripPrefix)
		if trimmed == "" {
			trimmed = "/"
		} else if !strings.HasPrefix(trimmed, "/") {
			trimmed = "/" + trimmed
		}
		request.URL.Path = trimmed
	}
}

func proxyErrorHandler(response http.ResponseWriter, _ *http.Request, _ error) {
	http.Error(response, "bad gateway", http.StatusBadGateway)
}
