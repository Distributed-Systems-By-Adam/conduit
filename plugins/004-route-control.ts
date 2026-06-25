/**
 * Example: route-based control flow with reject + forward.
 */
import type { GatewayContext, PluginPolicy } from "../runtime/shared/types.ts";

const BLOCKED_PREFIX = "/internal";
const FORWARD_PREFIX = "/beta";
const FORWARD_TARGET = "http://upstream:3001";
const FORBIDDEN_STATUS = 403;

export const policy: PluginPolicy = {
  writes: ["state", "response"],
};

function readPath(ctx: GatewayContext): string {
  const path = ctx.request?.path;
  return typeof path === "string" ? path : "/";
}

export default {
  beforeRequest(ctx: GatewayContext): void {
    const path = readPath(ctx);

    if (path.startsWith(BLOCKED_PREFIX)) {
      ctx.reject!(FORBIDDEN_STATUS, "route blocked by plugin policy");
    }

    if (path.startsWith(FORWARD_PREFIX)) {
      ctx.forward!(FORWARD_TARGET);
    }
  },
};
