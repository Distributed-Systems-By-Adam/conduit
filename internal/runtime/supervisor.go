package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"conduit/internal/config"
)

const (
	runtimeEntrypoint      = "runtime/core/main.ts"
	readinessPollInterval  = 50 * time.Millisecond
	readinessTimeout       = 15 * time.Second
	initialRestartBackoff  = 100 * time.Millisecond
	maxRestartBackoff      = 30 * time.Second
	externalRuntimeEnvName = "CONDUIT_EXTERNAL_RUNTIME"
)

// Supervisor starts and supervises the Deno plugin runtime process.
type Supervisor struct {
	cfg    *config.Config
	logger *slog.Logger

	mu       sync.Mutex
	cmd      *exec.Cmd
	running  bool
	stopping bool

	superviseStarted bool
	superviseWG      sync.WaitGroup
}

// NewSupervisor returns a supervisor for the configured runtime socket.
func NewSupervisor(cfg *config.Config, logger *slog.Logger) *Supervisor {
	if logger == nil {
		logger = slog.Default()
	}
	return &Supervisor{cfg: cfg, logger: logger}
}

// Run starts the Deno runtime (unless an external runtime is enabled) and
// launches a background goroutine that supervises the process.
//
// It returns once the runtime has been started and supervision has been
// scheduled (it does not block on the runtime process itself).
func (supervisor *Supervisor) Run(ctx context.Context) error {
	if useExternalRuntime() {
		supervisor.logger.Info("runtime supervisor disabled; using external runtime")
		return nil
	}

	if err := supervisor.Start(ctx); err != nil {
		return err
	}

	supervisor.mu.Lock()
	supervisor.superviseStarted = true
	supervisor.mu.Unlock()

	supervisor.superviseWG.Add(1)
	go supervisor.supervise(ctx)
	return nil
}

// Start spawns the Deno runtime process and blocks until the runtime socket
// becomes ready to accept connections.
func (supervisor *Supervisor) Start(ctx context.Context) error {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()

	if supervisor.running {
		return errors.New("runtime supervisor already running")
	}

	return supervisor.startLocked(ctx)
}

// Stop terminates the Deno process and removes the socket file.
func (supervisor *Supervisor) Stop(ctx context.Context) error {
	if useExternalRuntime() {
		return nil
	}

	supervisor.mu.Lock()
	supervisor.stopping = true
	cmd := supervisor.cmd
	superviseStarted := supervisor.superviseStarted
	supervisor.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			_ = cmd.Process.Kill()
		}
	}

	if !superviseStarted {
		return supervisor.finalizeStop(ctx, cmd)
	}

	done := make(chan struct{})
	go func() {
		supervisor.superviseWG.Wait()
		close(done)
	}()

	select {
	case <-ctx.Done():
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		supervisor.superviseWG.Wait()
		_ = removeStaleSocket(supervisor.cfg.SocketPath)
		return ctx.Err()
	case <-done:
	}

	_ = removeStaleSocket(supervisor.cfg.SocketPath)
	supervisor.logger.Info("deno runtime stopped")
	return nil
}

func (supervisor *Supervisor) finalizeStop(ctx context.Context, cmd *exec.Cmd) error {
	if cmd == nil {
		return nil
	}

	if err := supervisor.stopProcessLocked(ctx, cmd); err != nil {
		return err
	}

	supervisor.mu.Lock()
	supervisor.running = false
	supervisor.cmd = nil
	supervisor.mu.Unlock()

	_ = removeStaleSocket(supervisor.cfg.SocketPath)
	supervisor.logger.Info("deno runtime stopped")
	return nil
}

