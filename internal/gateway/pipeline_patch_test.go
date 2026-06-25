package gateway

import (
	"log/slog"
	"testing"

	"conduit/internal/config"
	"conduit/internal/gctx"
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

func TestCommitHookPatchInvariantPreservesCtx(t *testing.T) {
	pipeline := &Pipeline{
		cfg:    &config.Config{PatchPolicy: config.PatchPolicyStrip},
		logger: slog.Default(),
	}
	ctxMap := map[string]any{
		"request": map[string]any{"path": "/api"},
		"state":   map[string]any{"count": float64(1)},
	}

	decision := pipeline.commitHookPatch(
		ctxMap,
		&ipc.HookOutput{
			CtxPatch: map[string]any{
				"request": map[string]any{"path": "/mutated"},
			},
		},
		ipc.HookBeforeRequest,
		"001-test",
		nil,
		&hookChainState{},
	)

	if decision.reject != nil {
		t.Fatal("strip mode should not reject on invariant failure")
	}
	request := ctxMap["request"].(map[string]any)
	if request["path"] != "/api" {
		t.Errorf("ctx request.path = %v, want unchanged /api", request["path"])
	}
}

func TestCommitHookPatchStrictModeRejectsOnViolation(t *testing.T) {
	pipeline := &Pipeline{
		cfg:    &config.Config{PatchPolicy: config.PatchPolicyStrict},
		logger: slog.Default(),
	}
	ctxMap := map[string]any{"state": map[string]any{}}

	decision := pipeline.commitHookPatch(
		ctxMap,
		&ipc.HookOutput{
			CtxPatch: map[string]any{},
			Violations: []ipc.PatchViolation{{
				PluginID: "001-test",
				Section:  ipc.SectionUser,
				Action:   ipc.ViolationActionStrip,
				Reason:   ipc.ReasonUndeclaredWrite,
			}},
		},
		ipc.HookBeforeRequest,
		"001-test",
		nil,
		&hookChainState{},
	)

	if decision.reject == nil {
		t.Fatal("strict mode should reject when violations are present")
	}
	if decision.reject.Status != patchPolicyRejectStatus {
		t.Errorf("reject status = %d, want %d", decision.reject.Status, patchPolicyRejectStatus)
	}
}

func TestCommitHookPatchAppliesDenoCleanPatchWithoutReACL(t *testing.T) {
	pipeline := &Pipeline{
		cfg:    &config.Config{PatchPolicy: config.PatchPolicyStrip},
		logger: slog.Default(),
	}
	ctxMap := map[string]any{
		"state": map[string]any{},
		"user":  map[string]any{"id": "original"},
	}

	decision := pipeline.commitHookPatch(
		ctxMap,
		&ipc.HookOutput{
			CtxPatch: map[string]any{
				"state": map[string]any{"ok": true},
			},
			Violations: []ipc.PatchViolation{{
				PluginID: "001-test",
				Section:  ipc.SectionUser,
				Action:   ipc.ViolationActionStrip,
				Reason:   ipc.ReasonUndeclaredWrite,
			}},
		},
		ipc.HookBeforeRequest,
		"001-test",
		nil,
		&hookChainState{},
	)

	if decision.reject != nil {
		t.Fatalf("unexpected reject: %+v", decision.reject)
	}
	state := ctxMap["state"].(map[string]any)
	if state["ok"] != true {
		t.Errorf("state ok = %v, want true", state["ok"])
	}
	user := ctxMap["user"].(map[string]any)
	if user["id"] != "original" {
		t.Errorf("user id = %v, want original (Deno stripped user from cleanPatch)", user["id"])
	}
}

func TestCollectPatchViolationsIncludesPreCommitInvariants(t *testing.T) {
	ctxMap := map[string]any{
		"request": map[string]any{"path": "/api"},
	}
	patch := map[string]any{
		"request": map[string]any{"path": "/changed"},
	}

	violations := collectPatchViolations(
		ctxMap,
		patch,
		nil,
		ipc.HookBeforeRequest,
		"001-test",
		&hookChainState{},
	)

	if len(violations) != 1 {
		t.Fatalf("violations len = %d, want 1", len(violations))
	}
	if violations[0].Reason != ipc.ReasonInvariantFailed {
		t.Errorf("reason = %q, want invariant_failed", violations[0].Reason)
	}

	preview := gctx.PreviewPatch(ctxMap, patch)
	if path := preview["request"].(map[string]any)["path"]; path != "/changed" {
		t.Errorf("preview path = %v, want /changed", path)
	}
	if path := ctxMap["request"].(map[string]any)["path"]; path != "/api" {
		t.Errorf("ctx path mutated = %v, want /api", path)
	}
}
