package gctx_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"conduit/internal/gctx"
	"conduit/internal/ipc"
)

const mutationPluginSource = `export default {
  async beforeRequest(ctx) {
    ctx.state.set("touched", true);
    ctx.response.setHeader("x-mutated-by", "001-mutate");
  },
};
`

func TestMutationRoundTripThroughPlugin(t *testing.T) {
	denoPath := findDenoBinary(t)
	rootDir := findModuleRoot(t)
	pluginsDir := filepath.Join(t.TempDir(), "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginsDir, "001-mutate.ts"), []byte(mutationPluginSource), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	socketPath := filepath.Join("/tmp", fmt.Sprintf("conduit-rt-%d.sock", time.Now().UnixNano()))
	runtimeEntry := filepath.Join(rootDir, "runtime", "core", "main.ts")
	stop := startDenoRuntime(t, denoPath, runtimeEntry, socketPath, pluginsDir)
	defer stop()

	client := dialRuntimeWithRetry(t, socketPath, 10*time.Second)
	defer client.Close()

	ctx := map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"path":    "/api/items",
			"headers": map[string]any{"accept": "application/json"},
			"query":   map[string]any{},
		},
		"response": map[string]any{
			"headers": map[string]any{},
		},
		"state": map[string]any{},
	}

	tripCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	output, err := client.RoundTrip(tripCtx, ipc.HookInput{
		Hook:     ipc.HookBeforeRequest,
		PluginID: "001-mutate",
		Ctx:      ctx,
	})
	if err != nil {
		t.Fatalf("RoundTrip() error = %v", err)
	}

	if output.Action != ipc.ActionModify {
		t.Fatalf("Action = %q, want modify", output.Action)
	}

	gctx.ApplyPatch(ctx, output.CtxPatch)

	request := ctx["request"].(map[string]any)
	requestHeaders := request["headers"].(map[string]any)
	if requestHeaders["accept"] != "application/json" {
		t.Fatal("frozen request headers should be preserved unchanged")
	}
	if _, mutated := requestHeaders["x-mutated-by"]; mutated {
		t.Fatal("frozen request must not be mutable by plugins")
	}

	responseHeaders := ctx["response"].(map[string]any)["headers"].(map[string]any)
	if responseHeaders["x-mutated-by"] != "001-mutate" {
		t.Fatalf("response x-mutated-by = %v, want 001-mutate", responseHeaders["x-mutated-by"])
	}

	state := ctx["state"].(map[string]any)
	if state["touched"] != true {
		t.Fatalf("state.touched = %v, want true", state["touched"])
	}

	patchJSON, _ := json.Marshal(output.CtxPatch)
	if len(patchJSON) == 0 || string(patchJSON) == "{}" {
		t.Fatalf("ctxPatch should not be empty, got %s", patchJSON)
	}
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

func dialRuntimeWithRetry(t *testing.T, socketPath string, timeout time.Duration) *ipc.Client {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		client, err := ipc.Dial(socketPath)
		if err == nil {
			return client
		}
		time.Sleep(50 * time.Millisecond)
	}

	t.Fatalf("Dial() timed out waiting for %q", socketPath)
	return nil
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
