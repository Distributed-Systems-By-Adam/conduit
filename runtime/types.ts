/** Wire types shared between Go (internal/ipc) and the Deno runtime. */

export type HookName = "beforeRequest" | "afterResponse" | "onError";

export type HookAction = "continue" | "reject" | "modify" | "forward";

export type GatewayContext = Record<string, unknown>;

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
