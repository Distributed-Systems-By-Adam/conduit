package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	defaultListen              = ":8080"
	defaultSocketPath          = "/tmp/conduit.sock"
	defaultPluginsDir          = "./plugins"
	defaultHookTimeoutMs       = 100
	defaultHardCeilingMs       = 200
	defaultBodyThresholdBytes  = 65536
	defaultMaxRequestBodyBytes = 16 * 1024 * 1024
	defaultPluginPoolSize      = 4
	defaultFailPolicy          = FailPolicyClosed
	defaultPatchPolicy         = PatchPolicyStrip
	defaultSocketMode          = "0600"
	defaultReadHeaderTimeoutMs = 10_000
	defaultReadTimeoutMs       = 60_000
	defaultWriteTimeoutMs      = 60_000
	defaultIdleTimeoutMs       = 120_000
	maxReasonableTimeoutMs     = 24 * 60 * 60 * 1000
)

// FailPolicy controls gateway behavior when the Deno runtime is unavailable.
type FailPolicy string

const (
	FailPolicyClosed FailPolicy = "closed"
	FailPolicyOpen   FailPolicy = "open"
)

// PatchPolicy controls gateway behavior when a plugin patch violates ACL or invariants.
type PatchPolicy string

const (
	PatchPolicyStrip  PatchPolicy = "strip"
	PatchPolicyStrict PatchPolicy = "strict"
)

// Route maps an incoming path pattern to an upstream service.
type Route struct {
	Path        string      `json:"path"`
	Upstream    string      `json:"upstream"`
	FailPolicy  FailPolicy  `json:"failPolicy,omitempty"`
	PatchPolicy PatchPolicy `json:"patchPolicy,omitempty"`
}

// HTTPServerConfig controls http.Server timeouts for the gateway listener.
// Each field accepts either a duration string ("60s") or legacy milliseconds.
type HTTPServerConfig struct {
	ReadHeaderTimeoutMs DurationMS `json:"readHeaderTimeoutMs,omitempty"`
	ReadTimeoutMs       DurationMS `json:"readTimeoutMs,omitempty"`
	WriteTimeoutMs      DurationMS `json:"writeTimeoutMs,omitempty"`
	IdleTimeoutMs       DurationMS `json:"idleTimeoutMs,omitempty"`
}

// ForwardConfig controls plugin ctx.forward() target validation.
type ForwardConfig struct {
	AllowedHosts         []string `json:"allowedHosts,omitempty"`
	AllowedSchemes       []string `json:"allowedSchemes,omitempty"`
	BlockPrivateNetworks *bool    `json:"blockPrivateNetworks,omitempty"`
}

// ProxyConfig controls reverse-proxy header handling to upstream services.
type ProxyConfig struct {
	StripAuthorization bool `json:"stripAuthorization,omitempty"`
}

// CORSConfig controls gateway-level cross-origin browser access.
type CORSConfig struct {
	AllowedOrigins   []string `json:"allowedOrigins"`
	AllowedMethods   []string `json:"allowedMethods,omitempty"`
	AllowedHeaders   []string `json:"allowedHeaders,omitempty"`
	AllowCredentials *bool    `json:"allowCredentials,omitempty"`
	MaxAgeSeconds    int      `json:"maxAgeSeconds,omitempty"`
}

// Config is the top-level Conduit gateway configuration.
type Config struct {
	Listen              string            `json:"listen"`
	SocketPath          string            `json:"socketPath"`
	SocketMode          string            `json:"socketMode,omitempty"`
	HTTPServer          *HTTPServerConfig `json:"httpServer,omitempty"`
	PluginsDir          string            `json:"pluginsDir"`
	HookTimeoutMs       int               `json:"hookTimeoutMs"`
	HardCeilingMs       int               `json:"hardCeilingMs"`
	BodyThresholdBytes  Bytes             `json:"bodyThresholdBytes"`
	MaxRequestBodyBytes Bytes             `json:"maxRequestBodyBytes"`
	PluginPoolSize      int               `json:"pluginPoolSize"`
	FailPolicy          FailPolicy        `json:"failPolicy"`
	PatchPolicy         PatchPolicy       `json:"patchPolicy,omitempty"`
	CORS                *CORSConfig       `json:"cors,omitempty"`
	Forward             *ForwardConfig    `json:"forward,omitempty"`
	Proxy               *ProxyConfig      `json:"proxy,omitempty"`
	Routes              []Route           `json:"routes"`
}

