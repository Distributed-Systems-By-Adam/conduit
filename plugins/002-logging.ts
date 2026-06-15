/**
 * Example: observe the request lifecycle across hooks.
 *
 * Runs after `001-auth.ts`, so ctx.user is already populated on success.
 *
 * Hook order for every request:
 *   1. beforeRequest  (all plugins, in filename order)
 *   2. upstream proxy
 *   3. afterResponse  (all plugins, in filename order)
 *
 * onError runs only when a hook in *this* plugin throws unexpectedly.
 * ctx.reject() is intentional control flow, not an error.
 */

import type { GatewayContext } from "../runtime/types.ts";

const STARTED_AT_MS = "startedAtMs";

function ensureState(ctx: GatewayContext): Record<string, unknown> {
  if (!ctx.state) {
    ctx.state = {};
  }
  return ctx.state;
}

export default {
  beforeRequest(ctx: GatewayContext): void {
    const state = ensureState(ctx);
    state[STARTED_AT_MS] = Date.now();

    ctx.log!.info("request started", {
      method: ctx.request?.method,
      path: ctx.request?.path,
      user: ctx.user,
    });
  },

  afterResponse(ctx: GatewayContext): void {
    const startedAt = ctx.state?.[STARTED_AT_MS];
    const durationMs =
      typeof startedAt === "number" ? Date.now() - startedAt : undefined;

    ctx.log!.info("request finished", {
      status: ctx.response?.status,
      durationMs,
    });
  },

  onError(ctx: GatewayContext, error: unknown): void {
    const message = error instanceof Error ? error.message : String(error);
    ctx.log!.error("hook threw unexpectedly", {
      method: ctx.request?.method,
      path: ctx.request?.path,
      error: message,
    });
  },
};