func (supervisor *Supervisor) supervise(ctx context.Context) {
	defer supervisor.superviseWG.Done()

	backoff := initialRestartBackoff
	for {
		exitErr := supervisor.waitForProcessExit()
		if supervisor.shouldStopSupervising() || ctx.Err() != nil {
			if exitErr != nil && !supervisor.shouldStopSupervising() {
				supervisor.logger.Warn("deno runtime exited", "error", exitErr)
			}
			return
		}

		supervisor.logger.Warn("deno runtime crashed; scheduling restart", "error", exitErr)

		if !supervisor.sleepWithCancel(ctx, backoff) {
			return
		}

		if err := supervisor.restart(ctx); err != nil {
			supervisor.logger.Error("restart deno runtime failed", "error", err, "backoff", backoff)
			backoff = minDuration(backoff*2, maxRestartBackoff)
			continue
		}

		supervisor.logger.Info("deno runtime restarted")
		backoff = initialRestartBackoff
	}
}

func (supervisor *Supervisor) shouldStopSupervising() bool {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()
	return supervisor.stopping
}

func (supervisor *Supervisor) sleepWithCancel(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (supervisor *Supervisor) restart(ctx context.Context) error {
	supervisor.mu.Lock()
	defer supervisor.mu.Unlock()

	if supervisor.stopping {
		return errors.New("supervisor is stopping")
	}
	if supervisor.running {
		return nil
	}

	return supervisor.startLocked(ctx)
}

func (supervisor *Supervisor) waitForProcessExit() error {
	supervisor.mu.Lock()
	cmd := supervisor.cmd
	supervisor.mu.Unlock()
	if cmd == nil {
		return nil
	}

	err := cmd.Wait()

	supervisor.mu.Lock()
	supervisor.running = false
	supervisor.cmd = nil
	supervisor.mu.Unlock()

	_ = removeStaleSocket(supervisor.cfg.SocketPath)
	return err
}

// startLocked starts the runtime process. Caller must hold the mutex.
func (supervisor *Supervisor) startLocked(ctx context.Context) error {
	config.ApplyDefaults(supervisor.cfg)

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
		_ = supervisor.stopProcessLocked(context.Background(), cmd)
		supervisor.running = false
		supervisor.cmd = nil
		return err
	}

	if err := ensureSocketPermissions(supervisor.cfg.SocketPath, supervisor.cfg.SocketMode); err != nil {
		_ = supervisor.stopProcessLocked(context.Background(), cmd)
		supervisor.running = false
		supervisor.cmd = nil
		return err
	}

	supervisor.logger.Info(
		"deno runtime ready",
		"socket", supervisor.cfg.SocketPath,
		"pid", cmd.Process.Pid,
	)
	return nil
}

