/**
 * Watches the plugin directory and triggers hot-reload of the worker pool.
 *
 * This watcher:
 * - Listens for filesystem changes in the configured plugins directory
 * - Filters events to only react to relevant `.ts` file changes
 * - Debounces rapid changes to avoid repeated reload storms
 * - Rebuilds the WorkerPool on change
 * - Atomically swaps in the new pool before disposing the old one
 *
 * Concurrency behavior:
 * - Ensures only one reload runs at a time via `reloadInFlight` guard
 * - Drops additional reload attempts while a reload is in progress
 * - Guarantees the previous pool is only closed after the new pool is active
 */
import { WorkerPool } from "../core/pool.ts";
import { logRuntime, logRuntimeError } from "../infra/runtime-logger.ts";
import type { RuntimeOptions } from "../shared/runtime-options.ts";

const RELOAD_DEBOUNCE_MS = 250;

interface PoolAccessors {
  /** Returns the worker pool currently bound to the IPC listener. */
  readPool: () => WorkerPool;
  /** Publishes a freshly built pool before the previous one is closed. */
  replacePool: (nextPool: WorkerPool) => void;
}

/**
 * Starts background plugin hot-reload for the runtime process.
 *
 * Registers a filesystem watcher on `options.pluginsDir` and debounces `.ts`
 * changes before calling {@link reloadPluginPool}. Reload state (`reloadTimer`,
 * `reloadInFlight`) lives in this closure so concurrent watch events coalesce
 * into a single in-flight pool rebuild.
 *
 * Returns immediately; the watch loop runs asynchronously for the process
 * lifetime. Call once from the runtime entrypoint after the initial pool is
 * created.
 *
 * @param options - Runtime startup config. `pluginsDir` is watched for changes;
 *   `poolSize` and `pluginsDir` are forwarded when a reload builds a new pool.
 * @param accessors - Indirection to the live `WorkerPool` in the host process
 *   (see `runtime/core/main.ts`). Required so reload can swap pools without
 *   the watcher owning the IPC listener's pool reference directly.
 */
export function createPluginWatcher(
  options: RuntimeOptions,
  accessors: PoolAccessors,
): void {
  let reloadTimer: ReturnType<typeof setTimeout> | null = null;
  let reloadInFlight = false;
  const watcher = Deno.watchFs(options.pluginsDir, { recursive: false });

  const scheduleReload = (): void => {
    if (reloadTimer !== null) {
      clearTimeout(reloadTimer);
    }
    reloadTimer = setTimeout(() => {
      reloadTimer = null;
      void reloadPluginPool(
        options,
        accessors,
        () => reloadInFlight,
        (next) => {
          reloadInFlight = next;
        },
      );
    }, RELOAD_DEBOUNCE_MS);
  };

  void startWatchLoop(watcher, scheduleReload);
}

/**
 * Starts the filesystem watch loop and delegates reload scheduling
 * when plugin-relevant changes are detected.
 */
async function startWatchLoop(
  watcher: Deno.FsWatcher,
  scheduleReload: () => void,
): Promise<void> {
  try {
    for await (const event of watcher) {
      if (shouldReloadPlugins(event)) {
        scheduleReload();
      }
    }
  } catch (error) {
    logRuntimeError("plugin watcher stopped", error);
  }
}

/**
 * Rebuilds and swaps the plugin worker pool.
 *
 * Steps:
 * 1. Guard against concurrent reloads
 * 2. Build a fresh WorkerPool from the plugin directory
 * 3. Atomically replace the active pool reference
 * 4. Gracefully close the previous pool
 *
 * On failure:
 * - Logs the error
 * - Keeps the existing pool intact
 *
 * @param options - Runtime startup config. `poolSize` sets how many worker
 *   isolates the new pool spawns; `pluginsDir` is rescanned and re-imported.
 * @param accessors - Indirection to the live pool held by the runtime process.
 *   `readPool` returns the pool currently serving IPC requests; `replacePool`
 *   publishes the freshly built pool before the old one is closed.
 * @param readReloadInFlight - Returns whether a reload is already running.
 *   Used as a mutex so overlapping debounced events do not spawn parallel pools.
 * @param setReloadInFlight - Sets the reload mutex (`true` at start, `false` in
 *   `finally`) so concurrent callers exit early while work is in progress.
 */
async function reloadPluginPool(
  options: RuntimeOptions,
  accessors: PoolAccessors,
  readReloadInFlight: () => boolean,
  setReloadInFlight: (value: boolean) => void,
): Promise<void> {
  if (readReloadInFlight()) {
    return;
  }
  setReloadInFlight(true);

  try {
    logRuntime("plugin change detected, reloading worker pool");
    const nextPool = await WorkerPool.create(
      options.poolSize,
      options.pluginsDir,
      new URL("./worker.ts", import.meta.url),
    );
    const previousPool = accessors.readPool();
    accessors.replacePool(nextPool);
    previousPool.close();
    logRuntime("hot reload complete");
  } catch (error) {
    logRuntimeError("hot reload failed, keeping previous plugin pool", error);
  } finally {
    setReloadInFlight(false);
  }
}

/**
 * Determines whether a filesystem event should trigger a plugin reload.
 *
 * Only reacts to:
 * - Any event of kind "any"
 * - Create/modify/remove events involving `.ts` files
 */
function shouldReloadPlugins(event: Deno.FsEvent): boolean {
  if (event.kind === "any") {
    return true;
  }
  if (
    event.kind === "create" ||
    event.kind === "modify" ||
    event.kind === "remove"
  ) {
    return event.paths.some((path) => path.endsWith(".ts"));
  }
  return false;
}
