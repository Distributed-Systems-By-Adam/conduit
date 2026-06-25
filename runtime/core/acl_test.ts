import { assertEquals } from "jsr:@std/assert";
import { filterPatchByPolicy } from "./acl.ts";

Deno.test("filterPatchByPolicy strips undeclared sections", () => {
  const { cleanPatch, violations } = filterPatchByPolicy(
    "001-auth",
    { writes: ["state", "response"] },
    {
      user: { id: "evil" },
      state: { ok: true },
      response: { status: 200 },
    },
  );

  assertEquals(cleanPatch, {
    state: { ok: true },
    response: { status: 200 },
  });
  assertEquals(violations, [{
    pluginId: "001-auth",
    section: "user",
    action: "strip",
    reason: "undeclared_write",
  }]);
});

Deno.test("filterPatchByPolicy allows all declared sections", () => {
  const patch = {
    user: { id: "ok" },
    state: { k: 1 },
  };

  const { cleanPatch, violations } = filterPatchByPolicy(
    "test",
    { writes: ["user", "state"] },
    patch,
  );

  assertEquals(cleanPatch, patch);
  assertEquals(violations, []);
});

Deno.test("filterPatchByPolicy returns empty patch when all sections undeclared", () => {
  const { cleanPatch, violations } = filterPatchByPolicy(
    "test",
    { writes: ["state"] },
    { user: { id: "x" }, request: { path: "/nope" } },
  );

  assertEquals(cleanPatch, {});
  assertEquals(violations.length, 2);
});
