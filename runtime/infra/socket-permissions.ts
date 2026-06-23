/**
 * Unix socket permission helpers.
 *
 * Restricts the runtime IPC socket so only the gateway process user (and
 * optionally group) can connect. World-accessible sockets allow any local
 * user to bypass the gateway and drive plugin execution.
 */
const DEFAULT_SOCKET_MODE = 0o600;

export function parseSocketMode(rawValue: string | undefined): number {
  if (!rawValue) {
    return DEFAULT_SOCKET_MODE;
  }

  const mode = Number.parseInt(rawValue, 8);
  if (!Number.isInteger(mode) || mode < 0) {
    throw new Error(`socket mode must be octal (e.g. "0600"), got ${rawValue}`);
  }
  if ((mode & 0o007) !== 0) {
    throw new Error(`socket mode must not grant world access, got ${rawValue}`);
  }
  return mode;
}

export async function restrictSocketPermissions(
  socketPath: string,
  mode: number,
): Promise<void> {
  await Deno.chmod(socketPath, mode);
}
