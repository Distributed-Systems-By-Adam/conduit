/**
 * Patch ACL filter — sole policy enforcement layer in the Deno runtime.
 *
 * Strips ctxPatch sections not declared in the plugin policy and emits
 * structured violations for observability. Go trusts the filtered patch.
 */
import type {
  ContextSnapshot,
  PatchViolation,
  PluginPolicy,
  WritableSection,
} from "../shared/types.ts";

const PATCH_SECTIONS: WritableSection[] = [
  "request",
  "response",
  "state",
  "user",
];

export interface AclFilterResult {
  cleanPatch: ContextSnapshot;
  violations: PatchViolation[];
}

/** Strips undeclared patch sections and records one violation per section. */
export function filterPatchByPolicy(
  pluginId: string,
  policy: PluginPolicy,
  rawPatch: ContextSnapshot,
): AclFilterResult {
  const allowedSections = new Set(policy.writes);
  const cleanPatch: ContextSnapshot = {};
  const violations: PatchViolation[] = [];

  for (const section of PATCH_SECTIONS) {
    if (!(section in rawPatch)) continue;

    if (allowedSections.has(section)) {
      cleanPatch[section] = rawPatch[section];
      continue;
    }

    violations.push({
      pluginId,
      section,
      action: "strip",
      reason: "undeclared_write",
    });
  }

  return { cleanPatch, violations };
}
