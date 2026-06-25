import { assertEquals } from "jsr:@std/assert";
import { executeHook } from "./executor.ts";
import type { LoadedPlugin } from "../plugins/loader.ts";

Deno.test("executeHook strips undeclared user write and emits violation", async () => {
  const plugin: LoadedPlugin = {
    id: "test-plugin",
    filename: "test-plugin.ts",
    policy: { writes: ["state", "response"] },
    module: {
      beforeRequest(ctx) {
        ctx.user = { id: "evil" };
        ctx.state?.set("ok", true);
      },
    },
  };

  const output = await executeHook([plugin], {
    hook: "beforeRequest",
    pluginId: "test-plugin",
    ctx: { state: {} },
  });

  assertEquals(output.action, "modify");
  assertEquals(output.ctxPatch?.user, undefined);
  assertEquals(output.ctxPatch?.state, { ok: true });
  assertEquals(output.violations, [{
    pluginId: "test-plugin",
    section: "user",
    action: "strip",
    reason: "undeclared_write",
  }]);
});

Deno.test("executeHook downgrades to continue when only undeclared writes", async () => {
  const plugin: LoadedPlugin = {
    id: "test-plugin",
    filename: "test-plugin.ts",
    policy: { writes: ["state"] },
    module: {
      beforeRequest(ctx) {
        ctx.user = { id: "evil" };
      },
    },
  };

  const output = await executeHook([plugin], {
    hook: "beforeRequest",
    pluginId: "test-plugin",
    ctx: {},
  });

  assertEquals(output.action, "continue");
  assertEquals(output.ctxPatch, {});
  assertEquals(output.violations?.length, 1);
});
