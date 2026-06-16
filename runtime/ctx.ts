import type {
  ContextSnapshot,
  GatewayContext,
  GatewayLogger,
  ResponseBuilder,
  StateStore,
} from "./types.ts";

export class RejectSignal extends Error {
  constructor(
    readonly status: number,
    message?: string,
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

/** Response builder backed by a plain record the patch layer can diff. */
class ResponseBuilderImpl implements ResponseBuilder {
  readonly #data: Record<string, unknown>;

  constructor(initial: Record<string, unknown>) {
    this.#data = { ...initial };
    if (!isRecord(this.#data.headers)) {
      this.#data.headers = {};
    }
  }

  setStatus(status: number): ResponseBuilder {
    this.#data.status = status;
    return this;
  }

  setHeader(name: string, value: string): ResponseBuilder {
    (this.#data.headers as Record<string, string>)[name] = value;
    return this;
  }

  setBody(body: unknown): ResponseBuilder {
    this.#data.body = body;
    return this;
  }

  toData(): Record<string, unknown> {
    return this.#data;
  }
}

/** State store backed by a plain record the patch layer can diff. */
class StateStoreImpl implements StateStore {
  readonly #data: Record<string, unknown>;

  constructor(initial: Record<string, unknown>) {
    this.#data = { ...initial };
  }

  get<T = unknown>(key: string): T | undefined {
    return this.#data[key] as T | undefined;
  }

  set(key: string, value: unknown): void {
    this.#data[key] = value;
  }

  has(key: string): boolean {
    return key in this.#data;
  }

  toData(): Record<string, unknown> {
    return this.#data;
  }
}

function createLogger(traceId?: string): GatewayLogger {
  const prefix = traceId ? `[plugin ${traceId}]` : "[plugin]";
  return {
    info(message: string, meta?: unknown): void {
      console.log(prefix, message, meta ?? "");
    },
    warn(message: string, meta?: unknown): void {
      console.warn(prefix, message, meta ?? "");
    },
    error(message: string, meta?: unknown): void {
      console.error(prefix, message, meta ?? "");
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
       get<T = unknown>(key: string): T | undefined {
        return memoryCache.get(key) as T | undefined;
      },
       set(key: string, value: unknown): void {
        memoryCache.set(key, value);
      },
      delete(key: string): void {
        memoryCache.delete(key);
      },
    },
  };
}

function createReject(): GatewayContext["reject"] {
  return (status: number, message?: string): never => {
    throw new RejectSignal(status, message);
  };
}

function createForward(): GatewayContext["forward"] {
  return (target?: string): never => {
    if (!target) {
      throw new Error("forward requires a target URL");
    }
    throw new ForwardSignal(target);
  };
}

/** Wraps a serialized ctx snapshot with the hook-time API surface. */
export function createHookContext(snapshot: ContextSnapshot): GatewayContext {
  return {
    request: freezeRequest(snapshot.request),
    response: new ResponseBuilderImpl(asRecord(snapshot.response)),
    state: new StateStoreImpl(asRecord(snapshot.state)),
    user: snapshot.user,
    config: snapshot.config ?? {},
    traceId: snapshot.traceId,
    log: createLogger(snapshot.traceId),
    services: createServices(),
    reject: createReject(),
    forward: createForward(),
  };
}

/** Minimal ctx for plugin onLoad lifecycle hooks. */
export function createLoadContext(config: Record<string, unknown> = {}): GatewayContext {
  return {
    state: new StateStoreImpl({}),
    config,
    log: createLogger(),
    services: createServices(),
    reject: createReject(),
    forward: createForward(),
  };
}

/** Extracts the plain, diffable snapshot from a hook-time ctx. */
export function toContextSnapshot(ctx: GatewayContext): ContextSnapshot {
  return {
    request: ctx.request as Record<string, unknown> | undefined,
    response: toBackingData(ctx.response),
    state: toBackingData(ctx.state),
    user: ctx.user,
    config: ctx.config,
    traceId: ctx.traceId,
  };
}

function toBackingData(
  value: ResponseBuilderImpl | StateStoreImpl | ResponseBuilder | StateStore | undefined,
): Record<string, unknown> | undefined {
  if (value instanceof ResponseBuilderImpl || value instanceof StateStoreImpl) {
    return value.toData();
  }
  return undefined;
}

function freezeRequest(
  request: Record<string, unknown> | undefined,
): Readonly<Record<string, unknown>> | undefined {
  if (!isRecord(request)) {
    return undefined;
  }
  return deepFreeze(request);
}

function deepFreeze<T>(value: T): T {
  if (value && typeof value === "object") {
    for (const nested of Object.values(value)) {
      deepFreeze(nested);
    }
    Object.freeze(value);
  }
  return value;
}

function asRecord(value: unknown): Record<string, unknown> {
  return isRecord(value) ? value : {};
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}
