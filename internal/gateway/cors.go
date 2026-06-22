package gateway

import (
	"net/http"
	"strconv"
	"strings"

	"conduit/internal/config"
)

const (
	defaultCORSMaxAgeSeconds = 86400
	wildcardOrigin           = "*"
)

var defaultCORSMethods = []string{
	http.MethodGet,
	http.MethodPost,
	http.MethodPut,
	http.MethodPatch,
	http.MethodDelete,
	http.MethodOptions,
}

var defaultCORSHeaders = []string{
	"Authorization",
	"Content-Type",
	"Accept",
	"Origin",
	"X-Requested-With",
}

// CORS applies gateway-level cross-origin response headers from configuration.
type CORS struct {
	allowedOrigins   map[string]struct{}
	allowAnyOrigin   bool
	allowCredentials bool
	allowedMethods   string
	allowedHeaders   string
	maxAge           string
}

// NewCORS builds a CORS helper from configuration. Returns nil when disabled.
func NewCORS(cfg *config.CORSConfig) *CORS {
	if cfg == nil || len(cfg.AllowedOrigins) == 0 {
		return nil
	}

	cors := &CORS{
		allowedOrigins: make(map[string]struct{}, len(cfg.AllowedOrigins)),
		allowedMethods: joinCSV(cfg.AllowedMethods, defaultCORSMethods),
		allowedHeaders: joinCSV(cfg.AllowedHeaders, defaultCORSHeaders),
		maxAge:         formatMaxAge(cfg.MaxAgeSeconds),
	}

	for _, origin := range cfg.AllowedOrigins {
		if origin == wildcardOrigin {
			cors.allowAnyOrigin = true
			continue
		}
		cors.allowedOrigins[origin] = struct{}{}
	}

	if cors.allowAnyOrigin {
		cors.allowCredentials = false
	} else if cfg.AllowCredentials == nil {
		cors.allowCredentials = true
	} else {
		cors.allowCredentials = *cfg.AllowCredentials
	}

	return cors
}

// HandlePreflight responds to browser OPTIONS requests before the plugin pipeline.
func (cors *CORS) HandlePreflight(writer http.ResponseWriter, request *http.Request) bool {
	if cors == nil || request.Method != http.MethodOptions {
		return false
	}
	if cors.resolveAllowedOrigin(request.Header.Get("Origin")) == "" {
		return false
	}

	cors.writePreflightHeaders(writer, request)
	writer.WriteHeader(http.StatusNoContent)
	return true
}

// Wrap wraps the response writer so CORS headers are applied on every response.
func (cors *CORS) Wrap(writer http.ResponseWriter, request *http.Request) http.ResponseWriter {
	if cors == nil {
		return writer
	}
	return &corsWriter{ResponseWriter: writer, request: request, cors: cors}
}

func (cors *CORS) writeResponseHeaders(writer http.ResponseWriter, origin string) {
	allowedOrigin := cors.resolveAllowedOrigin(origin)
	if allowedOrigin == "" {
		return
	}

	writer.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
	if cors.allowCredentials {
		writer.Header().Set("Access-Control-Allow-Credentials", "true")
	}
	writer.Header().Add("Vary", "Origin")
}

func (cors *CORS) writePreflightHeaders(writer http.ResponseWriter, request *http.Request) {
	cors.writeResponseHeaders(writer, request.Header.Get("Origin"))

	requestedHeaders := request.Header.Get("Access-Control-Request-Headers")
	allowHeaders := cors.allowedHeaders
	if requestedHeaders != "" {
		allowHeaders = requestedHeaders
	}

	writer.Header().Set("Access-Control-Allow-Methods", cors.allowedMethods)
	writer.Header().Set("Access-Control-Allow-Headers", allowHeaders)
	writer.Header().Set("Access-Control-Max-Age", cors.maxAge)
}

func (cors *CORS) resolveAllowedOrigin(origin string) string {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return ""
	}
	if cors.allowAnyOrigin {
		return wildcardOrigin
	}
	if _, ok := cors.allowedOrigins[origin]; ok {
		return origin
	}
	return ""
}

func joinCSV(values, fallback []string) string {
	if len(values) == 0 {
		values = fallback
	}
	return strings.Join(values, ", ")
}

func formatMaxAge(maxAgeSeconds int) string {
	if maxAgeSeconds <= 0 {
		maxAgeSeconds = defaultCORSMaxAgeSeconds
	}
	return strconv.Itoa(maxAgeSeconds)
}

type corsWriter struct {
	http.ResponseWriter
	request *http.Request
	cors    *CORS
}

func (writer *corsWriter) WriteHeader(statusCode int) {
	writer.cors.writeResponseHeaders(writer.ResponseWriter, writer.request.Header.Get("Origin"))
	writer.ResponseWriter.WriteHeader(statusCode)
}
