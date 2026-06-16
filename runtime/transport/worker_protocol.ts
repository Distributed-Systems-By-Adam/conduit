/** Message contract between the WorkerPool (main thread) and plugin isolates. */
import type { HookInput, HookOutput } from "../shared/types.ts";

/** Sent once after spawn to make a worker load its plugins. */
export interface InitRequest {
  type: "init";
  pluginsDir: string;
}

/** Sent per leased hook execution. */
export interface HookRequest {
  type: "hook";
  id: number;
  input: HookInput;
}

export type PoolToWorkerMessage = InitRequest | HookRequest;

/** Sent after plugins load successfully. */
export interface ReadyMessage {
  type: "ready";
  pluginCount: number;
}

/** Sent when plugin loading fails; the worker is unusable. */
export interface InitErrorMessage {
  type: "init-error";
  message: string;
}

/** Sent with the result of a hook execution, correlated by id. */
export interface ResultMessage {
  type: "result";
  id: number;
  output: HookOutput;
}

/** Sent when a hook execution throws unexpectedly, correlated by id. */
export interface HookErrorMessage {
  type: "error";
  id: number;
  message: string;
}

export type WorkerToPoolMessage =
  | ReadyMessage
  | InitErrorMessage
  | ResultMessage
  | HookErrorMessage;
