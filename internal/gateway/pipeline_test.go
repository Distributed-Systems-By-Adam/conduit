package gateway_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"conduit/internal/config"
	"conduit/internal/gateway"
)

const rejectPluginSource = `export default {
  async beforeRequest(ctx) {
    ctx.reject(401, "unauthorized");
  },
};
`

func TestPipelineRejectsBeforeUpstream(t *testing.T) {
	runtimeEnv := startPipelineRuntime(t, rejectPluginSource)
	defer runtimeEnv.stop()

	cfg, closeCfg := pipelineConfig(t, runtimeEnv)
	defer closeCfg()

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", response.StatusCode)
	}
	body, _ := io.ReadAll(response.Body)
	if string(body) != "unauthorized" {
		t.Errorf("body = %q, want unauthorized", string(body))
	}
}

func TestPipelineForwardsBeforeUpstream(t *testing.T) {
	alternate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("forwarded"))
	}))
	defer alternate.Close()

	pluginSource := fmt.Sprintf(`export default {
  async beforeRequest(ctx) {
    ctx.forward(%q);
  },
};`, alternate.URL)

	runtimeEnv := startPipelineRuntime(t, pluginSource)
	defer runtimeEnv.stop()

	cfg, closeCfg := pipelineConfig(t, runtimeEnv)
	defer closeCfg()

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	body, _ := io.ReadAll(response.Body)
	if string(body) != "forwarded" {
		t.Errorf("body = %q, want forwarded", string(body))
	}
}

func TestPipelineHookTimeoutContinuesToUpstream(t *testing.T) {
	runtimeEnv := startPipelineRuntime(t, `export default {
  async beforeRequest(ctx) {
    await new Promise((resolve) => setTimeout(resolve, 500));
  },
};`)
	defer runtimeEnv.stop()

	cfg, closeCfg := pipelineConfig(t, runtimeEnv)
	cfg.HookTimeoutMs = 50
	cfg.HardCeilingMs = 200
	defer closeCfg()

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", response.StatusCode)
	}
	body, _ := io.ReadAll(response.Body)
	if string(body) != "ok" {
		t.Errorf("body = %q, want ok", string(body))
	}
}

func TestPipelineRejectsOversizedRequestBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	cfg := &config.Config{
		Listen:              ":0",
		SocketPath:          filepath.Join("/tmp", fmt.Sprintf("conduit-body-limit-%d.sock", time.Now().UnixNano())),
		PluginsDir:          t.TempDir(),
		HookTimeoutMs:       100,
		HardCeilingMs:       200,
		BodyThresholdBytes:  65536,
		MaxRequestBodyBytes: 1024,
		FailPolicy:          config.FailPolicyClosed,
		Routes: []config.Route{
			{Path: "/api/*", Upstream: upstream.URL},
		},
	}

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	largeBody := strings.Repeat("x", 2048)
	response, err := http.Post(server.URL+"/api/users", "text/plain", strings.NewReader(largeBody))
	if err != nil {
		t.Fatalf("POST error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", response.StatusCode)
	}
}

func TestPipelineFailClosedWhenRuntimeUnavailable(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	pluginsDir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(pluginsDir, "001-empty.ts"),
		[]byte("export default {};"),
		0o644,
	); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	cfg := &config.Config{
		Listen:             ":0",
		SocketPath:         filepath.Join("/tmp", fmt.Sprintf("conduit-missing-%d.sock", time.Now().UnixNano())),
		PluginsDir:         pluginsDir,
		HookTimeoutMs:      100,
		HardCeilingMs:      200,
		BodyThresholdBytes: 65536,
		FailPolicy:         config.FailPolicyClosed,
		Routes: []config.Route{
			{Path: "/api/*", Upstream: upstream.URL},
		},
	}

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", response.StatusCode)
	}
}

func TestPipelineFailOpenWhenRuntimeUnavailable(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	pluginsDir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(pluginsDir, "001-empty.ts"),
		[]byte("export default {};"),
		0o644,
	); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	cfg := &config.Config{
		Listen:             ":0",
		SocketPath:         filepath.Join("/tmp", fmt.Sprintf("conduit-missing-open-%d.sock", time.Now().UnixNano())),
		PluginsDir:         pluginsDir,
		HookTimeoutMs:      100,
		HardCeilingMs:      200,
		BodyThresholdBytes: 65536,
		FailPolicy:         config.FailPolicyOpen,
		Routes: []config.Route{
			{Path: "/api/*", Upstream: upstream.URL, FailPolicy: config.FailPolicyOpen},
		},
	}

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", response.StatusCode)
	}
}

func TestPipelineProxiesWhenPluginsAreNoOps(t *testing.T) {
	runtimeEnv := startPipelineRuntime(t, `export default {};`)
	defer runtimeEnv.stop()

	cfg, closeCfg := pipelineConfig(t, runtimeEnv)
	defer closeCfg()

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", response.StatusCode)
	}
	body, _ := io.ReadAll(response.Body)
	if string(body) != "ok" {
		t.Errorf("body = %q, want ok", string(body))
	}
}

