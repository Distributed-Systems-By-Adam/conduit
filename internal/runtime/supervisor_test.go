package runtime_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"conduit/internal/config"
	"conduit/internal/runtime"
)

func TestSupervisorRestartsAfterCrash(t *testing.T) {
	findDenoBinary(t)
	findModuleRoot(t)

	socketPath := filepath.Join("/tmp", fmt.Sprintf("conduit-supervisor-%d.sock", time.Now().UnixNano()))
	pluginsDir := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginsDir, "001-empty.ts"), []byte("export default {};"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	cfg := &config.Config{
		SocketPath:     socketPath,
		PluginsDir:     pluginsDir,
		HookTimeoutMs:  100,
		HardCeilingMs:  200,
		PluginPoolSize: 2,
		FailPolicy:     config.FailPolicyClosed,
	}

	supervisor := runtime.NewSupervisor(cfg, slog.Default())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := supervisor.Run(ctx); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		_ = supervisor.Stop(stopCtx)
		_ = os.Remove(socketPath)
	}()

	waitForSocketFile(t, socketPath, 10*time.Second)
	assertSocketPermissions(t, socketPath, 0o600)

	pid := readRuntimePID(t, socketPath)
	if pid == 0 {
		t.Fatal("could not find deno runtime pid")
	}

	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatalf("FindProcess() error = %v", err)
	}
	if err := process.Kill(); err != nil {
		t.Skipf("cannot kill runtime process for restart test: %v", err)
	}

	waitForSocketFile(t, socketPath, 15*time.Second)
}

func waitForSocketFile(t *testing.T, socketPath string, timeout time.Duration) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		info, err := os.Stat(socketPath)
		if err == nil && info.Mode()&os.ModeSocket != 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("socket %q not ready within %s", socketPath, timeout)
}

func assertSocketPermissions(t *testing.T, socketPath string, wantPerm os.FileMode) {
	t.Helper()

	info, err := os.Stat(socketPath)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if got := info.Mode().Perm(); got != wantPerm {
		t.Errorf("socket permissions = %o, want %o", got, wantPerm)
	}
}

func readRuntimePID(t *testing.T, socketPath string) int {
	t.Helper()

	output, err := exec.Command("lsof", "-U", "-t", socketPath).Output()
	if err != nil {
		t.Logf("lsof error = %v", err)
		return 0
	}

	line := strings.TrimSpace(strings.Split(string(output), "\n")[0])
	pid, err := strconv.Atoi(line)
	if err != nil {
		return 0
	}
	return pid
}

func findDenoBinary(t *testing.T) string {
	t.Helper()

	if denoPath, err := exec.LookPath("deno"); err == nil {
		return denoPath
	}

	home, err := os.UserHomeDir()
	if err == nil {
		candidate := filepath.Join(home, ".deno", "bin", "deno")
		if _, statErr := os.Stat(candidate); statErr == nil {
			return candidate
		}
	}

	t.Skip("deno not installed")
	return ""
}

func findModuleRoot(t *testing.T) string {
	t.Helper()

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd() error = %v", err)
	}

	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find module root")
		}
		dir = parent
	}
}
