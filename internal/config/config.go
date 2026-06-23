package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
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
)

// FailPolicy controls gateway behavior when the Deno runtime is unavailable.
type FailPolicy string

const (
	FailPolicyClosed FailPolicy = "closed"
	FailPolicyOpen   FailPolicy = "open"
)

// Route maps an incoming path pattern to an upstream service.
type Route struct {
	Path       string     `json:"path"`
	Upstream   string     `json:"upstream"`
	FailPolicy FailPolicy `json:"failPolicy,omitempty"`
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
	Listen              string      `json:"listen"`
	SocketPath          string      `json:"socketPath"`
	PluginsDir          string      `json:"pluginsDir"`
	HookTimeoutMs       int         `json:"hookTimeoutMs"`
	HardCeilingMs       int         `json:"hardCeilingMs"`
	BodyThresholdBytes  int         `json:"bodyThresholdBytes"`
	MaxRequestBodyBytes int         `json:"maxRequestBodyBytes"`
	PluginPoolSize      int         `json:"pluginPoolSize"`
	FailPolicy          FailPolicy  `json:"failPolicy"`
	CORS                *CORSConfig `json:"cors,omitempty"`
	Routes              []Route     `json:"routes"`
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
		BodyThresholdBytes: cfg.BodyThresholdBytes,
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

	applyDefaults(cfg)
	if err := validate(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

func applyDefaults(cfg *Config) {
	if cfg.Listen == "" {
		cfg.Listen = defaultListen
	}
	if cfg.SocketPath == "" {
		cfg.SocketPath = defaultSocketPath
	}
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
	if cfg.Routes == nil {
		cfg.Routes = []Route{}
	}

	for i := range cfg.Routes {
		if cfg.Routes[i].FailPolicy == "" {
			cfg.Routes[i].FailPolicy = cfg.FailPolicy
		}
	}
}

func validate(cfg *Config) error {
	var errs []error

	errs = append(errs, validateFailPolicy(cfg.FailPolicy, "failPolicy")...)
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
	errs = append(errs, validateCORS(cfg.CORS)...)

	return joinErrors(errs)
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

	return errs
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
