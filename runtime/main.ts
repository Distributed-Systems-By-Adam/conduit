import type { HookInput, HookOutput } from "./types.ts";
import { WorkerPool } from "./pool.ts";

const FRAME_HEADER_SIZE = 4;
const MAX_MESSAGE_BYTES = 16 * 1024 * 1024;
const DEFAULT_POOL_SIZE = 4;
const RELOAD_DEBOUNCE_MS = 250;

interface RuntimeOptions {
  socketPath: string;
  pluginsDir: string;
  poolSize: number;
}

function parseArgs(args: string[]): RuntimeOptions {
  const options: RuntimeOptions = {
    socketPath: "/tmp/conduit.sock",
    pluginsDir: "./plugins",
    poolSize: DEFAULT_POOL_SIZE,
  };

  for (let index = 0; index < args.length; index++) {
    const arg = args[index];
    if (arg === "--socket-path") {
      options.socketPath = args[++index] ?? options.socketPath;
    } else if (arg === "--plugins-dir") {
      options.pluginsDir = args[++index] ?? options.pluginsDir;
    } else if (arg === "--pool-size") {
      options.poolSize = parsePoolSize(args[++index], options.poolSize);
    }
  }

  return options;
}

function parsePoolSize(raw: string | undefined, fallback: number): number {
  const parsed = Number.parseInt(raw ?? "", 10);
  return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
}

async function readFrame(conn: Deno.Conn): Promise<Uint8Array> {
  const header = new Uint8Array(FRAME_HEADER_SIZE);
  await readExact(conn, header);

  const size = new DataView(header.buffer).getUint32(0);
  if (size === 0) {
    throw new Error("empty frame body");
  }
  if (size > MAX_MESSAGE_BYTES) {
    throw new Error(`frame size ${size} exceeds max ${MAX_MESSAGE_BYTES}`);
  }

  const payload = new Uint8Array(size);
  await readExact(conn, payload);
  return payload;
}

async function readExact(conn: Deno.Conn, buffer: Uint8Array): Promise<void> {
  let offset = 0;
  while (offset < buffer.length) {
    const read = await conn.read(buffer.subarray(offset));
    if (read === null) {
      throw new Error("connection closed while reading frame");
    }
    offset += read;
  }
}

async function writeFrame(conn: Deno.Conn, payload: Uint8Array): Promise<void> {
  if (payload.length > MAX_MESSAGE_BYTES) {
    throw new Error(`message size ${payload.length} exceeds max ${MAX_MESSAGE_BYTES}`);
  }

  const header = new Uint8Array(FRAME_HEADER_SIZE);
  new DataView(header.buffer).setUint32(0, payload.length);
  await conn.write(header);
  await conn.write(payload);
}

function decodeHookInput(payload: Uint8Array): HookInput {
  const text = new TextDecoder().decode(payload);
  return JSON.parse(text) as HookInput;
}

function encodeHookOutput(output: HookOutput): Uint8Array {
  const text = JSON.stringify(output);
  return new TextEncoder().encode(text);
}

async function serveConnection(conn: Deno.Conn, pool: WorkerPool): Promise<void> {
  try {
    while (true) {
      const payload = await readFrame(conn);
      const input = decodeHookInput(payload);
      const output = await pool.execute(input);
      await writeFrame(conn, encodeHookOutput(output));
    }
  } catch (error) {
    if (error instanceof Error && error.message.includes("connection closed")) {
      return;
    }
    console.error("connection error:", error);
  } finally {
    conn.close();
  }
}

function shouldReloadPlugins(event: Deno.FsEvent): boolean {
  if (event.kind === "any") {
    return true;
  }
  if (event.kind === "create" || event.kind === "modify" || event.kind === "remove") {
    return event.paths.some((path) => path.endsWith(".ts"));
  }
  return false;
}

function logRuntime(message: string, meta?: unknown): void {
  if (meta === undefined) {
    console.log(`[runtime] ${message}`);
    return;
  }
  console.log(`[runtime] ${message}`, meta);
}

function logRuntimeError(message: string, error: unknown): void {
  console.error(`[runtime] ${message}`, error);
}

function createPluginWatcher(
  options: RuntimeOptions,
  readPool: () => WorkerPool,
  replacePool: (pool: WorkerPool) => void,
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
      void reloadPlugins();
    }, RELOAD_DEBOUNCE_MS);
  };

  const reloadPlugins = async (): Promise<void> => {
    if (reloadInFlight) {
      return;
    }
    reloadInFlight = true;
    try {
      logRuntime("plugin change detected, reloading worker pool");
      const nextPool = await WorkerPool.create(
        options.poolSize,
        options.pluginsDir,
        new URL("./worker.ts", import.meta.url),
      );
      const previousPool = readPool();
      replacePool(nextPool);
      previousPool.close();
      logRuntime("hot reload complete");
    } catch (error) {
      logRuntimeError("hot reload failed, keeping previous plugin pool", error);
    } finally {
      reloadInFlight = false;
    }
  };

  void (async () => {
    try {
      for await (const event of watcher) {
        if (shouldReloadPlugins(event)) {
          scheduleReload();
        }
      }
    } catch (error) {
      logRuntimeError("plugin watcher stopped", error);
    }
  })();
}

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
  createPluginWatcher(
    options,
    () => pool,
    (nextPool) => {
      pool = nextPool;
    },
  );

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
