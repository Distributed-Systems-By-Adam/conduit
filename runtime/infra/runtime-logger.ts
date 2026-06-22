/**
 * Runtime process logging helpers.
 *
 * Centralizes tagged process-level logs for startup, reload lifecycle events,
 * and runtime error reporting using the shared NestJS-style formatter.
 */
import { formatLogLine } from "./log-format.ts";

const RUNTIME_CONTEXT = "Runtime";

export function logRuntime(message: string, meta?: unknown): void {
  console.log(formatLogLine("log", RUNTIME_CONTEXT, message, meta));
}

export function logRuntimeError(message: string, error: unknown): void {
  console.error(formatLogLine("error", RUNTIME_CONTEXT, message, error));
}
