import { join } from "node:path";
import { pathToFileURL } from "node:url";
import { createLoadContext } from "./ctx.ts";
import type { GatewayContext } from "./types.ts";

const numericPrefixPattern = /^(\d+)-.+\.ts$/;

export interface PluginModule {
  onLoad?: (ctx: GatewayContext) => void | Promise<void>;
  beforeRequest?: (ctx: GatewayContext) => void | Promise<void>;
  afterResponse?: (ctx: GatewayContext) => void | Promise<void>;
  onError?: (ctx: GatewayContext, error: unknown) => void | Promise<void>;
}

export interface LoadedPlugin {
  id: string;
  filename: string;
  module: PluginModule;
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
    const pluginModule = (imported.default ?? imported) as PluginModule;
    loaded.push({
      id: filename.replace(/\.ts$/, ""),
      filename,
      module: pluginModule,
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
