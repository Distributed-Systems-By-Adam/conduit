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

export default {
  beforeRequest(ctx: GatewayContext): void {
    console.log("hello world!!!!")
    console.log("show ctx", ctx);
  }
};
