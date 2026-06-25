package gateway

import (
	"log/slog"

	"conduit/internal/config"
	"conduit/internal/gctx"
	"conduit/internal/ipc"
)

const patchPolicyRejectStatus = 403

type hookChainState struct {
	responseStatusChanged bool
}

type patchCommitDecision struct {
	reject *ipc.RejectInfo
}

func resolvePatchPolicy(cfg *config.Config, route *config.Route) config.PatchPolicy {
	if route != nil && route.PatchPolicy != "" {
		return route.PatchPolicy
	}
	return cfg.PatchPolicy
}

func (pipeline *Pipeline) commitHookPatch(
	ctxMap map[string]any,
	output *ipc.HookOutput,
	hook ipc.HookName,
	pluginID string,
	route *config.Route,
	chainState *hookChainState,
) patchCommitDecision {
	patch := output.CtxPatch
	if patch == nil {
		patch = map[string]any{}
	}

	violations := collectPatchViolations(ctxMap, patch, output.Violations, hook, pluginID, chainState)
	pipeline.logTamperSignals(pluginID, patch, output.Violations)
	policy := resolvePatchPolicy(pipeline.cfg, route)
	pipeline.logPatchViolations(violations)

	if policy == config.PatchPolicyStrict && len(violations) > 0 {
		return patchCommitDecision{reject: patchPolicyRejectInfo()}
	}
	if hasBlockingViolation(violations) {
		return patchCommitDecision{}
	}

	before := gctx.PreviewPatch(ctxMap, map[string]any{})
	gctx.ApplyPatch(ctxMap, patch)
	if gctx.ResponseStatusWouldChange(before, ctxMap) {
		chainState.responseStatusChanged = true
	}
	return patchCommitDecision{}
}

func collectPatchViolations(
	ctxMap map[string]any,
	patch map[string]any,
	denoViolations []ipc.PatchViolation,
	hook ipc.HookName,
	pluginID string,
	chainState *hookChainState,
) []ipc.PatchViolation {
	violations := append([]ipc.PatchViolation{}, denoViolations...)
	violations = append(violations, safetyCheckPatch(pluginID, patch)...)

	preview := gctx.PreviewPatch(ctxMap, patch)
	meta := gctx.InvariantMeta{
		Hook:                  hook,
		PluginID:              pluginID,
		ResponseStatusChanged: chainState.responseStatusChanged,
	}
	return append(violations, gctx.CheckInvariants(ctxMap, preview, meta)...)
}

func hasBlockingViolation(violations []ipc.PatchViolation) bool {
	for _, violation := range violations {
		if violation.Reason == ipc.ReasonInvariantFailed || violation.Reason == ipc.ReasonSafetyReject {
			return true
		}
	}
	return false
}

func safetyCheckPatch(pluginID string, patch map[string]any) []ipc.PatchViolation {
	var violations []ipc.PatchViolation
	for key, value := range patch {
		section, ok := parseWritableSection(key)
		if !ok {
			violations = append(violations, safetyViolation(pluginID, key))
			continue
		}
		if value != nil && asPatchMap(value) == nil {
			violations = append(violations, safetyViolation(pluginID, string(section)))
		}
	}
	return violations
}

func (pipeline *Pipeline) logTamperSignals(
	pluginID string,
	patch map[string]any,
	denoViolations []ipc.PatchViolation,
) {
	for _, violation := range denoViolations {
		if violation.Action != ipc.ViolationActionStrip {
			continue
		}
		if !sectionPresent(patch, violation.Section) {
			continue
		}
		pipeline.logger.Warn(
			"patch tamper signal: stripped section still present in cleanPatch",
			slog.String("pluginId", pluginID),
			slog.String("section", string(violation.Section)),
		)
	}
}

func sectionPresent(patch map[string]any, section ipc.WritableSection) bool {
	value, ok := patch[string(section)]
	if !ok || value == nil {
		return false
	}
	sectionMap := asPatchMap(value)
	return len(sectionMap) > 0
}

func parseWritableSection(key string) (ipc.WritableSection, bool) {
	switch ipc.WritableSection(key) {
	case ipc.SectionRequest, ipc.SectionResponse, ipc.SectionState, ipc.SectionUser:
		return ipc.WritableSection(key), true
	default:
		return "", false
	}
}

func safetyViolation(pluginID, section string) ipc.PatchViolation {
	return ipc.PatchViolation{
		PluginID: pluginID,
		Section:  ipc.WritableSection(section),
		Action:   ipc.ViolationActionReject,
		Reason:   ipc.ReasonSafetyReject,
	}
}

func asPatchMap(value any) map[string]any {
	asMap, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return asMap
}

func patchPolicyRejectInfo() *ipc.RejectInfo {
	return &ipc.RejectInfo{
		Status:  patchPolicyRejectStatus,
		Message: "patch policy violation",
	}
}

func (pipeline *Pipeline) logPatchViolations(violations []ipc.PatchViolation) {
	for _, violation := range violations {
		pipeline.logger.Warn(
			"patch violation",
			slog.String("pluginId", violation.PluginID),
			slog.String("section", string(violation.Section)),
			slog.String("action", string(violation.Action)),
			slog.String("reason", string(violation.Reason)),
		)
	}
}
