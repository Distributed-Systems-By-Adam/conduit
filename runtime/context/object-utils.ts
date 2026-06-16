/**
 * Context object safety helpers.
 *
 * Supplies shallow record guards and recursive freezing used to keep immutable
 * request views and predictable patch-diffable object shapes.
 */
export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function asRecord(value: unknown): Record<string, unknown> {
  return isRecord(value) ? value : {};
}

export function deepFreeze<T>(value: T): T {
  if (value && typeof value === "object") {
    for (const nestedValue of Object.values(value)) {
      deepFreeze(nestedValue);
    }
    Object.freeze(value);
  }
  return value;
}

export function freezeRequest(
  request: Record<string, unknown> | undefined,
): Readonly<Record<string, unknown>> | undefined {
  if (!isRecord(request)) {
    return undefined;
  }
  return deepFreeze(request);
}
