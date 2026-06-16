/**
 * Runtime service adapters exposed to plugins.
 *
 * Provides typed wrappers for fetch/cache/redis so plugins use stable service
 * handles while runtime internals can evolve behind the interface.
 */
import type { GatewayContext } from "../shared/types.ts";
import { createRedisClient } from "../infra/redis-client.ts";

const memoryCache = new Map<string, unknown>();

function toCachePayload(value: unknown): string {
  return JSON.stringify(value);
}

function fromCachePayload<T>(payload: string): T | undefined {
  try {
    return JSON.parse(payload) as T;
  } catch {
    return undefined;
  }
}

function runSafely(task: Promise<unknown>): void {
  void task.catch((error) => {
    console.error("[runtime] redis cache operation failed", error);
  });
}

export function createServices(): GatewayContext["services"] {
  const redisClient = createRedisClient();
  return {
    http: {
      async fetch(
        input: string | URL | Request,
        init?: RequestInit,
      ): Promise<Response> {
        return await globalThis.fetch(input, init);
      },
    },
    cache: {
      // Reads are memory-first; Redis backfill is best-effort async.
      get<T = unknown>(key: string): T | undefined {
        const memoryValue = memoryCache.get(key) as T | undefined;
        if (memoryValue !== undefined) {
          return memoryValue;
        }
        runSafely(
          redisClient.then(async (client) => {
            if (!client) {
              return;
            }
            const payload = await client.get(key);
            if (payload === null) {
              return;
            }
            const parsed = fromCachePayload<T>(payload);
            if (parsed !== undefined) {
              memoryCache.set(key, parsed);
            }
          }),
        );
        return undefined;
      },
      set(key: string, value: unknown): void {
        memoryCache.set(key, value);
        const payload = toCachePayload(value);
        runSafely(
          redisClient.then(async (client) => {
            if (!client) {
              return;
            }
            await client.set(key, payload);
          }),
        );
      },
      delete(key: string): void {
        memoryCache.delete(key);
        runSafely(
          redisClient.then(async (client) => {
            if (!client) {
              return;
            }
            await client.del(key);
          }),
        );
      },
    },
    redis: redisClient,
  };
}
