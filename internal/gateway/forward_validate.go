package gateway

import (
	"net/netip"
	"net/url"
	"strings"

	"conduit/internal/config"
)

var (
	errForwardSchemeNotAllowed = pipelineError("forward target scheme is not allowed")
	errForwardHostNotAllowed   = pipelineError("forward target host is not allowed")
	errForwardPrivateNetwork   = pipelineError("forward target resolves to a private or link-local network")
)

func validateForwardTarget(parsed *url.URL, forwardCfg *config.ForwardConfig) error {
	forwardCfg = forwardConfigOrDefault(forwardCfg)
	if parsed.User != nil {
		return errInvalidForwardTarget
	}
	if err := validateForwardScheme(parsed.Scheme, forwardCfg); err != nil {
		return err
	}
	host := parsed.Hostname()
	if err := validateForwardHost(host, forwardCfg); err != nil {
		return err
	}
	return nil
}

func validateForwardScheme(scheme string, forwardCfg *config.ForwardConfig) error {
	normalized := strings.ToLower(strings.TrimSpace(scheme))
	for _, allowed := range forwardCfg.AllowedSchemes {
		if normalized == strings.ToLower(strings.TrimSpace(allowed)) {
			return nil
		}
	}
	return errForwardSchemeNotAllowed
}

func validateForwardHost(host string, forwardCfg *config.ForwardConfig) error {
	if host == "" {
		return errInvalidForwardTarget
	}
	if forwardCfg.BlockPrivateNetworks != nil && *forwardCfg.BlockPrivateNetworks {
		if isRestrictedNetworkHost(host) {
			return errForwardPrivateNetwork
		}
	}
	if len(forwardCfg.AllowedHosts) == 0 {
		return nil
	}
	if hostMatchesAllowlist(host, forwardCfg.AllowedHosts) {
		return nil
	}
	return errForwardHostNotAllowed
}

func isRestrictedNetworkHost(host string) bool {
	lowerHost := strings.ToLower(strings.TrimSpace(host))
	if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".localhost") {
		return true
	}

	ipAddress, err := netip.ParseAddr(lowerHost)
	if err != nil {
		return false
	}
	return ipAddress.IsLoopback() ||
		ipAddress.IsPrivate() ||
		ipAddress.IsLinkLocalUnicast() ||
		ipAddress.IsLinkLocalMulticast() ||
		ipAddress.IsUnspecified()
}

func hostMatchesAllowlist(host string, allowedHosts []string) bool {
	normalizedHost := strings.ToLower(strings.TrimSpace(host))
	for _, allowed := range allowedHosts {
		pattern := strings.ToLower(strings.TrimSpace(allowed))
		if pattern == "" {
			continue
		}
		if pattern == "*" || pattern == normalizedHost {
			return true
		}
		if strings.HasPrefix(pattern, ".") && strings.HasSuffix(normalizedHost, pattern) {
			return true
		}
	}
	return false
}

func forwardConfigOrDefault(forwardCfg *config.ForwardConfig) *config.ForwardConfig {
	if forwardCfg != nil {
		return forwardCfg
	}
	defaultCfg := &config.Config{}
	config.ApplyDefaults(defaultCfg)
	return defaultCfg.Forward
}