// pluginConfigView is the subset of gateway configuration exposed to plugins
// via ctx.config. Internal transport details (the IPC socket path) are
// intentionally omitted so plugins cannot depend on them.
type pluginConfigView struct {
	Listen             string     `json:"listen"`
	PluginsDir         string     `json:"pluginsDir"`
	PluginPoolSize     int        `json:"pluginPoolSize"`
	HookTimeoutMs      int        `json:"hookTimeoutMs"`
	HardCeilingMs      int        `json:"hardCeilingMs"`
	BodyThresholdBytes int        `json:"bodyThresholdBytes"`
	FailPolicy         FailPolicy `json:"failPolicy"`
}

// PluginView returns the plugin-facing configuration map injected into ctx.config.
func (cfg *Config) PluginView() map[string]any {
	view := pluginConfigView{
		Listen:             cfg.Listen,
		PluginsDir:         cfg.PluginsDir,
		PluginPoolSize:     cfg.PluginPoolSize,
		HookTimeoutMs:      cfg.HookTimeoutMs,
		HardCeilingMs:      cfg.HardCeilingMs,
		BodyThresholdBytes: int(cfg.BodyThresholdBytes),
		FailPolicy:         cfg.FailPolicy,
	}
	return structToMap(view)
}

func structToMap(value any) map[string]any {
	data, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	result := map[string]any{}
	if err := json.Unmarshal(data, &result); err != nil {
		return map[string]any{}
	}
	return result
}

// Load reads, unmarshals, applies defaults, and validates configuration from path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}

	cfg := &Config{}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}

	ApplyDefaults(cfg)
	if err := validate(cfg); err != nil {
		return nil, err
	}

	warnUnusualTimeouts(cfg)
	return cfg, nil
}

// warnUnusualTimeouts logs (side effect) when an HTTP timeout exceeds 24h,
// which usually signals a misconfiguration rather than an intentional value.
func warnUnusualTimeouts(cfg *Config) {
	if cfg.HTTPServer == nil {
		return
	}
	timeouts := []struct {
		field string
		value DurationMS
	}{
		{"httpServer.readHeaderTimeoutMs", cfg.HTTPServer.ReadHeaderTimeoutMs},
		{"httpServer.readTimeoutMs", cfg.HTTPServer.ReadTimeoutMs},
		{"httpServer.writeTimeoutMs", cfg.HTTPServer.WriteTimeoutMs},
		{"httpServer.idleTimeoutMs", cfg.HTTPServer.IdleTimeoutMs},
	}
	for _, timeout := range timeouts {
		if timeout.value > maxReasonableTimeoutMs {
			slog.Warn("http server timeout exceeds 24h; likely misconfiguration",
				"field", timeout.field, "milliseconds", int64(timeout.value))
		}
	}
}

// ApplyDefaults fills zero-valued configuration fields with package defaults.
func ApplyDefaults(cfg *Config) {
	if cfg.Listen == "" {
		cfg.Listen = defaultListen
	}
	if cfg.SocketPath == "" {
		cfg.SocketPath = defaultSocketPath
	}
	if cfg.SocketMode == "" {
		cfg.SocketMode = defaultSocketMode
	}
	applyHTTPServerDefaults(cfg)
	if cfg.PluginsDir == "" {
		cfg.PluginsDir = defaultPluginsDir
	}
	if cfg.HookTimeoutMs == 0 {
		cfg.HookTimeoutMs = defaultHookTimeoutMs
	}
	if cfg.HardCeilingMs == 0 {
		cfg.HardCeilingMs = defaultHardCeilingMs
	}
	if cfg.BodyThresholdBytes == 0 {
		cfg.BodyThresholdBytes = defaultBodyThresholdBytes
	}
	if cfg.MaxRequestBodyBytes == 0 {
		cfg.MaxRequestBodyBytes = defaultMaxRequestBodyBytes
	}
	if cfg.PluginPoolSize == 0 {
		cfg.PluginPoolSize = defaultPluginPoolSize
	}
	if cfg.FailPolicy == "" {
		cfg.FailPolicy = defaultFailPolicy
	}
	if cfg.PatchPolicy == "" {
		cfg.PatchPolicy = defaultPatchPolicy
	}
	if cfg.Routes == nil {
		cfg.Routes = []Route{}
	}
	applyForwardDefaults(cfg)
	if cfg.Proxy == nil {
		cfg.Proxy = &ProxyConfig{}
	}

	for i := range cfg.Routes {
		if cfg.Routes[i].FailPolicy == "" {
			cfg.Routes[i].FailPolicy = cfg.FailPolicy
		}
		if cfg.Routes[i].PatchPolicy == "" {
			cfg.Routes[i].PatchPolicy = cfg.PatchPolicy
		}
	}
}

