/**
 * IPC Framing Server (Go-runtime compatible)
 *
 * Bridges an IPC transport to a worker pool: decodes length-prefixed
 * JSON frames into HookInput, executes via WorkerPool, encodes the
 * HookOutput response, and writes it back framed.
 *
 * Frame format: [4-byte big-endian Uint32 length][UTF-8 JSON payload]
 *
 * Per connection, frames are read/executed/written sequentially in a
 * loop until the peer closes the connection or a fatal I/O/parse error
 * occurs (connection is always closed in `finally`). This is strict
 * request-response — no streaming, no pipelining.
 *
 * Constraints: empty frames are rejected; payloads over
 * MAX_MESSAGE_BYTES (16 MiB) are rejected on both read and write.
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

/**
 * Reads a single length-prefixed frame from the connection.
 *
 * Frame format:
 *   [4-byte length][payload bytes]
 *
 * Enforces:
 * - Non-zero payload
 * - Max size limit (MAX_MESSAGE_BYTES)
 * - Exact read semantics (no partial frame return)
 */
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
