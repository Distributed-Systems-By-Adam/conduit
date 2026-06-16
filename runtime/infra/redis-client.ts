/**
 * Optional Redis client bootstrap.
 *
 * Lazily creates and caches a redis client when CONDUIT_REDIS_URL is set, and
 * gracefully returns null when redis is not configured.
 */
const REDIS_URL_ENV = "CONDUIT_REDIS_URL";

export interface RedisClientLike {
  get(key: string): Promise<string | null>;
  set(key: string, value: string): Promise<unknown>;
  del(key: string): Promise<unknown>;
}

let redisClientPromise: Promise<RedisClientLike | null> | null = null;

export function createRedisClient(): Promise<RedisClientLike | null> {
  if (redisClientPromise) {
    return redisClientPromise;
  }
  const redisUrl = readRedisUrlFromEnv();
  if (!redisUrl) {
    redisClientPromise = Promise.resolve(null);
    return redisClientPromise;
  }
  redisClientPromise = import("npm:redis")
    .then(async ({ createClient }) => {
      const client = createClient({ url: redisUrl });
      await client.connect();
      return client as RedisClientLike;
    })
    .catch((error) => {
      console.error(
        `[runtime] failed to connect redis (${REDIS_URL_ENV})`,
        error,
      );
      return null;
    });
  return redisClientPromise;
}

function readRedisUrlFromEnv(): string | undefined {
  try {
    return Deno.env.get(REDIS_URL_ENV);
  } catch {
    return undefined;
  }
}
