/**
 * Hook context factory.
 *
 * Wraps serialized snapshots into the plugin-facing GatewayContext API and
 * converts staged writes back into a serializable snapshot for patch emission.
 */
import type { ContextSnapshot, GatewayContext } from "../shared/types.ts";
import {
  createLoadStateStore,
  createResponseBuilder,
  createStateStore,
  toBackingData,
} from "./adapters.ts";
import { createLogger } from "../infra/logger.ts";
import { asRecord, freezeRequest } from "./object-utils.ts";
import {
  createForward,
  createReject,
  ForwardSignal,
  RejectSignal,
} from "./signals.ts";
import { createServices } from "./services.ts";
import { deepClone } from "../patch/patch.ts";
import { createWriteStage, mergeStagedSnapshot } from "./staged.ts";
import { getStagedInternals, STAGED_INTERNALS } from "./staged-internals.ts";

export { ForwardSignal, RejectSignal };

/**
 * Builds the plugin-facing GatewayContext from a snapshot.
 *
 * **Committed-read / staged-write:** within a single hook, all reads reflect
 * the context as committed before this hook started. All writes are proposals
 * that take effect only after the hook returns and the gateway commits the patch.
 */
export function createHookContext(snapshot: ContextSnapshot): GatewayContext {
  const readView = deepClone(snapshot);
  const writeStage = createWriteStage(asRecord(readView.response));

  const ctx: GatewayContext & Record<symbol, unknown> = {
    request: freezeRequest(readView.request),
    response: createResponseBuilder(readView.response, writeStage),
    state: createStateStore(readView.state, writeStage),
    config: readView.config ?? {},
    traceId: readView.traceId,
    log: createLogger(snapshot.traceId),
    services: createServices(),
    reject: createReject(),
    forward: createForward(),
  };

  Object.defineProperty(ctx, "user", {
    enumerable: true,
    configurable: true,
    get(): Record<string, unknown> | undefined {
      return readView.user;
    },
    set(value: Record<string, unknown> | undefined): void {
      writeStage.userWritten = true;
      writeStage.user = value;
    },
  });

  ctx[STAGED_INTERNALS] = { readView, writeStage };
  return ctx;
}

/**
 * Builds the plugin-facing GatewayContext for onLoad hooks.
 *
 * onLoad runs outside the request patch pipeline; state mutations are local
 * to startup and do not use staged-write semantics.
 */
export function createLoadContext(
  config: Record<string, unknown> = {},
): GatewayContext {
  return {
    state: createLoadStateStore(),
    config,
    log: createLogger(),
    services: createServices(),
    reject: createReject(),
    forward: createForward(),
  };
}

/**
 * Converts a hook-time GatewayContext into a plain snapshot for patch diffing.
 *
 * Merges committed readView with staged writes. Runtime-only helpers are omitted.
 */
export function toContextSnapshot(ctx: GatewayContext): ContextSnapshot {
  const staged = getStagedInternals(ctx);
  if (staged) {
    return mergeStagedSnapshot(staged.readView, staged.writeStage);
  }

  return {
    request: ctx.request as Record<string, unknown> | undefined,
    response: toBackingData(ctx.response),
    state: toBackingData(ctx.state),
    user: ctx.user,
    config: ctx.config,
    traceId: ctx.traceId,
  };
}