func applyForwardDefaults(cfg *Config) {
	if cfg.Forward == nil {
		cfg.Forward = &ForwardConfig{}
	}
	if cfg.Forward.BlockPrivateNetworks == nil {
		blockPrivate := true
		cfg.Forward.BlockPrivateNetworks = &blockPrivate
	}
	if len(cfg.Forward.AllowedSchemes) == 0 {
		cfg.Forward.AllowedSchemes = []string{"http", "https"}
	}
}

func applyHTTPServerDefaults(cfg *Config) {
	if cfg.HTTPServer == nil {
		cfg.HTTPServer = &HTTPServerConfig{}
	}
	if cfg.HTTPServer.ReadHeaderTimeoutMs == 0 {
		cfg.HTTPServer.ReadHeaderTimeoutMs = defaultReadHeaderTimeoutMs
	}
	if cfg.HTTPServer.ReadTimeoutMs == 0 {
		cfg.HTTPServer.ReadTimeoutMs = defaultReadTimeoutMs
	}
	if cfg.HTTPServer.WriteTimeoutMs == 0 {
		cfg.HTTPServer.WriteTimeoutMs = defaultWriteTimeoutMs
	}
	if cfg.HTTPServer.IdleTimeoutMs == 0 {
		cfg.HTTPServer.IdleTimeoutMs = defaultIdleTimeoutMs
	}
}

func validate(cfg *Config) error {
	var errs []error

	errs = append(errs, validateFailPolicy(cfg.FailPolicy, "failPolicy")...)
	errs = append(errs, validatePatchPolicy(cfg.PatchPolicy, "patchPolicy")...)
	errs = append(errs, validateTimeouts(cfg.HookTimeoutMs, cfg.HardCeilingMs)...)

	if cfg.BodyThresholdBytes <= 0 {
		errs = append(errs, errors.New("bodyThresholdBytes must be positive"))
	}
	if cfg.MaxRequestBodyBytes <= 0 {
		errs = append(errs, errors.New("maxRequestBodyBytes must be positive"))
	}
	if cfg.PluginPoolSize <= 0 {
		errs = append(errs, errors.New("pluginPoolSize must be positive"))
	}

	errs = append(errs, validateRoutes(cfg.Routes)...)
	errs = append(errs, validateForward(cfg.Forward)...)
	errs = append(errs, validateCORS(cfg.CORS)...)
	errs = append(errs, validateHTTPServer(cfg.HTTPServer)...)
	errs = append(errs, validateSocketMode(cfg.SocketMode)...)

	return joinErrors(errs)
}

func validateHTTPServer(httpServer *HTTPServerConfig) []error {
	if httpServer == nil {
		return nil
	}

	var errs []error
	if httpServer.ReadHeaderTimeoutMs <= 0 {
		errs = append(errs, errors.New("httpServer.readHeaderTimeoutMs must be positive"))
	}
	if httpServer.ReadTimeoutMs <= 0 {
		errs = append(errs, errors.New("httpServer.readTimeoutMs must be positive"))
	}
	if httpServer.WriteTimeoutMs <= 0 {
		errs = append(errs, errors.New("httpServer.writeTimeoutMs must be positive"))
	}
	if httpServer.IdleTimeoutMs <= 0 {
		errs = append(errs, errors.New("httpServer.idleTimeoutMs must be positive"))
	}
	return errs
}

func validateSocketMode(rawMode string) []error {
	if _, err := ParseSocketFileMode(rawMode); err != nil {
		return []error{fmt.Errorf("socketMode: %w", err)}
	}
	return nil
}

// ParseSocketFileMode parses an octal socketMode string (e.g. "0600") into permission bits.
// World (other) access bits must be zero so the socket is not world-accessible.
func ParseSocketFileMode(rawMode string) (os.FileMode, error) {
	parsed, err := strconv.ParseUint(strings.TrimSpace(rawMode), 8, 32)
	if err != nil {
		return 0, fmt.Errorf("must be octal (e.g. %q)", defaultSocketMode)
	}

	mode := os.FileMode(parsed)
	if mode&0o007 != 0 {
		return 0, errors.New("must not grant access to others (world bits must be 0)")
	}
	return mode, nil
}

