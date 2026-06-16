/**
 * Go-runtime IPC framing server.
 *
 * Reads length-prefixed HookInput frames from a Unix socket connection,
 * executes through the worker pool, and writes HookOutput frames back.
 */
import type { HookInput, HookOutput } from "../shared/types.ts";
import { WorkerPool } from "../core/pool.ts";

const FRAME_HEADER_SIZE = 4;
const MAX_MESSAGE_BYTES = 16 * 1024 * 1024;
const CONNECTION_CLOSED_MESSAGE = "connection closed";

export async function serveConnection(
  conn: Deno.Conn,
  pool: WorkerPool,
): Promise<void> {
  try {
    while (true) {
      const payload = await readFrame(conn);
      const input = decodeHookInput(payload);
      const output = await pool.execute(input);
      await writeFrame(conn, encodeHookOutput(output));
    }
  } catch (error) {
    if (isConnectionClosedError(error)) {
      return;
    }
    console.error("connection error:", error);
  } finally {
    conn.close();
  }
}

function isConnectionClosedError(error: unknown): boolean {
  return error instanceof Error &&
    error.message.includes(CONNECTION_CLOSED_MESSAGE);
}

async function readFrame(conn: Deno.Conn): Promise<Uint8Array> {
  const headerBuffer = new Uint8Array(FRAME_HEADER_SIZE);
  await readExact(conn, headerBuffer);

  const payloadSize = new DataView(headerBuffer.buffer).getUint32(0);
  if (payloadSize === 0) {
    throw new Error("empty frame body");
  }
  if (payloadSize > MAX_MESSAGE_BYTES) {
    throw new Error(
      `frame size ${payloadSize} exceeds max ${MAX_MESSAGE_BYTES}`,
    );
  }

  const payload = new Uint8Array(payloadSize);
  await readExact(conn, payload);
  return payload;
}

async function readExact(conn: Deno.Conn, buffer: Uint8Array): Promise<void> {
  let offset = 0;
  while (offset < buffer.length) {
    const chunkSize = await conn.read(buffer.subarray(offset));
    if (chunkSize === null) {
      throw new Error("connection closed while reading frame");
    }
    offset += chunkSize;
  }
}

async function writeFrame(conn: Deno.Conn, payload: Uint8Array): Promise<void> {
  if (payload.length > MAX_MESSAGE_BYTES) {
    throw new Error(
      `message size ${payload.length} exceeds max ${MAX_MESSAGE_BYTES}`,
    );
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
