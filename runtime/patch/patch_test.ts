/**
 * Tests for ctx patch computation semantics.
 *
 * Covers additive and tombstone behavior to ensure patch generation remains
 * deterministic and backward-compatible with apply semantics.
 */
import { assertEquals } from "jsr:@std/assert";
import { computePatch } from "./patch.ts";

Deno.test("computePatch captures header additions and deletions", () => {
  const original = {
    request: {
      method: "GET",
      path: "/api",
      headers: { accept: "application/json", "x-old": "gone" } as Record<string, string>,
      query: {} as Record<string, string>,
    },
    state: {},
  };

  const mutated = structuredClone(original);
  mutated.request.headers["x-new"] = "added";
  delete mutated.request.headers["x-old"];

  const patch = computePatch(original, mutated);

  assertEquals(patch.request?.headers, {
    "x-new": "added",
    "x-old": null,
  });
});

Deno.test("computePatch preserves explicit empty-string header values", () => {
  const original = {
    request: {
      headers: { "x-mode": "verbose" } as Record<string, string>,
      query: {} as Record<string, string>,
    },
  };
  const mutated = {
    request: {
      headers: { "x-mode": "" } as Record<string, string>,
      query: {} as Record<string, string>,
    },
  };

  const patch = computePatch(original, mutated);
  assertEquals(patch.request?.headers, { "x-mode": "" });
});

Deno.test("computePatch replaces body wholesale", () => {
  const original = {
    request: {
      body: { name: "alice" },
    },
  };
  const mutated = {
    request: {
      body: { name: "bob", role: "admin" },
    },
  };

  const patch = computePatch(original, mutated);
  assertEquals(patch.request?.body, { name: "bob", role: "admin" });
});

Deno.test("computePatch returns empty patch when unchanged", () => {
  const ctx = {
    request: { method: "GET", path: "/", headers: {}, query: {} },
    state: { ok: true },
  };

  const patch = computePatch(ctx, structuredClone(ctx));
  assertEquals(patch, {});
});
