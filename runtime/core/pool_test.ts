/**
 * Integration tests for WorkerPool behavior.
 *
 * Verifies hook dispatch and fallback behavior across pooled workers using
 * real worker execution paths.
 */
import { assertEquals } from "jsr:@std/assert";
import { WorkerPool } from "./pool.ts";
import type { HookInput } from "../shared/types.ts";

const PLUGINS_DIR = new URL("../../plugins", import.meta.url).pathname;
const WORKER_URL = new URL("./worker.ts", import.meta.url);

function authHookInput(token: string): HookInput {
  return {
    hook: "beforeRequest",
    pluginId: "001-auth",
    ctx: {
      request: {
        method: "GET",
        path: "/api/users",
        headers: { Authorization: `Bearer ${token}` },
      },
    },
  };
}

Deno.test("WorkerPool runs a hook in a pre-warmed isolate", async () => {
  const pool = await WorkerPool.create(2, PLUGINS_DIR, WORKER_URL);
  try {
    const output = await pool.execute(authHookInput("dev-token"));
    assertEquals(output.action, "modify");
    const user = output.ctxPatch?.user as Record<string, unknown> | undefined;
    assertEquals(user?.id, "demo-user");
  } finally {
    pool.close();
  }
});

Deno.test("WorkerPool surfaces ctx.reject as a reject action", async () => {
  const pool = await WorkerPool.create(2, PLUGINS_DIR, WORKER_URL);
  try {
    const output = await pool.execute(authHookInput("wrong-token"));
    assertEquals(output.action, "reject");
    assertEquals(output.reject?.status, 401);
  } finally {
    pool.close();
  }
});

Deno.test("WorkerPool dispatches concurrent hooks across isolates", async () => {
  const pool = await WorkerPool.create(3, PLUGINS_DIR, WORKER_URL);
  try {
    const outputs = await Promise.all(
      Array.from({ length: 12 }, () => pool.execute(authHookInput("dev-token"))),
    );
    for (const output of outputs) {
      assertEquals(output.action, "modify");
    }
  } finally {
    pool.close();
  }
});
