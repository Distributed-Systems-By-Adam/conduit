/** Wire types shared between Go (internal/ipc) and the Deno runtime. */

/**
 * Request hooks Go drives over the wire. `onLoad` and `onError` are local
 * lifecycle hooks handled inside the runtime, never sent as a HookInput.
 */
export type HookName = "beforeRequest" | "afterResponse";

export type HookAction = "continue" | "reject" | "modify" | "forward";

export interface GatewayLogger {
  info(msg: string, meta?: unknown): void;
  warn(msg: string, meta?: unknown): void;
  error(msg: string, meta?: unknown): void;
}

export interface HttpClient {
  fetch(input: string | URL | Request, init?: RequestInit): Promise<Response>;
}

export interface CacheClient {
  get<T = unknown>(key: string): T | undefined;
  set(key: string, value: unknown): void;
  delete(key: string): void;
}

export interface GatewayServices {
  http: HttpClient;
  cache: CacheClient;
  redis?: unknown;
  db?: unknown;
}

/** Controlled mutation surface for the outbound response. */
export interface ResponseBuilder {
  setStatus(status: number): ResponseBuilder;
  setHeader(name: string, value: string): ResponseBuilder;
  setBody(body: unknown): ResponseBuilder;
}

/**
 * Per-request key/value bag shared across hooks.
 *
 * **Committed-read / staged-write:** `get` and `has` reflect values committed
 * before this hook started. `set` stages a write for patch emission after the
 * hook returns — same-hook `get` after `set` still returns the committed value.
 */
export interface StateStore {
  get<T = unknown>(key: string): T | undefined;
  set(key: string, value: unknown): void;
  has(key: string): boolean;
}

/**
 * Hook-facing context.
 *
 * **Committed-read / staged-write execution contract:** within a single hook,
 * all reads reflect the context as committed before this hook started. All
 * writes are proposals that take effect only after the hook returns and the
 * gateway commits the patch. A plugin cannot observe its own uncommitted writes.
 *
 * - `request` is frozen read-only input
 * - `user` reads show committed identity; assignment stages a user patch
 * - `response` and `state` stage writes via their builder/store APIs
 */
export interface GatewayContext {
  request?: Readonly<Record<string, unknown>>;
  response?: ResponseBuilder;
  /** Committed identity on read; assignment stages a user patch for commit. */
  user?: Record<string, unknown>;
  state?: StateStore;
  config?: Record<string, unknown>;
  traceId?: string;
  log?: GatewayLogger;
  services?: GatewayServices;
  reject?: (status: number, message?: string) => never;
  forward?: (target?: string) => never;
}

/** Plain, JSON-serializable ctx shape exchanged with the Go gateway. */
export interface ContextSnapshot {
  request?: Record<string, unknown>;
  response?: Record<string, unknown>;
  user?: Record<string, unknown>;
  state?: Record<string, unknown>;
  config?: Record<string, unknown>;
  traceId?: string;
  [key: string]: unknown;
}

export interface HookInput {
  hook: HookName;
  pluginId: string;
  ctx: ContextSnapshot;
}

export interface RejectInfo {
  status: number;
  message?: string;
}

export interface ForwardInfo {
  target: string;
}

// Context sections a plugin may mutate via ctxPatch. 
export type WritableSection = "request" | "response" | "state" | "user";

// Declared write permissions loaded from a plugin's `policy` export.
export interface PluginPolicy {
  writes: WritableSection[];
}

export type PatchViolationAction = "strip" | "reject";

export type PatchViolationReason =
  | "undeclared_write"
  | "invariant_failed"
  | "safety_reject";

// Structured ACL or invariant violation emitted with a hook result.
export interface PatchViolation {
  pluginId: string;
  section: WritableSection;
  action: PatchViolationAction;
  reason: PatchViolationReason;
}

export interface HookOutput {
  action: HookAction;
  ctxPatch?: ContextSnapshot;
  violations?: PatchViolation[];
  reject?: RejectInfo;
  forward?: ForwardInfo;
}
