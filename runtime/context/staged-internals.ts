import type { ContextSnapshot } from "../shared/types.ts";
import type { WriteStage } from "./staged.ts";

export interface StagedInternals {
  readView: ContextSnapshot;
  writeStage: WriteStage;
}

export const STAGED_INTERNALS = Symbol("conduitStagedInternals");

export function getStagedInternals(
  ctx: object,
): StagedInternals | undefined {
  return (ctx as Record<symbol, StagedInternals>)[STAGED_INTERNALS];
}