func (supervisor *Supervisor) stopProcessLocked(ctx context.Context, cmd *exec.Cmd) error {
	process := cmd.Process
	if process == nil {
		return nil
	}

	if err := process.Signal(os.Interrupt); err != nil {
		_ = process.Kill()
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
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

	return nil
}

func buildDenoCommand(cfg *config.Config) (*exec.Cmd, error) {
	denoPath, err := resolveDenoPath()
	if err != nil {
		return nil, err
	}

	entrypoint, err := resolveRuntimeEntrypoint()
	if err != nil {
		return nil, fmt.Errorf("resolve runtime entrypoint: %w", err)
	}

	pluginsDir, err := filepath.Abs(cfg.PluginsDir)
	if err != nil {
		return nil, fmt.Errorf("resolve plugins dir: %w", err)
	}

	args := buildDenoArgs(cfg, entrypoint, pluginsDir)
	return exec.Command(denoPath, args...), nil
}

func buildDenoArgs(cfg *config.Config, entrypoint, pluginsDir string) []string {
	// Grant read for the full runtime tree (context/, plugins/, etc.), not only
	// runtime/core where main.ts lives. Worker isolates import sibling dirs.
	runtimeRoot := filepath.Dir(filepath.Dir(entrypoint))
	socketDir := filepath.Dir(cfg.SocketPath)
	allowRead := stringsJoinUnique(runtimeRoot, pluginsDir, socketDir)

	args := []string{
		"run",
		"--allow-read=" + allowRead,
		"--allow-write=" + socketDir,
	}

	if netAllowList := buildNetAllowList(cfg); netAllowList != "" {
		args = append(args, "--allow-net="+netAllowList)
	}

	return append(args,
		entrypoint,
		"--socket-path", cfg.SocketPath,
		"--socket-mode", cfg.SocketMode,
		"--plugins-dir", pluginsDir,
		"--pool-size", strconv.Itoa(cfg.PluginPoolSize),
	)
}

// buildNetAllowList scopes Deno net access to the hosts of configured route
// upstreams. An empty result means no outbound network access is granted.
func buildNetAllowList(cfg *config.Config) string {
	hosts := make([]string, 0, len(cfg.Routes))
	for _, route := range cfg.Routes {
		hosts = append(hosts, upstreamNetHost(route.Upstream))
	}
	return stringsJoinUnique(hosts...)
}

// upstreamNetHost extracts the host[:port] from an upstream URL, or "" if it
// cannot be parsed into a network host.
func upstreamNetHost(upstream string) string {
	parsed, err := url.Parse(strings.TrimSpace(upstream))
	if err != nil {
		return ""
	}
	return parsed.Host
}

// waitForSocket blocks until the runtime socket file exists or timeout/cancellation occurs.
// It intentionally avoids dialing the socket: a probe connection before the Deno accept
// loop starts can leave EINVAL on accept (observed on macOS).
func waitForSocket(ctx context.Context, socketPath string, process *os.Process) error {
	deadline := time.Now().Add(readinessTimeout)
	ticker := time.NewTicker(readinessPollInterval)
	defer ticker.Stop()

	for {
		if err := socketFileReady(socketPath); err == nil {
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

func socketFileReady(socketPath string) error {
	info, err := os.Stat(socketPath)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("socket path %q exists but is not a unix socket", socketPath)
	}
	return nil
}

func ensureSocketPermissions(socketPath, rawMode string) error {
	expected, err := config.ParseSocketFileMode(rawMode)
	if err != nil {
		return fmt.Errorf("parse socket mode: %w", err)
	}

	info, err := os.Stat(socketPath)
	if err != nil {
		return fmt.Errorf("stat socket %q: %w", socketPath, err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("socket path %q exists but is not a unix socket", socketPath)
	}

	actual := info.Mode().Perm()
	if actual != expected {
		return fmt.Errorf("socket %q permissions = %o, want %o", socketPath, actual, expected)
	}
	return nil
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

// minDuration returns the smaller of left and right.
//
// Used to cap exponential backoff in the crash-restart loop because
// i dont wanna import math helpers for time.Duration.
func minDuration(left, right time.Duration) time.Duration {
	if left < right {
		return left
	}
	return right
}

// finds main.ts
func resolveRuntimeEntrypoint() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}

	dir := wd
	for {
		candidate := filepath.Join(dir, runtimeEntrypoint)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return filepath.Abs(runtimeEntrypoint)
}

func resolveDenoPath() (string, error) {
	if denoPath, err := exec.LookPath("deno"); err == nil {
		return denoPath, nil
	}

	home, err := os.UserHomeDir()
	if err == nil {
		candidate := filepath.Join(home, ".deno", "bin", "deno")
		if _, statErr := os.Stat(candidate); statErr == nil {
			return candidate, nil
		}
	}

	return "", errors.New("deno not found in PATH; install Deno to run the plugin runtime")
}

// useExternalRuntime reports whether the gateway should skip embedded Deno
// supervision and rely on a separately started runtime (e.g. Docker sidecar).
//
// Reads CONDUIT_EXTERNAL_RUNTIME. Empty or unset is false. Truthy values
// (case-insensitive): "1", "true", "yes". When true, Supervisor.Run and
// Supervisor.Stop become no-ops; the gateway still connects to cfg.SocketPath
// but does not spawn, restart, or terminate the Deno process.
func useExternalRuntime() bool {
	rawValue := strings.TrimSpace(os.Getenv(externalRuntimeEnvName))
	if rawValue == "" {
		return false
	}
	lowerValue := strings.ToLower(rawValue)
	return lowerValue == "1" || lowerValue == "true" || lowerValue == "yes"
}
