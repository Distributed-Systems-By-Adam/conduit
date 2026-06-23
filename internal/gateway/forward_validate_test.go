package gateway

import (
	"net/netip"
	"net/url"
	"testing"

	"conduit/internal/config"
)

func TestValidateForwardTargetBlocksPrivateNetworks(t *testing.T) {
	forwardCfg := testForwardConfig(true, nil, nil)

	for _, target := range []string{
		"http://127.0.0.1:8080",
		"http://localhost:8080",
		"http://10.0.0.1",
		"http://192.168.1.1",
		"http://169.254.169.254",
	} {
		parsed, err := url.Parse(target)
		if err != nil {
			t.Fatalf("url.Parse(%q) error = %v", target, err)
		}
		if err := validateForwardTarget(parsed, forwardCfg); err == nil {
			t.Errorf("validateForwardTarget(%q) expected error", target)
		}
	}
}

func TestValidateForwardTargetAllowsPublicHost(t *testing.T) {
	forwardCfg := testForwardConfig(true, nil, nil)
	parsed, err := url.Parse("https://api.example.com/v1")
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	if err := validateForwardTarget(parsed, forwardCfg); err != nil {
		t.Errorf("validateForwardTarget() error = %v", err)
	}
}

func TestValidateForwardTargetEnforcesHostAllowlist(t *testing.T) {
	forwardCfg := testForwardConfig(false, []string{"api.example.com", ".trusted.example"}, nil)

	allowed, err := url.Parse("http://api.example.com")
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	if err := validateForwardTarget(allowed, forwardCfg); err != nil {
		t.Errorf("validateForwardTarget(allowed) error = %v", err)
	}

	suffixAllowed, err := url.Parse("http://edge.trusted.example")
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	if err := validateForwardTarget(suffixAllowed, forwardCfg); err != nil {
		t.Errorf("validateForwardTarget(suffixAllowed) error = %v", err)
	}

	denied, err := url.Parse("http://evil.example.com")
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	if err := validateForwardTarget(denied, forwardCfg); err == nil {
		t.Fatal("validateForwardTarget(denied) expected error")
	}
}

func TestValidateForwardTargetRejectsDisallowedScheme(t *testing.T) {
	forwardCfg := testForwardConfig(false, nil, []string{"http"})
	parsed, err := url.Parse("ftp://api.example.com")
	if err != nil {
		t.Fatalf("url.Parse() error = %v", err)
	}
	if err := validateForwardTarget(parsed, forwardCfg); err == nil {
		t.Fatal("validateForwardTarget() expected scheme error")
	}
}

func TestMatchedRouteFromForwardRejectsUserinfo(t *testing.T) {
	_, err := matchedRouteFromForward(
		"http://user:pass@api.example.com",
		config.Route{},
		testForwardConfig(false, nil, nil),
	)
	if err == nil {
		t.Fatal("matchedRouteFromForward() expected error for userinfo")
	}
}

func TestIsRestrictedNetworkHost(t *testing.T) {
	restricted := []string{"127.0.0.1", "localhost", "10.1.2.3", "::1"}
	for _, host := range restricted {
		if !isRestrictedNetworkHost(host) {
			t.Errorf("isRestrictedNetworkHost(%q) = false, want true", host)
		}
	}

	if isRestrictedNetworkHost("api.example.com") {
		t.Error("isRestrictedNetworkHost(api.example.com) = true, want false")
	}
	if isRestrictedNetworkHost(netip.MustParseAddr("8.8.8.8").String()) {
		t.Error("isRestrictedNetworkHost(8.8.8.8) = true, want false")
	}
}

func testForwardConfig(
	blockPrivate bool,
	allowedHosts []string,
	allowedSchemes []string,
) *config.ForwardConfig {
	if allowedSchemes == nil {
		allowedSchemes = []string{"http", "https"}
	}
	return &config.ForwardConfig{
		AllowedHosts:         allowedHosts,
		AllowedSchemes:       allowedSchemes,
		BlockPrivateNetworks: &blockPrivate,
	}
}
