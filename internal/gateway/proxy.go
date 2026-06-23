package gateway

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"conduit/internal/config"
)

// Proxy forwards requests to upstream services.
type Proxy struct {
	stripAuthorization bool
}

// NewProxy creates a reverse-proxy helper.
func NewProxy(proxyCfg *config.ProxyConfig) *Proxy {
	stripAuthorization := false
	if proxyCfg != nil {
		stripAuthorization = proxyCfg.StripAuthorization
	}
	return &Proxy{stripAuthorization: stripAuthorization}
}

// ServeHTTP proxies the request to matched.Upstream, stripping StripPrefix when set.
func (proxy *Proxy) ServeHTTP(response http.ResponseWriter, request *http.Request, matched *MatchedRoute) {
	reverseProxy := &httputil.ReverseProxy{
		Rewrite:      proxyRewrite(matched.Upstream, matched.StripPrefix, proxy.stripAuthorization),
		ErrorHandler: proxyErrorHandler,
	}
	reverseProxy.ServeHTTP(response, request)
}

func proxyRewrite(
	upstream *url.URL,
	stripPrefix string,
	stripAuthorization bool,
) func(*httputil.ProxyRequest) {
	return func(proxyRequest *httputil.ProxyRequest) {
		outbound := proxyRequest.Out
		outbound.URL.Scheme = upstream.Scheme
		outbound.URL.Host = upstream.Host
		outbound.Host = upstream.Host
		rewriteProxyPath(outbound, stripPrefix)
		prepareUpstreamHeaders(outbound, stripAuthorization)
	}
}

func rewriteProxyPath(request *http.Request, stripPrefix string) {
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

func proxyErrorHandler(response http.ResponseWriter, _ *http.Request, _ error) {
	http.Error(response, "bad gateway", http.StatusBadGateway)
}
