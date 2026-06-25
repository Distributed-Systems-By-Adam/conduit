/**
 * Committed-read / staged-write backing stores for hook execution.
 *
 * Reads reflect the context as committed before the hook started. Writes
 * accumulate in a local stage and appear in the patch only after the hook
 * returns and the gateway commits.
 */
import type { ContextSnapshot } from "../shared/types.ts";
import { asRecord } from "./object-utils.ts";

export interface WriteStage {
  userWritten: boolean;
  user?: Record<string, unknown>;
  state: Record<string, unknown>;
  responseData: Record<string, unknown>;
}

export function createWriteStage(
  committedResponse: Record<string, unknown>,
): WriteStage {
  const headers = { ...asRecord(committedResponse.headers) };
  return {
    userWritten: false,
    state: {},
    responseData: { ...committedResponse, headers },
  };
}

/** Merges committed readView with staged writes for patch computation. */
export function mergeStagedSnapshot(
  readView: ContextSnapshot,
  writeStage: WriteStage,
): ContextSnapshot {
  const committedState = asRecord(readView.state);
  const mergedState = { ...committedState, ...writeStage.state };
  const hasState = Object.keys(mergedState).length > 0;

  return {
    request: readView.request,
    response: writeStage.responseData,
    state: hasState ? mergedState : readView.state,
    user: writeStage.userWritten ? writeStage.user : readView.user,
    config: readView.config,
    traceId: readView.traceId,
  };
}
