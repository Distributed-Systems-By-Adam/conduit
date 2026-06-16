/**
 * Default plugin logger implementation.
 *
 * Emits plugin log events with a trace-aware prefix so request-scoped hook logs
 * can be correlated in runtime output streams.
 */
import type { GatewayLogger } from "../shared/types.ts";

export function createLogger(traceId?: string): GatewayLogger {
  const prefix = traceId ? `[trace:${traceId}]` : "[plugin]";
  return {
    info(message: string, meta?: unknown): void {
      console.log(prefix, message, meta ?? "");
    },
    warn(message: string, meta?: unknown): void {
      console.warn(prefix, message, meta ?? "");
    },
    error(message: string, meta?: unknown): void {
      console.error(prefix, message, meta ?? "");
    },
  };
}
