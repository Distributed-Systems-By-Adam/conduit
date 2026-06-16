/**
 * Hook context factory.
 *
 * Wraps serialized snapshots into the plugin-facing GatewayContext API and
 * converts mutated context state back into a serializable snapshot.
 */
import type { ContextSnapshot, GatewayContext } from "../shared/types.ts";
import {
  createResponseBuilder,
  createStateStore,
  toBackingData,
} from "./adapters.ts";
import { createLogger } from "../infra/logger.ts";
import { freezeRequest } from "./object-utils.ts";
import {
  createForward,
  createReject,
  ForwardSignal,
  RejectSignal,
} from "./signals.ts";
import { createServices } from "./services.ts";

export { ForwardSignal, RejectSignal };

/** Wraps a serialized ctx snapshot with the hook-time API surface. */
export function createHookContext(snapshot: ContextSnapshot): GatewayContext {
  return {
    request: freezeRequest(snapshot.request),
    response: createResponseBuilder(snapshot.response),
    state: createStateStore(snapshot.state),
    user: snapshot.user,
    config: snapshot.config ?? {},
    traceId: snapshot.traceId,
    log: createLogger(snapshot.traceId),
    services: createServices(),
    reject: createReject(),
    forward: createForward(),
  };
}

/** Minimal ctx for plugin onLoad lifecycle hooks. */
export function createLoadContext(
  config: Record<string, unknown> = {},
): GatewayContext {
  return {
    state: createStateStore({}),
    config,
    log: createLogger(),
    services: createServices(),
    reject: createReject(),
    forward: createForward(),
  };
}

/**
 * Extracts the plain, diffable snapshot from a hook-time ctx.
 *
 * Only backing data from runtime-managed adapters is emitted so patch generation
 * reflects controlled response/state mutations.
 */
export function toContextSnapshot(ctx: GatewayContext): ContextSnapshot {
  return {
    request: ctx.request as Record<string, unknown> | undefined,
    response: toBackingData(ctx.response),
    state: toBackingData(ctx.state),
    user: ctx.user,
    config: ctx.config,
    traceId: ctx.traceId,
  };
}
