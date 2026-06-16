import type { ContextSnapshot, GatewayContext, HookInput, HookOutput } from "./types.ts";
import {
  createHookContext,
  ForwardSignal,
  RejectSignal,
  toContextSnapshot,
} from "./ctx.ts";
import { findPlugin, type LoadedPlugin } from "./loader.ts";
import { computePatch, deepClone } from "./patch.ts";

const CONTINUE: HookOutput = { action: "continue", ctxPatch: {} };

/** Runs a single plugin hook against a cloned ctx and returns the wire result. */
export async function executeHook(
  plugins: LoadedPlugin[],
  input: HookInput,
): Promise<HookOutput> {
  const plugin = findPlugin(plugins, input.pluginId);
  if (!plugin) {
    return { ...CONTINUE };
  }

  const hookFn = resolveHookFn(plugin, input.hook);
  if (!hookFn) {
    return { ...CONTINUE };
  }

  const baseline = deepClone(input.ctx);
  const ctx = createHookContext(deepClone(input.ctx));

  try {
    await hookFn(ctx);
    return buildOutput("continue", baseline, ctx);
  } catch (error) {
    return handleThrownSignal(plugin, input, baseline, ctx, error);
  }
}

type HookFn = (ctx: GatewayContext) => void | Promise<void>;

function resolveHookFn(plugin: LoadedPlugin, hook: HookInput["hook"]): HookFn | undefined {
  const candidate = plugin.module[hook];
  return typeof candidate === "function" ? (candidate as HookFn) : undefined;
}

function handleThrownSignal(
  plugin: LoadedPlugin,
  input: HookInput,
  baseline: ContextSnapshot,
  ctx: GatewayContext,
  error: unknown,
): Promise<HookOutput> | HookOutput {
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

async function handleHookError(
  plugin: LoadedPlugin,
  input: HookInput,
  error: unknown,
): Promise<HookOutput> {
  const onErrorFn = plugin.module.onError;
  if (typeof onErrorFn !== "function") {
    console.error(`plugin ${input.pluginId} ${input.hook} failed:`, error);
    return { ...CONTINUE };
  }

  const errorCtx = createHookContext(deepClone(input.ctx));
  try {
    await onErrorFn(errorCtx, error);
    return { ...CONTINUE };
  } catch (onErrorErr) {
    return outputFromOnErrorSignal(input, onErrorErr);
  }
}

function outputFromOnErrorSignal(input: HookInput, error: unknown): HookOutput {
  if (error instanceof RejectSignal) {
    return {
      action: "reject",
      ctxPatch: {},
      reject: { status: error.status, message: error.message },
    };
  }
  if (error instanceof ForwardSignal) {
    return {
      action: "forward",
      ctxPatch: {},
      forward: { target: error.target },
    };
  }

  console.error(`plugin ${input.pluginId} onError failed:`, error);
  return { ...CONTINUE };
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
