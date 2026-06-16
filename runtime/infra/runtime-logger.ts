const RUNTIME_PREFIX = "[runtime]";

export function logRuntime(message: string, meta?: unknown): void {
  if (meta === undefined) {
    console.log(`${RUNTIME_PREFIX} ${message}`);
    return;
  }
  console.log(`${RUNTIME_PREFIX} ${message}`, meta);
}

export function logRuntimeError(message: string, error: unknown): void {
  console.error(`${RUNTIME_PREFIX} ${message}`, error);
}
