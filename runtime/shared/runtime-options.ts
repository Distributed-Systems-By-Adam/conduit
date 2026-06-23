/**
 * Runtime CLI option parsing.
 *
 * Parses socket path, plugins directory, and pool size flags with sane defaults
 * so runtime startup behavior is deterministic across run modes.
 */
const DEFAULT_SOCKET_PATH = "/tmp/conduit.sock";
const DEFAULT_PLUGINS_DIR = "./plugins";
const DEFAULT_POOL_SIZE = 4;
const DEFAULT_SOCKET_MODE = "0600";

export interface RuntimeOptions {
  socketPath: string;
  socketMode: string;
  pluginsDir: string;
  poolSize: number;
}

export function parseArgs(args: string[]): RuntimeOptions {
  const options: RuntimeOptions = {
    socketPath: DEFAULT_SOCKET_PATH,
    socketMode: DEFAULT_SOCKET_MODE,
    pluginsDir: DEFAULT_PLUGINS_DIR,
    poolSize: DEFAULT_POOL_SIZE,
  };

  for (let index = 0; index < args.length; index++) {
    const arg = args[index];
    if (arg === "--socket-path") {
      options.socketPath = args[++index] ?? options.socketPath;
      continue;
    }
    if (arg === "--socket-mode") {
      options.socketMode = args[++index] ?? options.socketMode;
      continue;
    }
    if (arg === "--plugins-dir") {
      options.pluginsDir = args[++index] ?? options.pluginsDir;
      continue;
    }
    if (arg === "--pool-size") {
      options.poolSize = parsePoolSize(args[++index], options.poolSize);
    }
  }

  return options;
}

function parsePoolSize(rawValue: string | undefined, fallback: number): number {
  const parsedPoolSize = Number.parseInt(rawValue ?? "", 10);
  return Number.isInteger(parsedPoolSize) && parsedPoolSize > 0
    ? parsedPoolSize
    : fallback;
}
