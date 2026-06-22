/**
 * Default plugin logger implementation.
 *
 * Emits plugin log events with a trace-aware context tag so request-scoped hook
 * logs can be correlated in runtime output streams.
 */
import type { GatewayLogger } from "../shared/types.ts";
import { formatLogLine } from "./log-format.ts";

export function createLogger(traceId?: string): GatewayLogger {
  const context = traceId ? `trace:${traceId}` : "Plugin";
  return {
    info(message: string, meta?: unknown): void {
      console.log(formatLogLine("log", context, message, meta));
    },
    warn(message: string, meta?: unknown): void {
      console.warn(formatLogLine("warn", context, message, meta));
    },
    error(message: string, meta?: unknown): void {
      console.error(formatLogLine("error", context, message, meta));
    },
  };
}
