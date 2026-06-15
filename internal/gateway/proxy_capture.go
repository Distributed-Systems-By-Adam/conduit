package gateway

import (
	"bytes"
	"net/http"
	"net/http/httputil"
)

// CapturedResponse holds an upstream response before afterResponse hooks run.
type CapturedResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

type captureWriter struct {
	header     http.Header
	statusCode int
	body       bytes.Buffer
	wroteHeader bool
}

func newCaptureWriter() *captureWriter {
	return &captureWriter{
		header:     make(http.Header),
		statusCode: http.StatusOK,
	}
}

func (writer *captureWriter) Header() http.Header {
	return writer.header
}

func (writer *captureWriter) Write(payload []byte) (int, error) {
	if !writer.wroteHeader {
		writer.WriteHeader(http.StatusOK)
	}
	return writer.body.Write(payload)
}

func (writer *captureWriter) WriteHeader(statusCode int) {
	if writer.wroteHeader {
		return
	}
	writer.statusCode = statusCode
	writer.wroteHeader = true
}

// Capture proxies the request and returns the upstream response without writing to the client.
func (proxy *Proxy) Capture(request *http.Request, matched *MatchedRoute) (*CapturedResponse, error) {
	recorder := newCaptureWriter()
	reverseProxy := httputil.NewSingleHostReverseProxy(matched.Upstream)
	reverseProxy.Director = proxyDirector(matched.Upstream, matched.StripPrefix)
	reverseProxy.ErrorHandler = func(response http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(response, "bad gateway", http.StatusBadGateway)
	}
	reverseProxy.ServeHTTP(recorder, request)

	return &CapturedResponse{
		StatusCode: recorder.statusCode,
		Headers:    recorder.header,
		Body:       recorder.body.Bytes(),
	}, nil
}
