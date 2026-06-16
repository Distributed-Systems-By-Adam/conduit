import type { ContextSnapshot } from "./types.ts";

/** Deep-clones a JSON-serializable value. */
export function deepClone<T>(value: T): T {
  return structuredClone(value);
}

/** Computes a ctxPatch describing changes from original to mutated per note §6.1. */
export function computePatch(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
): ContextSnapshot {
  const patch: ContextSnapshot = {};

  const requestPatch = diffRequestSection(
    asRecord(original.request),
    asRecord(mutated.request),
  );
  if (requestPatch) {
    patch.request = requestPatch;
  }

  const responsePatch = diffResponseSection(
    asRecord(original.response),
    asRecord(mutated.response),
  );
  if (responsePatch) {
    patch.response = responsePatch;
  }

  const statePatch = diffRecordSection(
    asRecord(original.state),
    asRecord(mutated.state),
  );
  if (statePatch) {
    patch.state = statePatch;
  }

  const userPatch = diffRecordSection(
    asRecord(original.user),
    asRecord(mutated.user),
  );
  if (userPatch) {
    patch.user = userPatch;
  }

  return patch;
}

function diffRequestSection(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
): ContextSnapshot | undefined {
  return diffObjectSection(original, mutated, {
    scalarKeys: ["method", "path", "bodyRef", "bodySize", "contentType"],
    stringMapKeys: ["headers", "query"],
    bodyKey: "body",
  });
}

function diffResponseSection(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
): ContextSnapshot | undefined {
  return diffObjectSection(original, mutated, {
    scalarKeys: ["status", "bodyRef", "bodySize", "contentType"],
    stringMapKeys: ["headers"],
    bodyKey: "body",
  });
}

interface ObjectSectionRules {
  scalarKeys: string[];
  stringMapKeys: string[];
  bodyKey: string;
}

function diffObjectSection(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
  rules: ObjectSectionRules,
): ContextSnapshot | undefined {
  const patch: ContextSnapshot = {};

  for (const key of rules.scalarKeys) {
    if (!valuesEqual(original[key], mutated[key])) {
      patch[key] = mutated[key];
    }
  }

  for (const key of rules.stringMapKeys) {
    const mapPatch = diffStringMap(
      asStringMap(original[key]),
      asStringMap(mutated[key]),
    );
    if (mapPatch) {
      patch[key] = mapPatch;
    }
  }

  if (!valuesEqual(original[rules.bodyKey], mutated[rules.bodyKey])) {
    patch[rules.bodyKey] = mutated[rules.bodyKey];
  }

  return Object.keys(patch).length > 0 ? patch : undefined;
}

function diffRecordSection(
  original: ContextSnapshot,
  mutated: ContextSnapshot,
): ContextSnapshot | undefined {
  const patch: ContextSnapshot = {};
  const keys = new Set([
    ...Object.keys(original),
    ...Object.keys(mutated),
  ]);

  for (const key of keys) {
    const originalValue = original[key];
    const mutatedValue = mutated[key];

    if (valuesEqual(originalValue, mutatedValue)) {
      continue;
    }

    if (!(key in mutated)) {
      patch[key] = null;
      continue;
    }

    patch[key] = Array.isArray(mutatedValue)
      ? mutatedValue
      : mutatedValue;
  }

  return Object.keys(patch).length > 0 ? patch : undefined;
}

function diffStringMap(
  original: Record<string, string>,
  mutated: Record<string, string>,
): Record<string, string | null> | undefined {
  const patch: Record<string, string | null> = {};
  const keys = new Set([...Object.keys(original), ...Object.keys(mutated)]);

  for (const key of keys) {
    const originalValue = original[key];
    const mutatedValue = mutated[key];
    if (originalValue === mutatedValue) {
      continue;
    }
    patch[key] = mutatedValue ?? null;
  }

  return Object.keys(patch).length > 0 ? patch : undefined;
}

function asRecord(value: unknown): ContextSnapshot {
  if (value && typeof value === "object" && !Array.isArray(value)) {
    return value as ContextSnapshot;
  }
  return {};
}

function asStringMap(value: unknown): Record<string, string> {
  const record = asRecord(value);
  const result: Record<string, string> = {};
  for (const [key, item] of Object.entries(record)) {
    if (typeof item === "string") {
      result[key] = item;
    }
  }
  return result;
}

function valuesEqual(left: unknown, right: unknown): boolean {
  return JSON.stringify(left) === JSON.stringify(right);
}
