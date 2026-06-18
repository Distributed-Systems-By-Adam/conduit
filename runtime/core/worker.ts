/// <reference lib="deno.worker" />

/**
 * Worker isolate message loop (plugin execution runtime).
 *
 * This worker is a *single isolated execution environment* responsible for:
 *
 * 1. Loading plugins once during initialization
 * 2. Executing hook requests in a fully isolated context
 * 3. Returning structured, correlated responses to the pool
 *
 * Execution guarantees:
 * - Plugin execution never blocks the message loop permanently
 * - Each request is independent and stateless (except loaded plugins)
 * - All errors are serialized and returned to the parent pool
 * - Worker never throws uncaught errors across the boundary
 *
 * Message contract:
 * - init → loads plugins into memory
 * - hook request → executes a plugin hook via executeHook()
 * - responses are always correlated using request.id
 */
import { executeHook } from "./executor.ts";
import { loadPlugins, type LoadedPlugin } from "../plugins/loader.ts";
import type {
  HookRequest,
  InitRequest,
  PoolToWorkerMessage,
  WorkerToPoolMessage,
} from "../transport/worker_protocol.ts";

/**
 * In-memory plugin registry for this worker instance.
 *
 * Loaded once during `init` and reused for all hook executions.
 * This avoids repeated filesystem access and ensures deterministic plugin set per worker.
 */
let plugins: LoadedPlugin[] = [];

/**
 * Sends a typed message back to the parent pool.
 *
 * This is the only valid outbound communication channel.
 */
function post(message: WorkerToPoolMessage): void {
  (self as unknown as Worker).postMessage(message);
}

/**
 * Handles worker initialization request.
 *
 * Responsibilities:
 * - Loads plugin modules from disk
 * - Stores them in worker-local memory
 * - Signals readiness or initialization failure
 *
 * Failure behavior:
 * - Plugin load errors are caught and returned as `init-error`
 * - Worker remains alive (no crash), but will not execute hooks reliably
 */
async function handleInit(request: InitRequest): Promise<void> {
  try {
    plugins = await loadPlugins(request.pluginsDir);

    post({
      type: "ready",
      pluginCount: plugins.length,
    });
  } catch (error) {
    post({
      type: "init-error",
      message: `plugin load failed: ${errorMessage(error)}`,
    });
  }
}

/**
 * Handles a single hook execution request.
 *
 * This is the core runtime path:
 * - Executes plugin hook via executeHook()
 * - Ensures result is always serialized and correlated via request.id
 * - Never allows exceptions to escape the worker boundary
 *
 * Failure behavior:
 * - Execution errors are captured and returned as `{ type: "error" }`
 * - Hook-level failures are already normalized by executeHook()
 *   → this catch block only handles unexpected runtime failures
 */
async function handleHookRequest(request: HookRequest): Promise<void> {
  try {
    const output = await executeHook(plugins, request.input);

    post({
      type: "result",
      id: request.id,
      output,
    });
  } catch (error) {
    post({
      type: "error",
      id: request.id,
      message: errorMessage(error),
    });
  }
}

/**
 * Normalizes unknown errors into a string-safe representation.
 *
 * Priority:
 * 1. Error.stack (preferred for debugging)
 * 2. Error.message
 * 3. String coercion fallback
 *
 * Ensures all worker responses are serializable across IPC boundary.
 */
function errorMessage(error: unknown): string {
  if (error instanceof Error) {
    if (error.stack) return error.stack;
    return error.message;
  }
  return String(error);
}

/**
 * Worker message entrypoint.
 *
 * Routes inbound messages from the pool into:
 * - init handler (plugin loading)
 * - hook handler (execution requests)
 *
 * Notes:
 * - Uses "void" to explicitly ignore promise resolution in event loop
 * - Assumes message validation already occurred at protocol boundary
 */
self.onmessage = (event: MessageEvent<PoolToWorkerMessage>): void => {
  const message = event.data;

  if (message.type === "init") {
    void handleInit(message);
    return;
  }

  void handleHookRequest(message);
};
