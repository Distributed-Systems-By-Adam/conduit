/**
 * Plugin discovery and load pipeline.
 *
 * Lists plugin files, enforces module ABI shape, imports modules in deterministic
 * order, and runs onLoad hooks with a runtime-managed load context.
 */
import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { createLoadContext } from "../context/index.ts";
import type {
  GatewayContext,
  PluginPolicy,
  WritableSection,
} from "../shared/types.ts";

const numericPrefixPattern = /^(\d+)-.+\.ts$/;

const ALLOWED_HOOK_KEYS = new Set([
  "onLoad",
  "beforeRequest",
  "afterResponse",
  "onError",
]);

const WRITABLE_SECTIONS = new Set<WritableSection>([
  "request",
  "response",
  "state",
  "user",
]);

const DEFAULT_POLICY_WRITES: WritableSection[] = ["state", "response"];

export interface PluginModule {
  onLoad?: (ctx: GatewayContext) => void | Promise<void>;
  beforeRequest?: (ctx: GatewayContext) => void | Promise<void>;
  afterResponse?: (ctx: GatewayContext) => void | Promise<void>;
  onError?: (ctx: GatewayContext, error: unknown) => void | Promise<void>;
}

/** Raised when a plugin file violates the load-time ABI contract. */
export class PluginValidationError extends Error {
  constructor(filename: string, reason: string) {
    super(`invalid plugin "${filename}": ${reason}`);
    this.name = "PluginValidationError";
  }
}

export interface LoadedPlugin {
  id: string;
  filename: string;
  module: PluginModule;
  policy: PluginPolicy;
}

interface PluginSortKey {
  filename: string;
  order: number;
  name: string;
}

/** Discovers plugins, orders them, imports modules, and runs onLoad. */
export async function loadPlugins(pluginsDir: string): Promise<LoadedPlugin[]> {
  const filenames = await listPluginFiles(pluginsDir);
  const sorted = sortPluginFilenames(filenames);
  const loaded: LoadedPlugin[] = [];

  for (const filename of sorted) {
    const absolutePath = join(pluginsDir, filename);
    const imported = await import(pathToFileURL(absolutePath).href);
    const pluginModule = validatePluginModule(filename, imported.default);
    const policy = resolvePluginPolicy(filename, imported.policy);
    loaded.push({
      id: filename.replace(/\.ts$/, ""),
      filename,
      module: pluginModule,
      policy,
    });
  }

  const loadContext = createLoadContext();
  for (const plugin of loaded) {
    if (typeof plugin.module.onLoad === "function") {
      await plugin.module.onLoad(loadContext);
    }
  }

  return loaded;
}

/** Enforces the plugin ABI: a default export object exposing only known hooks. */
function validatePluginModule(
  filename: string,
  defaultExport: unknown,
): PluginModule {
  if (!isPluginObject(defaultExport)) {
    throw new PluginValidationError(
      filename,
      "missing a default export object",
    );
  }
  assertOnlyKnownHooks(filename, defaultExport);
  assertHooksAreCallable(filename, defaultExport);
  return defaultExport as PluginModule;
}

function isPluginObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function assertOnlyKnownHooks(
  filename: string,
  module: Record<string, unknown>,
): void {
  const unknownKeys = Object.keys(module).filter(
    (key) => !ALLOWED_HOOK_KEYS.has(key),
  );
  if (unknownKeys.length > 0) {
    throw new PluginValidationError(
      filename,
      `unknown export keys: ${unknownKeys.join(", ")}`,
    );
  }
}

function assertHooksAreCallable(
  filename: string,
  module: Record<string, unknown>,
): void {
  for (const key of Object.keys(module)) {
    if (typeof module[key] !== "function") {
      throw new PluginValidationError(
        filename,
        `hook "${key}" must be a function`,
      );
    }
  }
}

function resolvePluginPolicy(
  filename: string,
  policyExport: unknown,
): PluginPolicy {
  if (policyExport === undefined) {
    console.log(
      `plugin "${filename}" has no policy; defaulting to state+response only`,
    );
    return { writes: [...DEFAULT_POLICY_WRITES] };
  }

  return validatePluginPolicy(filename, policyExport);
}

function validatePluginPolicy(
  filename: string,
  policyExport: unknown,
): PluginPolicy {
  if (!isPluginObject(policyExport)) {
    throw new PluginValidationError(
      filename,
      "policy export must be an object",
    );
  }

  const writes = policyExport.writes;
  if (!Array.isArray(writes)) {
    throw new PluginValidationError(
      filename,
      "policy.writes must be an array",
    );
  }

  if (writes.length === 0) {
    throw new PluginValidationError(
      filename,
      "policy.writes must not be empty",
    );
  }

  const validatedWrites: WritableSection[] = [];
  for (const section of writes) {
    if (!isWritableSection(section)) {
      throw new PluginValidationError(
        filename,
        `policy.writes contains invalid section: ${String(section)}`,
      );
    }
    validatedWrites.push(section);
  }

  return { writes: validatedWrites };
}

function isWritableSection(value: unknown): value is WritableSection {
  return typeof value === "string" &&
    WRITABLE_SECTIONS.has(value as WritableSection);
}

async function listPluginFiles(pluginsDir: string): Promise<string[]> {
  const filenames: string[] = [];
  for await (const entry of Deno.readDir(pluginsDir)) {
    if (entry.isFile && entry.name.endsWith(".ts")) {
      filenames.push(entry.name);
    }
  }
  return filenames;
}

function sortPluginFilenames(filenames: string[]): string[] {
  const keys = filenames.map((filename) => toSortKey(filename));
  keys.sort(compareSortKeys);
  return keys.map((key) => key.filename);
}

function toSortKey(filename: string): PluginSortKey {
  const match = filename.match(numericPrefixPattern);
  if (match) {
    return {
      filename,
      order: Number.parseInt(match[1], 10),
      name: filename,
    };
  }

  return {
    filename,
    order: Number.MAX_SAFE_INTEGER,
    name: filename,
  };
}

function compareSortKeys(left: PluginSortKey, right: PluginSortKey): number {
  if (left.order !== right.order) {
    return left.order - right.order;
  }
  return left.name.localeCompare(right.name);
}

/** Returns a plugin by id or undefined when not loaded. */
export function findPlugin(
  plugins: LoadedPlugin[],
  pluginId: string,
): LoadedPlugin | undefined {
  return plugins.find((plugin) => plugin.id === pluginId);
}
