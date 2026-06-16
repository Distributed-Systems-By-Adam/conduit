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

import type { GatewayContext } from "../runtime/shared/types.ts";

const VALID_BEARER_TOKEN = "dev-token";
const BEARER_PREFIX = "Bearer ";

function readBearerToken(ctx: GatewayContext): string {
  const headers = ctx.request?.headers as Record<string, string> | undefined;
  // Go serializes headers in canonical form ("Authorization").
  const authHeader = headers?.Authorization ?? headers?.authorization ?? "";
  if (!authHeader.startsWith(BEARER_PREFIX)) {
    return "";
  }
  return authHeader.slice(BEARER_PREFIX.length).trim();
}

export default {
  beforeRequest(ctx: GatewayContext): void {
    const token = readBearerToken(ctx);
    if (token !== VALID_BEARER_TOKEN) {
      ctx.reject!(401, "missing or invalid bearer token");
    }

    ctx.user = { id: "demo-user", role: "admin" };
  },
};
