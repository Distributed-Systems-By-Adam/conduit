package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaultConfig(t *testing.T) {
	path := filepath.Join("..", "..", "conduit.config.json")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Listen != ":8080" {
		t.Errorf("Listen = %q, want :8080", cfg.Listen)
	}
	if cfg.SocketPath != "/tmp/conduit.sock" {
		t.Errorf("SocketPath = %q, want /tmp/conduit.sock", cfg.SocketPath)
	}
	if cfg.PluginsDir != "./plugins" {
		t.Errorf("PluginsDir = %q, want ./plugins", cfg.PluginsDir)
	}
	if cfg.HookTimeoutMs != 100 {
		t.Errorf("HookTimeoutMs = %d, want 100", cfg.HookTimeoutMs)
	}
	if cfg.HardCeilingMs != 200 {
		t.Errorf("HardCeilingMs = %d, want 200", cfg.HardCeilingMs)
	}
	if cfg.BodyThresholdBytes != 65536 {
		t.Errorf("BodyThresholdBytes = %d, want 65536", cfg.BodyThresholdBytes)
	}
	if cfg.MaxRequestBodyBytes != 16*1024*1024 {
		t.Errorf("MaxRequestBodyBytes = %d, want %d", cfg.MaxRequestBodyBytes, 16*1024*1024)
	}
	if cfg.PluginPoolSize != 4 {
		t.Errorf("PluginPoolSize = %d, want 4", cfg.PluginPoolSize)
	}
	if cfg.FailPolicy != FailPolicyClosed {
		t.Errorf("FailPolicy = %q, want closed", cfg.FailPolicy)
	}
	if len(cfg.Routes) != 0 {
		t.Errorf("len(Routes) = %d, want 0", len(cfg.Routes))
	}
}

func TestLoadAppliesDefaultsForPartialConfig(t *testing.T) {
	path := writeTempConfig(t, `{}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Listen != defaultListen {
		t.Errorf("Listen = %q, want %q", cfg.Listen, defaultListen)
	}
	if cfg.FailPolicy != defaultFailPolicy {
		t.Errorf("FailPolicy = %q, want %q", cfg.FailPolicy, defaultFailPolicy)
	}
	if cfg.PluginPoolSize != defaultPluginPoolSize {
		t.Errorf("PluginPoolSize = %d, want %d", cfg.PluginPoolSize, defaultPluginPoolSize)
	}
}

func TestLoadValidatesRoutes(t *testing.T) {
	path := writeTempConfig(t, `{
		"routes": [
			{"path": "api", "upstream": "not-a-url"},
			{"path": "/ok", "upstream": "http://localhost:3001"}
		]
	}`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() expected validation error")
	}
}

func TestLoadInheritsGlobalFailPolicyOnRoutes(t *testing.T) {
	path := writeTempConfig(t, `{
		"failPolicy": "open",
		"routes": [
			{"path": "/api/*", "upstream": "http://localhost:3001"}
		]
	}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Routes[0].FailPolicy != FailPolicyOpen {
		t.Errorf("Routes[0].FailPolicy = %q, want open", cfg.Routes[0].FailPolicy)
	}
}

func writeTempConfig(t *testing.T, contents string) string {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "conduit-*.json")
	if err != nil {
		t.Fatalf("CreateTemp() error = %v", err)
	}

	if _, err := file.WriteString(contents); err != nil {
		t.Fatalf("WriteString() error = %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	return file.Name()
}
