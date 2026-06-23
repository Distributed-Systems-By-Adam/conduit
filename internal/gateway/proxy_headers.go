package gateway

import (
	"net"
	"net/http"
	"strings"
)

var hopByHopHeaderNames = map[string]struct{}{
	"connection":          {},
	"keep-alive":          {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"proxy-connection":    {},
	"te":                  {},
	"trailers":            {},
	"transfer-encoding":   {},
	"upgrade":             {},
}

func prepareUpstreamHeaders(request *http.Request, stripAuthorization bool) {
	stripHopByHopHeaders(request.Header)
	if stripAuthorization {
		request.Header.Del("Authorization")
	}
	request.Header.Set("X-Forwarded-For", clientIP(request))
	request.Header.Set("X-Forwarded-Proto", requestScheme(request))
}

func stripHopByHopHeaders(headers http.Header) {
	for _, connectionValue := range headers.Values("Connection") {
		for _, headerName := range strings.Split(connectionValue, ",") {
			headers.Del(strings.TrimSpace(headerName))
		}
	}

	for headerName := range headers {
		if _, isHopByHop := hopByHopHeaderNames[strings.ToLower(headerName)]; isHopByHop {
			headers.Del(headerName)
		}
	}
}

func clientIP(request *http.Request) string {
	if request == nil || request.RemoteAddr == "" {
		return ""
	}
	host, _, err := net.SplitHostPort(request.RemoteAddr)
	if err != nil {
		return request.RemoteAddr
	}
	return host
}

func requestScheme(request *http.Request) string {
	if request != nil && request.TLS != nil {
		return "https"
	}
	return "http"
}
