import type { GatewayContext } from "../runtime/types.ts";

const START_TIME_KEY = "requestStartTimeMs";

function readRequestMethod(ctx: GatewayContext): string {
  const request = ctx.request as Record<string, unknown> | undefined;
  const method = request?.method;
  return typeof method === "string" ? method : "UNKNOWN";
}

function readRequestPath(ctx: GatewayContext): string {
  const request = ctx.request as Record<string, unknown> | undefined;
  const path = request?.path;
  return typeof path === "string" ? path : "/";
}

function getState(ctx: GatewayContext): Record<string, unknown> {
  const currentState = ctx.state as Record<string, unknown> | undefined;
  if (currentState) {
    return currentState;
  }
  const nextState: Record<string, unknown> = {};
  ctx.state = nextState;
  return nextState;
}

function calculateDurationMs(state: Record<string, unknown>): number {
  const startTimeMs = state[START_TIME_KEY];
  if (typeof startTimeMs !== "number") {
    return 0;
  }
  return Date.now() - startTimeMs;
}

export default {
  beforeRequest(ctx: GatewayContext): void {
    const state = getState(ctx);
    state[START_TIME_KEY] = Date.now();

    ctx.log?.info("incoming request", {
      method: readRequestMethod(ctx),
      path: readRequestPath(ctx),
    });
  },

  afterResponse(ctx: GatewayContext): void {
    const state = getState(ctx);
    const durationMs = calculateDurationMs(state);
    ctx.log?.info("outgoing response", { durationMs });
  },

  onError(ctx: GatewayContext, error: unknown): void {
    ctx.log?.error("plugin execution failed", {
      error: error instanceof Error ? error.message : String(error),
      method: readRequestMethod(ctx),
      path: readRequestPath(ctx),
    });
  },
};
