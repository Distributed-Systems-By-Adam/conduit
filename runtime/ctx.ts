import type { GatewayContext } from "./types.ts";

const API_FIELDS = new Set(["log", "reject", "forward", "services"]);

export class RejectSignal extends Error {
  constructor(
    readonly status: number,
    readonly message?: string,
  ) {
    super(message ?? `rejected with status ${status}`);
    this.name = "RejectSignal";
  }
}

export class ForwardSignal extends Error {
  constructor(readonly target: string) {
    super(`forward to ${target}`);
    this.name = "ForwardSignal";
  }
}

const memoryCache = new Map<string, unknown>();

function createLogger(): GatewayContext["log"] {
  return {
    info(message: string, meta?: unknown): void {
      console.log("[plugin]", message, meta ?? "");
    },
    warn(message: string, meta?: unknown): void {
      console.warn("[plugin]", message, meta ?? "");
    },
    error(message: string, meta?: unknown): void {
      console.error("[plugin]", message, meta ?? "");
    },
  };
}

function createServices(): GatewayContext["services"] {
  return {
    http: {
      async fetch(input: string | URL | Request, init?: RequestInit): Promise<Response> {
        return await globalThis.fetch(input, init);
      },
    },
    cache: {
      async get<T = unknown>(key: string): Promise<T | undefined> {
        return memoryCache.get(key) as T | undefined;
      },
      async set(key: string, value: unknown): Promise<void> {
        memoryCache.set(key, value);
      },
      async delete(key: string): Promise<void> {
        memoryCache.delete(key);
      },
    },
  };
}

function attachApi(snapshot: GatewayContext): GatewayContext {
  const ctx = snapshot;

  ctx.log = createLogger();
  ctx.services = createServices();
  ctx.reject = (status: number, message?: string): never => {
    throw new RejectSignal(status, message);
  };
  ctx.forward = (target?: string): never => {
    if (!target) {
      throw new Error("forward requires a target URL");
    }
    throw new ForwardSignal(target);
  };

  return ctx;
}

/** Wraps a serialized ctx snapshot with the hook-time API surface. */
export function createHookContext(snapshot: GatewayContext): GatewayContext {
  return attachApi(snapshot);
}

/** Minimal ctx for plugin onLoad lifecycle hooks. */
export function createLoadContext(config: GatewayContext = {}): GatewayContext {
  const snapshot: GatewayContext = {
    state: {},
    config: config.config ?? {},
    ...config,
  };
  if (!snapshot.state) {
    snapshot.state = {};
  }
  return attachApi(snapshot);
}

/** Strips runtime-only API fields before patch diffing. */
export function stripApiFields(ctx: GatewayContext): GatewayContext {
  const data: GatewayContext = {};
  for (const [key, value] of Object.entries(ctx)) {
    if (!API_FIELDS.has(key)) {
      data[key] = value;
    }
  }
  return data;
}
