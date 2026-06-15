/** Wire types shared between Go (internal/ipc) and the Deno runtime. */

export type HookName = "beforeRequest" | "afterResponse" | "onError";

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
  get<T = unknown>(key: string): Promise<T | undefined>;
  set(key: string, value: unknown): Promise<void>;
  delete(key: string): Promise<void>;
}

export interface GatewayServices {
  http: HttpClient;
  cache: CacheClient;
  redis?: unknown;
  db?: unknown;
}

export interface GatewayContext {
  request?: Record<string, unknown>;
  response?: Record<string, unknown>;
  user?: Record<string, unknown>;
  state?: Record<string, unknown>;
  config?: Record<string, unknown>;
  log?: GatewayLogger;
  services?: GatewayServices;
  reject?: (status: number, message?: string) => never;
  forward?: (target?: string) => never;
  [key: string]: unknown;
}

export interface HookInput {
  hook: HookName;
  pluginId: string;
  ctx: GatewayContext;
}

export interface RejectInfo {
  status: number;
  message?: string;
}

export interface ForwardInfo {
  target: string;
}

export interface HookOutput {
  action: HookAction;
  ctxPatch?: GatewayContext;
  reject?: RejectInfo;
  forward?: ForwardInfo;
}
