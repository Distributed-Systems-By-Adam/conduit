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
	if cfg.SocketMode != defaultSocketMode {
		t.Errorf("SocketMode = %q, want %q", cfg.SocketMode, defaultSocketMode)
	}
	if cfg.HTTPServer.ReadHeaderTimeoutMs != defaultReadHeaderTimeoutMs {
		t.Errorf("HTTPServer.ReadHeaderTimeoutMs = %d, want %d", cfg.HTTPServer.ReadHeaderTimeoutMs, defaultReadHeaderTimeoutMs)
	}
	if cfg.HTTPServer.ReadTimeoutMs != defaultReadTimeoutMs {
		t.Errorf("HTTPServer.ReadTimeoutMs = %d, want %d", cfg.HTTPServer.ReadTimeoutMs, defaultReadTimeoutMs)
	}
	if cfg.HTTPServer.WriteTimeoutMs != defaultWriteTimeoutMs {
		t.Errorf("HTTPServer.WriteTimeoutMs = %d, want %d", cfg.HTTPServer.WriteTimeoutMs, defaultWriteTimeoutMs)
	}
	if cfg.HTTPServer.IdleTimeoutMs != defaultIdleTimeoutMs {
		t.Errorf("HTTPServer.IdleTimeoutMs = %d, want %d", cfg.HTTPServer.IdleTimeoutMs, defaultIdleTimeoutMs)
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

func TestLoadAppliesDefaultPatchPolicy(t *testing.T) {
	path := writeTempConfig(t, `{}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.PatchPolicy != PatchPolicyStrip {
		t.Errorf("PatchPolicy = %q, want strip", cfg.PatchPolicy)
	}
}

func TestLoadInheritsGlobalPatchPolicyOnRoutes(t *testing.T) {
	path := writeTempConfig(t, `{
		"patchPolicy": "strict",
		"routes": [
			{"path": "/api/*", "upstream": "http://localhost:3001"}
		]
	}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.Routes[0].PatchPolicy != PatchPolicyStrict {
		t.Errorf("Routes[0].PatchPolicy = %q, want strict", cfg.Routes[0].PatchPolicy)
	}
}

func TestLoadValidatesPatchPolicy(t *testing.T) {
	path := writeTempConfig(t, `{"patchPolicy": "lenient"}`)

	if _, err := Load(path); err == nil {
		t.Fatal("Load() expected validation error for patchPolicy")
	}
}

func TestLoadValidatesSocketMode(t *testing.T) {
	path := writeTempConfig(t, `{"socketMode": "0777"}`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() expected validation error for world-accessible socketMode")
	}
}

func TestLoadValidatesForwardSchemes(t *testing.T) {
	path := writeTempConfig(t, `{"forward": {"allowedSchemes": ["ftp"]}}`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() expected validation error for forward.allowedSchemes")
	}
}

func TestLoadParsesDurationAndSizeStrings(t *testing.T) {
	path := writeTempConfig(t, `{
		"httpServer": {"readTimeoutMs": "30s", "idleTimeoutMs": "2m"},
		"bodyThresholdBytes": "64kb",
		"maxRequestBodyBytes": "16mb"
	}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.HTTPServer.ReadTimeoutMs != 30_000 {
		t.Errorf("ReadTimeoutMs = %d, want 30000", cfg.HTTPServer.ReadTimeoutMs)
	}
	if cfg.HTTPServer.IdleTimeoutMs != 120_000 {
		t.Errorf("IdleTimeoutMs = %d, want 120000", cfg.HTTPServer.IdleTimeoutMs)
	}
	if cfg.BodyThresholdBytes != 65536 {
		t.Errorf("BodyThresholdBytes = %d, want 65536", cfg.BodyThresholdBytes)
	}
	if cfg.MaxRequestBodyBytes != 16*1024*1024 {
		t.Errorf("MaxRequestBodyBytes = %d, want %d", cfg.MaxRequestBodyBytes, 16*1024*1024)
	}
}

func TestLoadRejectsMalformedDuration(t *testing.T) {
	path := writeTempConfig(t, `{"httpServer": {"readTimeoutMs": "10ss"}}`)

	if _, err := Load(path); err == nil {
		t.Fatal("Load() expected error for malformed duration")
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
