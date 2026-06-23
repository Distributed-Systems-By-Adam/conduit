package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"conduit/internal/config"
)

const defaultShutdownTimeout = 10 * time.Second

// Server is the Conduit HTTP gateway.
type Server struct {
	cfg      *config.Config
	router   *Router
	pipeline *Pipeline
	cors     *CORS
	http     *http.Server
	logger   *slog.Logger
}

// NewServer wires router and pipeline from configuration.
func NewServer(cfg *config.Config, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}

	config.ApplyDefaults(cfg)

	router, err := NewRouter(cfg.Routes)
	if err != nil {
		return nil, err
	}

	pipeline, err := NewPipeline(cfg, logger.With(slog.String("context", "Request")))
	if err != nil {
		return nil, err
	}

	server := &Server{
		cfg:      cfg,
		router:   router,
		pipeline: pipeline,
		cors:     NewCORS(cfg.CORS),
		logger:   logger,
	}
	server.http = &http.Server{
		Addr:              cfg.Listen,
		Handler:           server,
		ReadHeaderTimeout: durationFromMilliseconds(cfg.HTTPServer.ReadHeaderTimeoutMs),
		ReadTimeout:       durationFromMilliseconds(cfg.HTTPServer.ReadTimeoutMs),
		WriteTimeout:      durationFromMilliseconds(cfg.HTTPServer.WriteTimeoutMs),
		IdleTimeout:       durationFromMilliseconds(cfg.HTTPServer.IdleTimeoutMs),
	}

	return server, nil
}

// ListenAndServe starts the HTTP server.
func (server *Server) ListenAndServe() error {
	server.logger.Info("gateway listening", "addr", server.cfg.Listen)
	err := server.http.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown gracefully stops the HTTP server and closes the plugin pipeline.
func (server *Server) Shutdown(ctx context.Context) error {
	if err := server.pipeline.Close(); err != nil {
		server.logger.Warn("close pipeline", "error", err)
	}
	return server.http.Shutdown(ctx)
}

// ServeHTTP implements http.Handler.
func (server *Server) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	if server.cors != nil && server.cors.HandlePreflight(response, request) {
		return
	}

	response = server.cors.Wrap(response, request)

	matched, ok := server.router.Match(request.URL.Path)
	if !ok {
		http.NotFound(response, request)
		return
	}

	server.logger.Debug(
		"route matched",
		"path", request.URL.Path,
		"upstream", matched.Route.Upstream,
	)
	server.pipeline.Handle(response, request, matched)
}

// ShutdownTimeout returns the default graceful shutdown window.
func ShutdownTimeout() time.Duration {
	return defaultShutdownTimeout
}

// ListenAddr returns the configured listen address.
func (server *Server) ListenAddr() string {
	return server.cfg.Listen
}

// String returns a human-readable server description.
func (server *Server) String() string {
	return fmt.Sprintf("conduit@%s", server.cfg.Listen)
}

func durationFromMilliseconds(milliseconds int) time.Duration {
	return time.Duration(milliseconds) * time.Millisecond
}
