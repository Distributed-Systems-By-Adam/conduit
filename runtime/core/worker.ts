/// <reference lib="deno.worker" />
/**
 * Worker isolate message loop.
 *
 * Handles init and hook messages from the pool and returns correlated results
 * or structured execution errors back to the parent thread.
 */
import { executeHook } from "./executor.ts";
import { loadPlugins, type LoadedPlugin } from "../plugins/loader.ts";
import type {
  HookRequest,
  InitRequest,
  PoolToWorkerMessage,
  WorkerToPoolMessage,
} from "../transport/worker_protocol.ts";

let plugins: LoadedPlugin[] = [];

function post(message: WorkerToPoolMessage): void {
  (self as unknown as Worker).postMessage(message);
}

async function handleInit(request: InitRequest): Promise<void> {
  try {
    plugins = await loadPlugins(request.pluginsDir);
    post({ type: "ready", pluginCount: plugins.length });
  } catch (error) {
    post({ type: "init-error", message: `plugin load failed: ${errorMessage(error)}` });
  }
}

async function handleHookRequest(request: HookRequest): Promise<void> {
  try {
    const output = await executeHook(plugins, request.input);
    post({ type: "result", id: request.id, output });
  } catch (error) {
    post({ type: "error", id: request.id, message: errorMessage(error) });
  }
}

function errorMessage(error: unknown): string {
  if (error instanceof Error) {
    if (error.stack) {
      return error.stack;
    }
    return error.message;
  }
  return String(error);
}

self.onmessage = (event: MessageEvent<PoolToWorkerMessage>): void => {
  const message = event.data;
  if (message.type === "init") {
    void handleInit(message);
    return;
  }
  void handleHookRequest(message);
};
