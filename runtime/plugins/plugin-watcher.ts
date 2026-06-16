/**
 * Plugin filesystem watcher for hot reload.
 *
 * Debounces plugin directory changes, rebuilds a fresh worker pool, and swaps
 * it in atomically before closing the previous pool.
 */
import { WorkerPool } from "../core/pool.ts";
import { logRuntime, logRuntimeError } from "../infra/runtime-logger.ts";
import type { RuntimeOptions } from "../shared/runtime-options.ts";

const RELOAD_DEBOUNCE_MS = 250;

interface PoolAccessors {
  readPool: () => WorkerPool;
  replacePool: (nextPool: WorkerPool) => void;
}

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

function shouldReloadPlugins(event: Deno.FsEvent): boolean {
  if (event.kind === "any") {
    return true;
  }
  if (
    event.kind === "create" || event.kind === "modify" ||
    event.kind === "remove"
  ) {
    return event.paths.some((path) => path.endsWith(".ts"));
  }
  return false;
}
