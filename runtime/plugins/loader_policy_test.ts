import { assertEquals } from "jsr:@std/assert";
import { executeHook } from "../core/executor.ts";
import type { LoadedPlugin } from "./loader.ts";
import type { WritableSection } from "../shared/types.ts";

const DEFAULT_POLICY_WRITES: WritableSection[] = ["state", "response"];

Deno.test("missing policy defaults to state and response only", async () => {
  const plugin: LoadedPlugin = {
    id: "no-policy",
    filename: "no-policy.ts",
    policy: { writes: [...DEFAULT_POLICY_WRITES] },
    module: {
      beforeRequest(ctx) {
        ctx.user = { id: "blocked" };
        ctx.state!.set("ok", true);
      },
    },
  };

  const output = await executeHook([plugin], {
    hook: "beforeRequest",
    pluginId: "no-policy",
    ctx: {},
  });

  assertEquals(output.ctxPatch?.user, undefined);
  assertEquals(output.ctxPatch?.state, { ok: true });
  assertEquals(output.violations, [{
    pluginId: "no-policy",
    section: "user",
    action: "strip",
    reason: "undeclared_write",
  }]);
});
