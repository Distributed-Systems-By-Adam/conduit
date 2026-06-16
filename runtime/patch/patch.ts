/**
 * Context diff/patch engine (runtime IPC contract)
 *
 * PURPOSE
 * This module defines the only supported way to transfer mutated execution
 * context from isolated plugin workers back to the host runtime.
 *
 * Plugin hooks execute against a cloned ContextSnapshot. After execution,
 * we must transmit only the minimal delta required to update the parent
 * context.
 *
 * Sending full snapshots is intentionally avoided due to:
 * - large request/response bodies (potentially MB-scale)
 * - worker → host serialization overhead
 * - unnecessary bandwidth for unchanged fields
 *
 * DESIGN GOAL
 * Produce a deterministic, minimal, and loss-aware patch representation
 * that can be safely applied to reconstruct the mutated context.
 *
 * PATCH MODEL
 * The patch is a partial ContextSnapshot with the following semantics:
 *
 * - Omitted fields → unchanged
 * - Explicit fields → overwritten with mutated value
 * - Missing object keys → represented as `null` (tombstone / deletion)
 *
 * IMPORTANT INVARIANTS
 * - Patch is shallow at section level (request/response/state/user)
 * - Only explicitly diffed fields are included
 * - Equality is structural but intentionally shallow for performance
 * - Body fields are treated as opaque values (no deep diffing)
 *
 * NOTE ON DELETIONS
 * `null` is used to represent key deletion inside record-like objects.
 * This is required because omission alone cannot distinguish:
 * - "unchanged"
 * - "deleted"
 *
 * SAFETY MODEL
 * This diff is loss-aware but deterministic. It does NOT attempt to:
 * - deep diff nested objects beyond shallow record fields
 * - normalize or validate payload correctness
 * - preserve prototype/class information
 */
import type { ContextSnapshot } from "../shared/types.ts";

type PlainRecord = Record<string, unknown>;

export function deepClone<T>(value: T): T {
  return structuredClone(value);
}

/**
 * Computes a ctxPatch describing changes from original to mutated per note §6.1.
 *
 * Patch semantics:
 * - unchanged fields are omitted
 * - changed fields are set to the mutated value
 * - deleted keys in map/plain-record fields are encoded as null
 */
export function computePatch(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
): ContextSnapshot {
  const patch: ContextSnapshot = {};

  const request = diffRequest(
    toSnapshotRecord(original.request),
    toSnapshotRecord(mutated.request),
  );
  if (request) patch.request = request;

  const response = diffResponse(
    toSnapshotRecord(original.response),
    toSnapshotRecord(mutated.response),
  );
  if (response) patch.response = response;

  const state = diffRecord(
    toSnapshotRecord(original.state),
    toSnapshotRecord(mutated.state),
  );
  if (state) patch.state = state;

  const user = diffRecord(
    toSnapshotRecord(original.user),
    toSnapshotRecord(mutated.user),
  );
  if (user) patch.user = user;

  return patch;
}

// ---- Section differs --------------------------------------------------------

function diffRequest(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
): ContextSnapshot | undefined {
  return diffSection(original, mutated, {
    scalars: ["method", "path", "bodyRef", "bodySize", "contentType"],
    stringMaps: ["headers", "query"],
    bodies: ["body"],
  });
}

function diffResponse(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
): ContextSnapshot | undefined {
  return diffSection(original, mutated, {
    scalars: ["status", "bodyRef", "bodySize", "contentType"],
    stringMaps: ["headers"],
    bodies: ["body"],
  });
}

interface SectionRules {
  scalars: string[];
  stringMaps: string[];
  bodies: string[];
}

function diffSection(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
  { scalars, stringMaps, bodies }: SectionRules,
): ContextSnapshot | undefined {
  const patch: ContextSnapshot = {};

  for (const key of scalars) {
    if (!Object.is(original[key], mutated[key])) {
      patch[key] = mutated[key];
    }
  }

  for (const key of stringMaps) {
    const diff = diffStringMap(toStringMap(original[key]), toStringMap(mutated[key]));
    if (diff) patch[key] = diff;
  }

  for (const key of bodies) {
    // Body values use the same record-level equality semantics as other values.
    if (!areRecordValuesEqual(original[key], mutated[key])) {
      patch[key] = mutated[key];
    }
  }

  return nonEmpty(patch);
}

function diffRecord(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
): ContextSnapshot | undefined {
  const patch: ContextSnapshot = {};
  const keys = new Set([...Object.keys(original), ...Object.keys(mutated)]);

  for (const key of keys) {
    if (areRecordValuesEqual(original[key], mutated[key])) continue;
    patch[key] = hasOwnKey(mutated, key) ? mutated[key] : null;
  }

  return nonEmpty(patch);
}

function diffStringMap(
  original: Record<string, string>,
  mutated: Record<string, string>,
): Record<string, string | null> | undefined {
  const patch: Record<string, string | null> = {};
  const keys = new Set([...Object.keys(original), ...Object.keys(mutated)]);

  for (const key of keys) {
    if (original[key] !== mutated[key]) {
      patch[key] = hasOwnKey(mutated, key) ? mutated[key] : null;
    }
  }

  return nonEmpty(patch);
}

// ---- Helpers ----------------------------------------------------------------

function areRecordValuesEqual(left: unknown, right: unknown): boolean {
  if (Object.is(left, right)) return true;
  if (!isPlainRecord(left) || !isPlainRecord(right)) return false;

  const leftKeys = Object.keys(left);
  if (leftKeys.length !== Object.keys(right).length) return false;

  return leftKeys.every((k) => k in right && Object.is(left[k], right[k]));
}

function isPlainRecord(value: unknown): value is PlainRecord {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function toSnapshotRecord(value: unknown): ContextSnapshot {
  // Non-plain-record inputs are normalized to empty records to keep diffing
  // total and avoid throwing inside the runtime hot path.
  return isPlainRecord(value) ? (value as ContextSnapshot) : {};
}

function hasOwnKey(record: object, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(record, key);
}

function toStringMap(value: unknown): Record<string, string> {
  const result: Record<string, string> = {};
  for (const [key, item] of Object.entries(toSnapshotRecord(value))) {
    if (typeof item === "string") result[key] = item;
  }
  return result;
}

function nonEmpty<T extends object>(obj: T): T | undefined {
  return Object.keys(obj).length > 0 ? obj : undefined;
}