func validateForward(forward *ForwardConfig) []error {
	if forward == nil {
		return nil
	}

	var errs []error
	for index, host := range forward.AllowedHosts {
		if strings.TrimSpace(host) == "" {
			errs = append(errs, fmt.Errorf("forward.allowedHosts[%d] must not be empty", index))
		}
	}
	for index, scheme := range forward.AllowedSchemes {
		normalized := strings.ToLower(strings.TrimSpace(scheme))
		if normalized != "http" && normalized != "https" {
			errs = append(errs, fmt.Errorf("forward.allowedSchemes[%d] must be http or https", index))
		}
	}
	return errs
}

func validateCORS(cors *CORSConfig) []error {
	if cors == nil || len(cors.AllowedOrigins) == 0 {
		return nil
	}

	var errs []error
	for index, origin := range cors.AllowedOrigins {
		if strings.TrimSpace(origin) == "" {
			errs = append(errs, fmt.Errorf("cors.allowedOrigins[%d] must not be empty", index))
		}
	}

	if corsAllowsWildcard(cors.AllowedOrigins) && corsAllowCredentials(cors) {
		errs = append(errs, errors.New(`cors.allowCredentials cannot be true when allowedOrigins includes "*"`))
	}

	return errs
}

func corsAllowsWildcard(origins []string) bool {
	for _, origin := range origins {
		if origin == "*" {
			return true
		}
	}
	return false
}

func corsAllowCredentials(cors *CORSConfig) bool {
	if cors.AllowCredentials == nil {
		return true
	}
	return *cors.AllowCredentials
}

func validateTimeouts(hookTimeoutMs, hardCeilingMs int) []error {
	var errs []error

	if hookTimeoutMs <= 0 {
		errs = append(errs, errors.New("hookTimeoutMs must be positive"))
	}
	if hardCeilingMs <= 0 {
		errs = append(errs, errors.New("hardCeilingMs must be positive"))
	}
	if hookTimeoutMs > 0 && hardCeilingMs > 0 && hookTimeoutMs > hardCeilingMs {
		errs = append(errs, errors.New("hookTimeoutMs must not exceed hardCeilingMs"))
	}

	return errs
}

func validateRoutes(routes []Route) []error {
	var errs []error

	for i, route := range routes {
		prefix := fmt.Sprintf("routes[%d]", i)
		errs = append(errs, validateRoute(route, prefix)...)
	}

	return errs
}

func validateRoute(route Route, prefix string) []error {
	var errs []error

	if strings.TrimSpace(route.Path) == "" {
		errs = append(errs, fmt.Errorf("%s.path is required", prefix))
	} else if !strings.HasPrefix(route.Path, "/") {
		errs = append(errs, fmt.Errorf("%s.path must start with /", prefix))
	}

	if strings.TrimSpace(route.Upstream) == "" {
		errs = append(errs, fmt.Errorf("%s.upstream is required", prefix))
	} else if _, err := url.Parse(route.Upstream); err != nil {
		errs = append(errs, fmt.Errorf("%s.upstream is invalid: %w", prefix, err))
	}

	errs = append(errs, validateFailPolicy(route.FailPolicy, prefix+".failPolicy")...)
	errs = append(errs, validatePatchPolicy(route.PatchPolicy, prefix+".patchPolicy")...)

	return errs
}

func validatePatchPolicy(policy PatchPolicy, field string) []error {
	if policy != PatchPolicyStrip && policy != PatchPolicyStrict {
		return []error{fmt.Errorf("%s must be %q or %q", field, PatchPolicyStrip, PatchPolicyStrict)}
	}
	return nil
}

func validateFailPolicy(policy FailPolicy, field string) []error {
	if policy != FailPolicyClosed && policy != FailPolicyOpen {
		return []error{fmt.Errorf("%s must be %q or %q", field, FailPolicyClosed, FailPolicyOpen)}
	}
	return nil
}

func joinErrors(errs []error) error {
	var combined []string
	for _, err := range errs {
		if err != nil {
			combined = append(combined, err.Error())
		}
	}
	if len(combined) == 0 {
		return nil
	}
	return errors.New(strings.Join(combined, "; "))
}
