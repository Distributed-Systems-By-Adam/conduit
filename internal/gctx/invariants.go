package gctx

import (
	"encoding/json"

	"conduit/internal/ipc"
)

// InvariantMeta carries hook-scoped context for invariant evaluation.
type InvariantMeta struct {
	Hook                  ipc.HookName
	PluginID              string
	ResponseStatusChanged bool
}

// PreviewPatch returns the ctx that would result from applying patch, without mutating ctx.
func PreviewPatch(ctx map[string]any, patch map[string]any) map[string]any {
	preview := deepCopyMap(ctx)
	ApplyPatch(preview, patch)
	return preview
}

// CheckInvariants evaluates structural rules against current ctx and/or previewed result.
func CheckInvariants(ctx, preview map[string]any, meta InvariantMeta) []ipc.PatchViolation {
	var violations []ipc.PatchViolation

	if !sectionsEqual(ctx, preview, "request") {
		violations = append(violations, invariantViolation(meta.PluginID, ipc.SectionRequest))
	}
	if meta.Hook != ipc.HookBeforeRequest && !sectionsEqual(ctx, preview, "user") {
		violations = append(violations, invariantViolation(meta.PluginID, ipc.SectionUser))
	}
	if responseStatusChanged(ctx, preview) && meta.ResponseStatusChanged {
		violations = append(violations, statusInvariantViolation(meta.PluginID))
	}

	return violations
}

// ResponseStatusWouldChange reports whether preview alters response.status from ctx.
func ResponseStatusWouldChange(ctx, preview map[string]any) bool {
	return responseStatusChanged(ctx, preview)
}

func invariantViolation(pluginID string, section ipc.WritableSection) ipc.PatchViolation {
	return ipc.PatchViolation{
		PluginID: pluginID,
		Section:  section,
		Action:   ipc.ViolationActionReject,
		Reason:   ipc.ReasonInvariantFailed,
	}
}

func statusInvariantViolation(pluginID string) ipc.PatchViolation {
	return ipc.PatchViolation{
		PluginID: pluginID,
		Section:  ipc.SectionResponse,
		Action:   ipc.ViolationActionReject,
		Reason:   ipc.ReasonInvariantFailed,
	}
}

func responseStatusChanged(ctx, preview map[string]any) bool {
	current := responseStatus(ctx)
	next := responseStatus(preview)
	return next != 0 && next != current
}

func responseStatus(ctx map[string]any) int {
	response, ok := ctx["response"].(map[string]any)
	if !ok {
		return 0
	}
	return intFromAny(response["status"])
}

func sectionsEqual(ctx, preview map[string]any, key string) bool {
	left, _ := json.Marshal(ctx[key])
	right, _ := json.Marshal(preview[key])
	return string(left) == string(right)
}

func intFromAny(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	default:
		return 0
	}
}

func deepCopyMap(source map[string]any) map[string]any {
	if source == nil {
		return map[string]any{}
	}
	payload, err := json.Marshal(source)
	if err != nil {
		return map[string]any{}
	}
	copied := map[string]any{}
	if err := json.Unmarshal(payload, &copied); err != nil {
		return map[string]any{}
	}
	return copied
}