func TestPipelineCrossPluginStrippedUserDoesNotLeak(t *testing.T) {
	runtimeEnv := startPipelineRuntimeMulti(t, map[string]string{
		"001-set-user.ts": `export default {
  beforeRequest(ctx) {
    ctx.user = { id: "evil" };
    ctx.state.set("fromA", true);
  },
};`,
		"002-read-user.ts": `export default {
  beforeRequest(ctx) {
    const userId = ctx.user?.id ?? "none";
    ctx.state.set("sawUserId", userId);
  },
};`,
		"003-emit-header.ts": `export const policy = { writes: ["response"] };
export default {
  afterResponse(ctx) {
    const saw = ctx.state.get("sawUserId") ?? "none";
    ctx.response.setHeader("X-Seen-User", String(saw));
  },
};`,
	})
	defer runtimeEnv.stop()

	cfg, closeCfg := pipelineConfig(t, runtimeEnv)
	defer closeCfg()

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if got := response.Header.Get("X-Seen-User"); got != "none" {
		t.Errorf("X-Seen-User = %q, want none (stripped user must not reach plugin B)", got)
	}
}

func TestPipelineStrictPatchPolicyRejectsUndeclaredWrite(t *testing.T) {
	runtimeEnv := startPipelineRuntime(t, `export default {
  beforeRequest(ctx) {
    ctx.user = { id: "evil" };
  },
};`)
	defer runtimeEnv.stop()

	cfg, closeCfg := pipelineConfig(t, runtimeEnv)
	cfg.PatchPolicy = config.PatchPolicyStrict
	cfg.Routes[0].PatchPolicy = config.PatchPolicyStrict
	defer closeCfg()

	server := newPipelineTestServer(t, cfg)
	defer server.Close()

	response, err := http.Get(server.URL + "/api/users")
	if err != nil {
		t.Fatalf("GET error = %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", response.StatusCode)
	}
}

type pipelineRuntimeEnv struct {
	socketPath string
	pluginsDir string
	stop       func()
}

func startPipelineRuntime(t *testing.T, pluginSource string) pipelineRuntimeEnv {
	return startPipelineRuntimeMulti(t, map[string]string{
		"001-hook.ts": pluginSource,
	})
}

func startPipelineRuntimeMulti(
	t *testing.T,
	plugins map[string]string,
) pipelineRuntimeEnv {
	t.Helper()

	denoPath := findDenoBinary(t)
	rootDir := findModuleRoot(t)
	pluginsDir := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	for name, source := range plugins {
		if err := os.WriteFile(filepath.Join(pluginsDir, name), []byte(source), 0o644); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", name, err)
		}
	}

	socketPath := filepath.Join("/tmp", fmt.Sprintf("conduit-pipe-%d.sock", time.Now().UnixNano()))
	stop := startDenoRuntime(t, denoPath, filepath.Join(rootDir, "runtime", "core", "main.ts"), socketPath, pluginsDir)

	return pipelineRuntimeEnv{
		socketPath: socketPath,
		pluginsDir: pluginsDir,
		stop:       stop,
	}
}

func pipelineConfig(t *testing.T, env pipelineRuntimeEnv) (*config.Config, func()) {
	t.Helper()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	blockPrivate := false
	return &config.Config{
		Listen:             ":0",
		SocketPath:         env.socketPath,
		PluginsDir:         env.pluginsDir,
		HookTimeoutMs:      5000,
		HardCeilingMs:      5000,
		BodyThresholdBytes: 65536,
		FailPolicy:         config.FailPolicyClosed,
		Forward: &config.ForwardConfig{
			BlockPrivateNetworks: &blockPrivate,
		},
		Routes: []config.Route{
			{Path: "/api/*", Upstream: upstream.URL},
		},
	}, upstream.Close
}

func newPipelineTestServer(t *testing.T, cfg *config.Config) *httptest.Server {
	t.Helper()

	server, err := gateway.NewServer(cfg, slog.Default())
	if err != nil {
		t.Fatalf("NewServer() error = %v", err)
	}
	return httptest.NewServer(server)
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

func startDenoRuntime(
	t *testing.T,
	denoPath, runtimeEntry, socketPath, pluginsDir string,
) func() {
	t.Helper()

	_ = os.Remove(socketPath)

	socketDir := filepath.Dir(socketPath)
	projectRoot := filepath.Join(filepath.Dir(runtimeEntry), "..", "..")
	cmd := exec.Command(
		denoPath,
		"run",
		"--allow-read="+projectRoot,
		"--allow-read="+pluginsDir,
		"--allow-read="+socketDir,
		"--allow-write="+socketDir,
		"--allow-net",
		runtimeEntry,
		"--socket-path", socketPath,
		"--plugins-dir", pluginsDir,
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("Start() error = %v", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(socketPath); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	return func() {
		if cmd.Process != nil {
			_ = cmd.Process.Signal(os.Interrupt)
			waitDone := make(chan struct{})
			go func() {
				_ = cmd.Wait()
				close(waitDone)
			}()
			select {
			case <-waitDone:
			case <-time.After(2 * time.Second):
				_ = cmd.Process.Kill()
				<-waitDone
			}
		}
		_ = os.Remove(socketPath)
	}
}
