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

/** Per-request key/value bag shared across hooks. */
export interface StateStore {
  get<T = unknown>(key: string): T | undefined;
  set(key: string, value: unknown): void;
  has(key: string): boolean;
}

/**
 * Hook-facing context. The request snapshot is frozen; mutations flow through
 * the response builder and state store rather than direct property assignment.
 */
export interface GatewayContext {
  request?: Readonly<Record<string, unknown>>;
  response?: ResponseBuilder;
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
