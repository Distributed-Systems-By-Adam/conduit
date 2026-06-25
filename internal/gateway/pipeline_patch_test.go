package gateway

import (
	"testing"

	"conduit/internal/config"
	"conduit/internal/ipc"
)

func TestResolvePatchPolicyInheritsGlobal(t *testing.T) {
	cfg := &config.Config{PatchPolicy: config.PatchPolicyStrict}
	route := &config.Route{PatchPolicy: config.PatchPolicyStrip}

	if got := resolvePatchPolicy(cfg, nil); got != config.PatchPolicyStrict {
		t.Errorf("global policy = %q, want strict", got)
	}
	if got := resolvePatchPolicy(cfg, route); got != config.PatchPolicyStrip {
		t.Errorf("route policy = %q, want strip", got)
	}
}

func TestSafetyCheckPatchRejectsUnknownSection(t *testing.T) {
	violations := safetyCheckPatch("001-test", map[string]any{
		"config": map[string]any{"listen": ":8080"},
	})
	if len(violations) != 1 {
		t.Fatalf("violations len = %d, want 1", len(violations))
	}
	if violations[0].Reason != ipc.ReasonSafetyReject {
		t.Errorf("reason = %q, want safety_reject", violations[0].Reason)
	}
}

func TestHasBlockingViolationInvariantFailed(t *testing.T) {
	violations := []ipc.PatchViolation{{
		Reason: ipc.ReasonInvariantFailed,
	}}
	if !hasBlockingViolation(violations) {
		t.Fatal("expected blocking violation for invariant_failed")
	}
}

func TestHasBlockingViolationUndeclaredWriteNotBlocking(t *testing.T) {
	violations := []ipc.PatchViolation{{
		Reason: ipc.ReasonUndeclaredWrite,
		Action: ipc.ViolationActionStrip,
	}}
	if hasBlockingViolation(violations) {
		t.Fatal("undeclared_write strip should not block apply in strip mode")
	}
}
