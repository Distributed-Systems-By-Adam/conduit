import type { ContextSnapshot, GatewayContext, HookInput, HookOutput } from "./types.ts";
import {
  createHookContext,
  ForwardSignal,
  RejectSignal,
  toContextSnapshot,
} from "./ctx.ts";
import { findPlugin, loadPlugins, type LoadedPlugin } from "./loader.ts";
import { computePatch, deepClone } from "./patch.ts";

const FRAME_HEADER_SIZE = 4;
const MAX_MESSAGE_BYTES = 16 * 1024 * 1024;

interface RuntimeOptions {
  socketPath: string;
  pluginsDir: string;
}

let plugins: LoadedPlugin[] = [];

function parseArgs(args: string[]): RuntimeOptions {
  const options: RuntimeOptions = {
    socketPath: "/tmp/conduit.sock",
    pluginsDir: "./plugins",
  };

  for (let index = 0; index < args.length; index++) {
    const arg = args[index];
    if (arg === "--socket-path") {
      options.socketPath = args[++index] ?? options.socketPath;
    } else if (arg === "--plugins-dir") {
      options.pluginsDir = args[++index] ?? options.pluginsDir;
    }
  }

  return options;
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

async function handleHook(input: HookInput): Promise<HookOutput> {
  const plugin = findPlugin(plugins, input.pluginId);
  if (!plugin) {
    return { action: "continue", ctxPatch: {} };
  }

  const hookFn = plugin.module[input.hook] as
    | ((ctx: GatewayContext) => void | Promise<void>)
    | undefined;
  if (typeof hookFn !== "function") {
    return { action: "continue", ctxPatch: {} };
  }

  const baseline = deepClone(input.ctx);
  const ctx = createHookContext(deepClone(input.ctx));

  try {
    await hookFn(ctx);
    return buildOutput("continue", baseline, ctx);
  } catch (error) {
    if (error instanceof RejectSignal) {
      return {
        ...buildOutput("reject", baseline, ctx),
        reject: { status: error.status, message: error.message },
      };
    }
    if (error instanceof ForwardSignal) {
      return {
        ...buildOutput("forward", baseline, ctx),
        forward: { target: error.target },
      };
    }

    return handleHookError(plugin, input, error);
  }
}

async function handleHookError(
  plugin: LoadedPlugin,
  input: HookInput,
  error: unknown,
): Promise<HookOutput> {
  const onErrorFn = plugin.module.onError;
  if (typeof onErrorFn !== "function") {
    console.error(`plugin ${input.pluginId} ${input.hook} failed:`, error);
    return { action: "continue", ctxPatch: {} };
  }

  const errorCtx = createHookContext(deepClone(input.ctx));
  try {
    await onErrorFn(errorCtx, error);
    return { action: "continue", ctxPatch: {} };
  } catch (onErrorErr) {
    if (onErrorErr instanceof RejectSignal) {
      return {
        action: "reject",
        ctxPatch: {},
        reject: { status: onErrorErr.status, message: onErrorErr.message },
      };
    }
    if (onErrorErr instanceof ForwardSignal) {
      return {
        action: "forward",
        ctxPatch: {},
        forward: { target: onErrorErr.target },
      };
    }

    console.error(`plugin ${input.pluginId} onError failed:`, onErrorErr);
    return { action: "continue", ctxPatch: {} };
  }
}

function buildOutput(
  action: HookOutput["action"],
  baseline: ContextSnapshot,
  ctx: GatewayContext,
): HookOutput {
  const ctxPatch = computePatch(baseline, toContextSnapshot(ctx));
  const hasPatch = Object.keys(ctxPatch).length > 0;
  if (action === "continue" && hasPatch) {
    return { action: "modify", ctxPatch };
  }
  return { action, ctxPatch };
}

async function serveConnection(conn: Deno.Conn): Promise<void> {
  try {
    while (true) {
      const payload = await readFrame(conn);
      const input = decodeHookInput(payload);
      const output = await handleHook(input);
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

async function main(): Promise<void> {
  const options = parseArgs(Deno.args);
  plugins = await loadPlugins(options.pluginsDir);
  console.log(
    `conduit runtime listening on ${options.socketPath} ` +
      `(plugins: ${options.pluginsDir}, loaded: ${plugins.length})`,
  );

  const listener = Deno.listen({
    transport: "unix",
    path: options.socketPath,
  });

  for await (const conn of listener) {
    serveConnection(conn).catch((error) => {
      console.error("serve connection failed:", error);
    });
  }
}

if (import.meta.main) {
  main().catch((error) => {
    console.error("runtime failed:", error);
    Deno.exit(1);
  });
}
