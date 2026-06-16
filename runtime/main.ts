import { serveConnection } from "./ipc.ts";
import { createPluginWatcher } from "./plugin-watcher.ts";
import { WorkerPool } from "./pool.ts";
import { logRuntime, logRuntimeError } from "./runtime-logger.ts";
import { parseArgs } from "./runtime-options.ts";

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
