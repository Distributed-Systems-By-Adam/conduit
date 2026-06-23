/**
 * Runtime process entrypoint.
 *
 * Boots the worker pool, binds the Unix socket server, and wires plugin
 * file watching so pool replacements happen without restarting the process.
 */
import { serveConnection } from "../transport/ipc.ts";
import { createPluginWatcher } from "../plugins/plugin-watcher.ts";
import { WorkerPool } from "./pool.ts";
import { logRuntime, logRuntimeError } from "../infra/runtime-logger.ts";
import {
  parseSocketMode,
  restrictSocketPermissions,
} from "../infra/socket-permissions.ts";
import { parseArgs } from "../shared/runtime-options.ts";

async function main(): Promise<void> {
  const options = parseArgs(Deno.args);
  let pool = await WorkerPool.create(
    options.poolSize,
    options.pluginsDir,
    new URL("./worker.ts", import.meta.url),
  );
  logRuntime(
    `conduit runtime listening on ${options.socketPath} ` +
      `(plugins: ${options.pluginsDir}, isolates: ${options.poolSize})`,
  );
  createPluginWatcher(options, {
    readPool: () => pool,
    replacePool: (nextPool) => {
      pool = nextPool;
    },
  });

  const listener = Deno.listen({
    transport: "unix",
    path: options.socketPath,
  });
  await restrictSocketPermissions(
    options.socketPath,
    parseSocketMode(options.socketMode),
  );

  for await (const conn of listener) {
    serveConnection(conn, pool).catch((error) => {
      logRuntimeError("serve connection failed", error);
    });
  }
}

if (import.meta.main) {
  main().catch((error) => {
    logRuntimeError("runtime failed", error);
    Deno.exit(1);
  });
}
