/**
 * Hook execution engine for plugin runtime isolation.
 *
 * This is the central dispatcher that:
 * - Locates the target plugin + hook
 * - Executes it inside an isolated GatewayContext
 * - Captures control-flow signals (reject/forward)
 * - Prevents plugin crashes from propagating to the host
 * - Computes deterministic context patches for Go consumption
 *
 * Execution model guarantees:
 * - A plugin hook can never crash the runtime (all throws are contained)
 * - Side-effects are expressed only via GatewayContext mutations
 * - Control-flow changes are expressed via thrown signals (RejectSignal / ForwardSignal)
 * - Final output is always normalized into HookOutput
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
import { filterPatchByPolicy } from "./acl.ts";
import { findPlugin, type LoadedPlugin } from "../plugins/loader.ts";
import { computePatch, deepClone } from "../patch/patch.ts";

const CONTINUE: HookOutput = { action: "continue", ctxPatch: {} };

/**
 * A plugin hook function signature.
 *
 * Hooks operate on a mutable GatewayContext. Any return value is ignored.
 * Instead, hooks communicate intent by:
 * - mutating ctx (data changes)
 * - throwing RejectSignal (stop request)
 * - throwing ForwardSignal (redirect request)
 */
type HookFn = (ctx: GatewayContext) => void | Promise<void>;

type OnErrorFn = (ctx: GatewayContext, error: unknown) => void | Promise<void>

/**
 * Internal representation of a hook invocation result after isolation.
 *
 * This normalizes all possible plugin outcomes into a single discriminated union:
 * - completed: hook ran successfully with no control-flow interruption
 * - reject: plugin requested request termination
 * - forward: plugin requested request forwarding
 * - failed: unexpected runtime error occurred
 */
type HookExecution =
  | { readonly outcome: "completed" }
  | { readonly outcome: "reject"; readonly reject: RejectInfo }
  | { readonly outcome: "forward"; readonly forward: ForwardInfo }
  | { readonly outcome: "failed"; readonly error: unknown };

/**
 * Executes a single plugin hook in a controlled runtime boundary.
 *
 * Flow:
 * 1. Resolve plugin by ID
 * 2. Clone input context to create an immutable baseline
 * 3. Create a live GatewayContext for plugin mutation
 * 4. Execute hook safely (no throw can escape)
 * 5. Normalize result into HookOutput
 * 6. Compute deterministic context diff (baseline → mutated ctx)
 *
 * If plugin is missing, the call is a no-op and returns `continue`.
 */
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
 * Executes a plugin hook with full isolation guarantees.
 *
 * Responsibilities:
 * - Resolves hook function dynamically
 * - Executes hook in try/catch boundary
 * - Converts thrown control-flow signals into structured outcomes
 * - Ensures all errors are captured as HookExecution (never thrown upward)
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

/**
 * Resolves a hook function from a loaded plugin module.
 *
 * Only valid function exports are accepted.
 * Non-function exports are ignored safely.
 */
function resolveHookFn(
  plugin: LoadedPlugin,
  hook: HookInput["hook"],
): HookFn | undefined {
  const candidate = plugin.module[hook];
  return typeof candidate === "function" ? (candidate as HookFn) : undefined;
}

/**
 * Converts thrown values into structured HookExecution outcomes.
 *
 * Supported control-flow signals:
 * - RejectSignal → request termination with status/message
 * - ForwardSignal → request forwarding to target
 *
 * Any unknown throw is treated as an unhandled plugin failure.
 */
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

/**
 * Translates HookExecution into final HookOutput.
 *
 * Also computes context patch when applicable.
 *
 * Notes:
 * - "completed" may still result in "modify" if ctx was mutated
 * - reject/forward always override normal flow
 * - failed execution delegates to onError handler (if present)
 */
function resolveExecution(
  plugin: LoadedPlugin,
  input: HookInput,
  baseline: ContextSnapshot,
  ctx: GatewayContext,
  execution: HookExecution,
): Promise<HookOutput> | HookOutput {
  switch (execution.outcome) {
    case "completed":
      return buildOutput("continue", plugin, baseline, ctx);
    case "reject":
      return {
        ...buildOutput("reject", plugin, baseline, ctx),
        reject: execution.reject,
      };
    case "forward":
      return {
        ...buildOutput("forward", plugin, baseline, ctx),
        forward: execution.forward,
      };
    case "failed":
      return handleHookError(plugin, input, execution.error);
  }
}

/**
 * Handles unexpected hook failures.
 *
 * Behavior:
 * - If plugin defines onError: execute recovery hook
 * - Otherwise: log error and continue normal pipeline
 *
 * The onError hook runs in a fresh isolated GatewayContext.
 * It can itself trigger reject/forward signals.
 */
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

/**
 * Executes plugin onError handler safely.
 *
 * Ensures:
 * - onError cannot crash runtime
 * - onError control signals are normalized into HookExecution
 */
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

/**
 * Maps onError execution results into final HookOutput.
 *
 * Important:
 * - reject/forward from onError override normal continuation
 * - failed onError is swallowed after logging (fails closed)
 */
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

/**
 * Formats trace prefix for logging.
 *
 * Used to correlate plugin failures with request trace IDs.
 */
function formatTracePrefix(input: HookInput): string {
  return input.ctx.traceId ? `[trace:${input.ctx.traceId}]` : "[trace:unknown]";
}

/**
 * Builds final HookOutput from execution result and context diff.
 *
 * Key behavior:
 * - Computes raw patch as diff(baseline → mutated context)
 * - ACL-filters to allowed policy sections (sole enforcement layer)
 * - Emits structured violations for stripped sections
 * - If action is "continue" but clean patch is non-empty → upgrades to "modify"
 */
function buildOutput(
  action: HookOutput["action"],
  plugin: LoadedPlugin,
  baseline: ContextSnapshot,
  ctx: GatewayContext,
): HookOutput {
  const rawPatch = computePatch(baseline, toContextSnapshot(ctx));
  const { cleanPatch, violations } = filterPatchByPolicy(
    plugin.id,
    plugin.policy,
    rawPatch,
  );

  const output: HookOutput = {
    action: action === "continue" && hasPatchKeys(cleanPatch)
      ? "modify"
      : action,
    ctxPatch: cleanPatch,
  };

  if (violations.length > 0) {
    output.violations = violations;
  }

  return output;
}

function hasPatchKeys(patch: ContextSnapshot): boolean {
  return Object.keys(patch).length > 0;
}
