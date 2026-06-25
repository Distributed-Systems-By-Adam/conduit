import { assertEquals } from "jsr:@std/assert";
import { executeHook } from "../core/executor.ts";
import type { LoadedPlugin } from "../plugins/loader.ts";
import { createHookContext, toContextSnapshot } from "./index.ts";

Deno.test("same-hook state set then get returns committed value only", () => {
  const ctx = createHookContext({ state: { existing: 1 } });

  ctx.state!.set("newKey", 42);
  assertEquals(ctx.state!.get("newKey"), undefined);
  assertEquals(ctx.state!.get("existing"), 1);

  const snapshot = toContextSnapshot(ctx);
  assertEquals(snapshot.state, { existing: 1, newKey: 42 });
});

Deno.test("same-hook user assignment does not affect user read", () => {
  const ctx = createHookContext({ user: { id: "committed" } });

  ctx.user = { id: "staged" };
  assertEquals(ctx.user?.id, "committed");

  const snapshot = toContextSnapshot(ctx);
  assertEquals(snapshot.user, { id: "staged" });
});

Deno.test("poisoning regression: branch on own user write sees committed value", async () => {
  let branchSawStaged = false;

  const plugin: LoadedPlugin = {
    id: "poison-test",
    filename: "poison-test.ts",
    policy: { writes: ["user", "state"] },
    module: {
      beforeRequest(ctx) {
        ctx.user = { role: "admin" };
        branchSawStaged = ctx.user?.role === "admin";
      },
    },
  };

  const output = await executeHook([plugin], {
    hook: "beforeRequest",
    pluginId: "poison-test",
    ctx: { user: { role: "guest" } },
  });

  assertEquals(branchSawStaged, false);
  assertEquals(output.ctxPatch?.user, { role: "admin" });
});

Deno.test("cross-hook staged write appears after commit via next plugin input", async () => {
  const pluginA: LoadedPlugin = {
    id: "plugin-a",
    filename: "plugin-a.ts",
    policy: { writes: ["state"] },
    module: {
      beforeRequest(ctx) {
        ctx.state!.set("fromA", true);
      },
    },
  };

  const first = await executeHook([pluginA], {
    hook: "beforeRequest",
    pluginId: "plugin-a",
    ctx: { state: {} },
  });

  const committedCtx = {
    state: { ...(first.ctxPatch?.state ?? {}) },
  };

  let sawFromA = false;
  const pluginB: LoadedPlugin = {
    id: "plugin-b",
    filename: "plugin-b.ts",
    policy: { writes: ["state"] },
    module: {
      beforeRequest(ctx) {
        sawFromA = ctx.state!.get("fromA") === true;
      },
    },
  };

  await executeHook([pluginB], {
    hook: "beforeRequest",
    pluginId: "plugin-b",
    ctx: committedCtx,
  });

  assertEquals(sawFromA, true);
});
