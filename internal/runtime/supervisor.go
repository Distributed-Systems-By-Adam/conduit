package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"conduit/internal/config"
)

const (
	runtimeEntrypoint     = "runtime/main.ts"
	readinessPollInterval = 50 * time.Millisecond
	readinessTimeout      = 15 * time.Second
)

// Supervisor starts and supervises the Deno plugin runtime process.
type Supervisor struct {
	cfg    *config.Config
	logger *slog.Logger

	mu      sync.Mutex
	cmd     *exec.Cmd
	running bool
}

// NewSupervisor returns a supervisor for the configured runtime socket.
func NewSupervisor(cfg *config.Config, logger *slog.Logger) *Supervisor {
	if logger == nil {
		logger = slog.Default()
	}
	return &Supervisor{cfg: cfg, logger: logger}
}

// Start spawns Deno and blocks until the UDS is accepting connections.
func (supervisor *Supervisor) Start(ctx context.Context) error {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()

	if supervisor.running {
		return errors.New("runtime supervisor already running")
	}

	if err := removeStaleSocket(supervisor.cfg.SocketPath); err != nil {
		return err
	}

	cmd, err := buildDenoCommand(supervisor.cfg)
	if err != nil {
		return err
	}

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start deno runtime: %w", err)
	}

	supervisor.cmd = cmd
	supervisor.running = true

	if err := waitForSocket(ctx, supervisor.cfg.SocketPath, cmd.Process); err != nil {
		_ = supervisor.stopLocked(context.Background())
		return err
	}

	supervisor.logger.Info(
		"deno runtime ready",
		"socket", supervisor.cfg.SocketPath,
		"pid", cmd.Process.Pid,
	)
	return nil
}

// Stop terminates the Deno process and removes the socket file.
func (supervisor *Supervisor) Stop(ctx context.Context) error {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()
	return supervisor.stopLocked(ctx)
}

func (supervisor *Supervisor) stopLocked(ctx context.Context) error {
	if !supervisor.running || supervisor.cmd == nil || supervisor.cmd.Process == nil {
		return nil
	}

	process := supervisor.cmd.Process
	if err := process.Signal(os.Interrupt); err != nil {
		_ = process.Kill()
	}

	done := make(chan error, 1)
	go func() {
		done <- supervisor.cmd.Wait()
	}()

	select {
	case <-ctx.Done():
		_ = process.Kill()
		<-done
	case err := <-done:
		if err != nil {
			supervisor.logger.Debug("deno runtime exited", "error", err)
		}
	}

	supervisor.running = false
	supervisor.cmd = nil
	_ = removeStaleSocket(supervisor.cfg.SocketPath)

	supervisor.logger.Info("deno runtime stopped")
	return nil
}

func buildDenoCommand(cfg *config.Config) (*exec.Cmd, error) {
	denoPath, err := exec.LookPath("deno")
	if err != nil {
		return nil, errors.New("deno not found in PATH; install Deno to run the plugin runtime")
	}

	entrypoint, err := filepath.Abs(runtimeEntrypoint)
	if err != nil {
		return nil, fmt.Errorf("resolve runtime entrypoint: %w", err)
	}

	pluginsDir, err := filepath.Abs(cfg.PluginsDir)
	if err != nil {
		return nil, fmt.Errorf("resolve plugins dir: %w", err)
	}

	runtimeDir := filepath.Dir(entrypoint)
	socketDir := filepath.Dir(cfg.SocketPath)
	allowRead := stringsJoinUnique(runtimeDir, pluginsDir, socketDir)
	allowWrite := socketDir

	args := []string{
		"run",
		"--allow-read=" + allowRead,
		"--allow-write=" + allowWrite,
		"--allow-net",
		entrypoint,
		"--socket-path", cfg.SocketPath,
		"--plugins-dir", pluginsDir,
	}

	return exec.Command(denoPath, args...), nil
}

func waitForSocket(ctx context.Context, socketPath string, process *os.Process) error {
	deadline := time.Now().Add(readinessTimeout)
	ticker := time.NewTicker(readinessPollInterval)
	defer ticker.Stop()

	for {
		if err := tryConnect(socketPath); err == nil {
			return nil
		}

		if process != nil && !isProcessAlive(process) {
			return errors.New("deno runtime exited before socket became ready")
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for runtime socket %q", socketPath)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func tryConnect(socketPath string) error {
	conn, err := net.DialTimeout("unix", socketPath, 100*time.Millisecond)
	if err != nil {
		return err
	}
	return conn.Close()
}

func removeStaleSocket(socketPath string) error {
	if socketPath == "" {
		return errors.New("socketPath is required")
	}

	info, err := os.Stat(socketPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat socket %q: %w", socketPath, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("socket path %q exists but is not a unix socket", socketPath)
	}

	if err := os.Remove(socketPath); err != nil {
		return fmt.Errorf("remove stale socket %q: %w", socketPath, err)
	}

	return nil
}

func isProcessAlive(process *os.Process) bool {
	return process.Signal(syscall.Signal(0)) == nil
}

func stringsJoinUnique(parts ...string) string {
	seen := make(map[string]struct{}, len(parts))
	unique := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		if _, ok := seen[part]; ok {
			continue
		}
		seen[part] = struct{}{}
		unique = append(unique, part)
	}

	result := ""
	for i, part := range unique {
		if i > 0 {
			result += ","
		}
		result += part
	}
	return result
}
