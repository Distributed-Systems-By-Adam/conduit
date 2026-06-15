import type { GatewayContext } from "../runtime/types.ts";

const AUTHORIZATION_HEADER = "authorization";
const BEARER_PREFIX = "Bearer ";
const DEMO_TOKEN = "dev-token";
const UNAUTHORIZED_STATUS = 401;

function readAuthorizationToken(ctx: GatewayContext): string {
  const request = ctx.request as Record<string, unknown> | undefined;
  const headers = request?.headers as Record<string, unknown> | undefined;
  const rawAuthorization = headers?.[AUTHORIZATION_HEADER];
  if (typeof rawAuthorization !== "string") {
    return "";
  }
  if (!rawAuthorization.startsWith(BEARER_PREFIX)) {
    return "";
  }
  return rawAuthorization.slice(BEARER_PREFIX.length).trim();
}

export default {
  beforeRequest(ctx: GatewayContext): void {
    const authToken = readAuthorizationToken(ctx);
    if (authToken !== DEMO_TOKEN) {
      ctx.reject?.(UNAUTHORIZED_STATUS, "missing or invalid bearer token");
    }

    ctx.user = {
      id: "demo-user",
      role: "admin",
    };
  },
};
