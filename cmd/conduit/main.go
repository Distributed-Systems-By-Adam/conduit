package main

/*
Conduit entrypoint.
I had to write a lot of comments here because I'm kinda forgetful sometimes

Startup sequence:

  1. Load configuration
  2. Start the plugin runtime supervisor
  3. Create and start the HTTP gateway
  4. Block until either:
     - the server exits unexpectedly
     - a shutdown signal is received

Shutdown sequence:

  1. Gracefully stop accepting new requests
  2. Wait for in-flight work to complete
  3. Stop runtime resources (workers, isolates, pools)
  4. Exit process

Lifecycle guarantees:

  - Runtime supervisor is started before the gateway begins serving traffic
  - Runtime supervisor is always stopped before process exit
  - SIGINT/SIGTERM trigger graceful shutdown with a bounded timeout
  - Fatal startup failures terminate the process immediately
*/

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"conduit/internal/config"
	"conduit/internal/gateway"
	"conduit/internal/logging"
	runtimesupervisor "conduit/internal/runtime"
)

// Default configuration file used when -config is not provided.
const defaultConfigPath = "conduit.config.json"

func main() {
	configPath := flag.String("config", defaultConfigPath, "path to conduit.config.json")
	flag.Parse()

	baseLogger := slog.New(logging.NewNestHandler(os.Stdout, slog.LevelInfo))
	logger := baseLogger.With(slog.String(logging.ContextKey, "Conduit"))

	// Load and validate application configuration before any runtime
	// components are initialized.
	cfg, err := config.Load(*configPath)
	if err != nil {
		logger.Error("load config", "path", *configPath, "error", err)
		os.Exit(1)
	}

	// The runtime supervisor manages plugin execution infrastructure
	// (worker pools, isolates, IPC channels, and related resources).
	supervisor := runtimesupervisor.NewSupervisor(cfg, baseLogger.With(slog.String(logging.ContextKey, "Runtime")))

	// Start runtime infrastructure before accepting traffic.
	// Requests must never reach the gateway before the runtime is ready.
	if err := supervisor.Run(context.Background()); err != nil {
		logger.Error("start runtime", "error", err)
		os.Exit(1)
	}

	// Ensure runtime resources are released during process shutdown,
	// even when server shutdown completes successfully.

	// i was gonna separate this to another function but nahhhh
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), gateway.ShutdownTimeout())
		defer cancel()
		if err := supervisor.Stop(stopCtx); err != nil {
			logger.Error("stop runtime", "error", err)
		}
	}()

	// Create the HTTP gateway after runtime initialization succeeds.
	server, err := gateway.NewServer(cfg, baseLogger.With(slog.String(logging.ContextKey, "Gateway")))
	if err != nil {
		logger.Error("create server", "error", err)
		os.Exit(1)
	}

	// Run the server asynchronously so the main goroutine can coordinate
	// lifecycle events and graceful shutdown.
	errCh := make(chan error, 1)
	go func() {
		// ListenAndServe blocks until shutdown or failure.
		errCh <- server.ListenAndServe()
	}()

	// Subscribe to operating-system termination signals used for
	// graceful shutdown in containers and local environments.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	// Wait for either:
	//
	//   - unexpected server termination
	//   - an external shutdown signal
	//
	// Whichever event occurs first becomes the process shutdown trigger.
	select {
	// Server exited unexpectedly.
	// A nil error indicates a clean stop; any other error is fatal.
	case err := <-errCh:
		if err != nil {
			logger.Error("server stopped", "error", err)
			os.Exit(1)
		}
	// Begin graceful shutdown after receiving a termination signal.
	// Existing requests are given a bounded amount of time to complete.
	case sig := <-stop:
		logger.Info("shutdown signal received", "signal", sig.String())
		// Stop accepting new connections and drain in-flight requests.
		ctx, cancel := context.WithTimeout(context.Background(), gateway.ShutdownTimeout())
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			logger.Error("shutdown", "error", err)
			os.Exit(1)
		}
	}
}
