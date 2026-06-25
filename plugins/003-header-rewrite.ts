/**
 * Example: rewrite/add response headers in afterResponse.
 */
import type { GatewayContext, PluginPolicy } from "../runtime/shared/types.ts";

const POWERED_BY_HEADER = "X-Powered-By";
const GATEWAY_HEADER = "X-Conduit-Gateway";

export const policy: PluginPolicy = {
  writes: ["response"],
};

export default {
  afterResponse(ctx: GatewayContext): void {
    ctx.response!.setHeader(POWERED_BY_HEADER, "conduit-plugin-by-adam");
    ctx.response!.setHeader(GATEWAY_HEADER, "true");
  },
};
