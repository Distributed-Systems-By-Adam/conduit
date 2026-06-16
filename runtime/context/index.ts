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

/**
 * Builds the plugin-facing GatewayContext from a snapshot.
 *
 * Converts an immutable execution snapshot into the runtime API exposed to
 * plugins, enforcing mutability boundaries and injecting runtime utilities.
 *
 * - request: frozen read-only input
 * - response: mutable builder for output diff
 * - state: mutable cross-hook store
 * - log/services: runtime-only (not part of snapshot diff)
 * - reject/forward: control-flow signals (thrown)
 */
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

/**
 * Builds the plugin-facing GatewayContext for onLoad hooks.
 *
 * Called once per plugin load cycle with no active request, so only startup
 * utilities are exposed. All plugins share the same context instance.
 *
 * - state: mutable store for load-time initialization data
 * - config: gateway config snapshot (empty by default)
 * - log/services: runtime-only helpers for setup work
 * - reject/forward: present for API parity but unused during onLoad
 */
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
 * Converts a hook-time GatewayContext back into a plain snapshot.
 *
 * Unwraps runtime adapters so patch computation can diff only controlled
 * mutations against the pre-hook baseline.
 *
 * - request: passed through as plain data (already frozen at hook entry)
 * - response/state: backing records extracted from builder/store adapters
 * - user/config/traceId: passed through unchanged
 * - log/services/reject/forward: omitted (not part of the wire snapshot)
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
