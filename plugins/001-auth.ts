/**
 * Example: gate requests before they reach an upstream.
 *
 * Filename prefix `001-` controls order — this runs before `002-logging.ts`.
 *
 * ctx shape (see runtime/shared/types.ts):
 *   request  — inbound HTTP snapshot (method, path, headers, query, body)
 *   user     — set here; later plugins can read it
 *   state    — shared bag for data across hooks in the same request
 *
 * ctx.reject(status, message) stops the pipeline and returns that HTTP response.
 *
 *   curl -H 'Authorization: Bearer dev-token' http://localhost:8080/your-route
 */

import type { GatewayContext, PluginPolicy } from "../runtime/shared/types.ts";

const DEV_TOKEN = "dev-token";

export const policy: PluginPolicy = {
  writes: ["user", "state", "response"],
};

export default {
  beforeRequest(ctx: GatewayContext): void {
    const headers = ctx.request?.headers as Record<string, string> | undefined;
    const authHeader = headers?.Authorization ?? "";
    const token = authHeader.startsWith("Bearer ")
      ? authHeader.slice("Bearer ".length).trim()
      : "";

    if (!token) {
      ctx.reject!(401, "missing bearer token");
    }

    if (token !== DEV_TOKEN) {
      ctx.reject!(401, "invalid token");
    }

    // Stash in a local when reusing the value later in this hook — reads show
    // committed ctx only until the patch is applied after this hook returns.
    const userId = "dev-user";
    ctx.user = { id: userId };
  },
};
