package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"conduit/internal/config"
	"conduit/internal/gateway"
	runtimesupervisor "conduit/internal/runtime"
)

const defaultConfigPath = "conduit.config.json"

func main() {
	configPath := flag.String("config", defaultConfigPath, "path to conduit.config.json")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load(*configPath)
	if err != nil {
		logger.Error("load config", "path", *configPath, "error", err)
		os.Exit(1)
	}

	supervisor := runtimesupervisor.NewSupervisor(cfg, logger)
	if err := supervisor.Start(context.Background()); err != nil {
		logger.Error("start runtime", "error", err)
		os.Exit(1)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), gateway.ShutdownTimeout())
		defer cancel()
		if err := supervisor.Stop(stopCtx); err != nil {
			logger.Error("stop runtime", "error", err)
		}
	}()

	server, err := gateway.NewServer(cfg, logger)
	if err != nil {
		logger.Error("create server", "error", err)
		os.Exit(1)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.ListenAndServe()
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("server stopped", "error", err)
			os.Exit(1)
		}
	case sig := <-stop:
		logger.Info("shutdown signal received", "signal", sig.String())
		ctx, cancel := context.WithTimeout(context.Background(), gateway.ShutdownTimeout())
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			logger.Error("shutdown", "error", err)
			os.Exit(1)
		}
	}
}
