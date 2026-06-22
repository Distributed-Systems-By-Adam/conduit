/**
 * NestJS-style colored log formatting for the Deno runtime.
 *
 * Produces lines that visually match the Go gateway's NestJS-style handler so
 * the combined stdout stream reads as one consistent log:
 *
 *   [Conduit] PID  - TIMESTAMP   LEVEL [Context] message meta
 */
export type LogLevel = "log" | "warn" | "error" | "debug";

const COLOR = {
  reset: "\x1b[0m",
  red: "\x1b[31m",
  green: "\x1b[32m",
  yellow: "\x1b[33m",
  magenta: "\x1b[35m",
  dim: "\x1b[90m",
} as const;

const LEVEL_COLOR: Record<LogLevel, string> = {
  log: COLOR.green,
  warn: COLOR.yellow,
  error: COLOR.red,
  debug: COLOR.magenta,
};

const LEVEL_LABEL: Record<LogLevel, string> = {
  log: "LOG",
  warn: "WARN",
  error: "ERROR",
  debug: "DEBUG",
};

const APP_NAME = "Conduit";
const LEVEL_WIDTH = 5;

let colorCache: boolean | null = null;

function colorEnabled(): boolean {
  if (colorCache === null) {
    try {
      colorCache = Deno.env.get("NO_COLOR") === undefined;
    } catch {
      colorCache = true;
    }
  }
  return colorCache;
}

function paint(text: string, color: string): string {
  return colorEnabled() ? `${color}${text}${COLOR.reset}` : text;
}

function formatTimestamp(date: Date): string {
  return date.toLocaleString("en-US", {
    month: "2-digit",
    day: "2-digit",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
    second: "2-digit",
    hour12: true,
  });
}

function formatMeta(meta: unknown): string {
  if (meta === undefined || meta === null || meta === "") {
    return "";
  }
  if (meta instanceof Error) {
    return meta.stack ?? meta.message;
  }
  if (typeof meta === "string") {
    return meta;
  }
  try {
    return JSON.stringify(meta);
  } catch {
    return String(meta);
  }
}

/** Builds a single NestJS-style log line (without a trailing newline). */
export function formatLogLine(
  level: LogLevel,
  context: string,
  message: string,
  meta?: unknown,
): string {
  const levelColor = LEVEL_COLOR[level];
  const prefix = paint(`[${APP_NAME}] ${Deno.pid}  -`, levelColor);
  const timestamp = paint(formatTimestamp(new Date()), COLOR.dim);
  const levelTag = paint(LEVEL_LABEL[level].padStart(LEVEL_WIDTH), levelColor);
  const contextTag = paint(`[${context}]`, COLOR.yellow);
  const body = paint(message, levelColor);

  const metaText = formatMeta(meta);
  const tail = metaText ? ` ${paint(metaText, COLOR.dim)}` : "";

  return `${prefix} ${timestamp} ${levelTag} ${contextTag} ${body}${tail}`;
}
