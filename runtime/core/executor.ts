/**
 * Hook execution engine for loaded plugins.
 *
 * Builds hook context, dispatches plugin hook functions, maps runtime control
 * signals to HookOutput actions, and computes ctx patches for Go.
 */
import type {
  ContextSnapshot,
  ForwardInfo,
  GatewayContext,
  HookInput,
  HookOutput,
  RejectInfo,
} from "../shared/types.ts";
import {
  createHookContext,
  ForwardSignal,
  RejectSignal,
  toContextSnapshot,
} from "../context/index.ts";
import { findPlugin, type LoadedPlugin } from "../plugins/loader.ts";
import { computePatch, deepClone } from "../patch/patch.ts";

const CONTINUE: HookOutput = { action: "continue", ctxPatch: {} };

type HookFn = (ctx: GatewayContext) => void | Promise<void>;

/** Normalized outcome of an isolated plugin hook invocation. */
type HookExecution =
  | { readonly outcome: "completed" }
  | { readonly outcome: "reject"; readonly reject: RejectInfo }
  | { readonly outcome: "forward"; readonly forward: ForwardInfo }
  | { readonly outcome: "failed"; readonly error: unknown };

/** Runs a single plugin hook against a cloned ctx and returns the wire result. */
export async function executeHook(
  plugins: LoadedPlugin[],
  input: HookInput,
): Promise<HookOutput> {
  const plugin = findPlugin(plugins, input.pluginId);
  if (!plugin) {
    return { ...CONTINUE };
  }

  const baseline = deepClone(input.ctx);
  const ctx = createHookContext(deepClone(input.ctx));
  const execution = await safeExecute(plugin, input.hook, ctx);
  return resolveExecution(plugin, input, baseline, ctx, execution);
}

/**
 * safeExecute isolates one plugin hook call: control-flow signals and unexpected
 * throws are captured so a single plugin can never crash the runtime isolate.
 */
async function safeExecute(
  plugin: LoadedPlugin,
  hook: HookInput["hook"],
  ctx: GatewayContext,
): Promise<HookExecution> {
  const hookFn = resolveHookFn(plugin, hook);
  if (!hookFn) {
    return { outcome: "completed" };
  }
  try {
    await hookFn(ctx);
    return { outcome: "completed" };
  } catch (error) {
    return classifyThrow(error);
  }
}

function resolveHookFn(
  plugin: LoadedPlugin,
  hook: HookInput["hook"],
): HookFn | undefined {
  const candidate = plugin.module[hook];
  return typeof candidate === "function" ? (candidate as HookFn) : undefined;
}

function classifyThrow(error: unknown): HookExecution {
  if (error instanceof RejectSignal) {
    return {
      outcome: "reject",
      reject: { status: error.status, message: error.message },
    };
  }
  if (error instanceof ForwardSignal) {
    return { outcome: "forward", forward: { target: error.target } };
  }
  return { outcome: "failed", error };
}

function resolveExecution(
  plugin: LoadedPlugin,
  input: HookInput,
  baseline: ContextSnapshot,
  ctx: GatewayContext,
  execution: HookExecution,
): Promise<HookOutput> | HookOutput {
  switch (execution.outcome) {
    case "completed":
      return buildOutput("continue", baseline, ctx);
    case "reject":
      return {
        ...buildOutput("reject", baseline, ctx),
        reject: execution.reject,
      };
    case "forward":
      return {
        ...buildOutput("forward", baseline, ctx),
        forward: execution.forward,
      };
    case "failed":
      return handleHookError(plugin, input, execution.error);
  }
}

async function handleHookError(
  plugin: LoadedPlugin,
  input: HookInput,
  error: unknown,
): Promise<HookOutput> {
  const onErrorFn = plugin.module.onError;
  if (typeof onErrorFn !== "function") {
    console.error(
      formatTracePrefix(input),
      `plugin ${input.pluginId} ${input.hook} failed:`,
      error,
    );
    return { ...CONTINUE };
  }

  const errorCtx = createHookContext(deepClone(input.ctx));
  const execution = await safeRunOnError(onErrorFn, errorCtx, error);
  return onErrorExecutionToOutput(input, execution);
}

type OnErrorFn = (ctx: GatewayContext, error: unknown) => void | Promise<void>;

async function safeRunOnError(
  onErrorFn: OnErrorFn,
  ctx: GatewayContext,
  error: unknown,
): Promise<HookExecution> {
  try {
    await onErrorFn(ctx, error);
    return { outcome: "completed" };
  } catch (thrown) {
    return classifyThrow(thrown);
  }
}

function onErrorExecutionToOutput(
  input: HookInput,
  execution: HookExecution,
): HookOutput {
  switch (execution.outcome) {
    case "reject":
      return { action: "reject", ctxPatch: {}, reject: execution.reject };
    case "forward":
      return { action: "forward", ctxPatch: {}, forward: execution.forward };
    case "failed":
      console.error(
        formatTracePrefix(input),
        `plugin ${input.pluginId} onError failed:`,
        execution.error,
      );
      return { ...CONTINUE };
    case "completed":
      return { ...CONTINUE };
  }
}

function formatTracePrefix(input: HookInput): string {
  return input.ctx.traceId ? `[trace:${input.ctx.traceId}]` : "[trace:unknown]";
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
