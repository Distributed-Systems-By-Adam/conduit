package gctx

import (
	"testing"

	"conduit/internal/ipc"
)

func TestPreviewPatchDoesNotMutateCtx(t *testing.T) {
	ctx := map[string]any{
		"state": map[string]any{"count": float64(1)},
	}
	patch := map[string]any{
		"state": map[string]any{"count": float64(2)},
	}

	preview := PreviewPatch(ctx, patch)

	state := ctx["state"].(map[string]any)
	if state["count"] != float64(1) {
		t.Fatalf("ctx mutated: count = %v, want 1", state["count"])
	}
	previewState := preview["state"].(map[string]any)
	if previewState["count"] != float64(2) {
		t.Fatalf("preview count = %v, want 2", previewState["count"])
	}
}

func TestCheckInvariantsRequestImmutable(t *testing.T) {
	ctx := map[string]any{
		"request": map[string]any{"path": "/api"},
	}
	preview := map[string]any{
		"request": map[string]any{"path": "/changed"},
	}

	violations := CheckInvariants(ctx, preview, InvariantMeta{
		Hook:     ipc.HookBeforeRequest,
		PluginID: "001-test",
	})
	if len(violations) != 1 {
		t.Fatalf("violations len = %d, want 1", len(violations))
	}
	if violations[0].Section != ipc.SectionRequest {
		t.Errorf("section = %q, want request", violations[0].Section)
	}
}

func TestCheckInvariantsUserOnlyBeforeRequest(t *testing.T) {
	ctx := map[string]any{"user": map[string]any{"id": "a"}}
	preview := map[string]any{"user": map[string]any{"id": "b"}}

	violations := CheckInvariants(ctx, preview, InvariantMeta{
		Hook:     ipc.HookAfterResponse,
		PluginID: "001-test",
	})
	if len(violations) != 1 {
		t.Fatalf("violations len = %d, want 1", len(violations))
	}
	if violations[0].Section != ipc.SectionUser {
		t.Errorf("section = %q, want user", violations[0].Section)
	}
}

func TestCheckInvariantsResponseStatusOnce(t *testing.T) {
	ctx := map[string]any{
		"response": map[string]any{"status": float64(200)},
	}
	preview := map[string]any{
		"response": map[string]any{"status": float64(201)},
	}

	violations := CheckInvariants(ctx, preview, InvariantMeta{
		Hook:                  ipc.HookAfterResponse,
		PluginID:              "001-test",
		ResponseStatusChanged: true,
	})
	if len(violations) != 1 {
		t.Fatalf("violations len = %d, want 1", len(violations))
	}
	if violations[0].Section != ipc.SectionResponse {
		t.Errorf("section = %q, want response", violations[0].Section)
	}
}
