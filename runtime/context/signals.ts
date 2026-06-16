/**
 * Control-flow signals used inside hook execution.
 *
 * Plugins call helper methods that throw typed signals to request reject or
 * forward outcomes without exposing transport details.
 */
import type { GatewayContext } from "../shared/types.ts";

export class RejectSignal extends Error {
  constructor(
    readonly status: number,
    message?: string,
  ) {
    super(message ?? `rejected with status ${status}`);
    this.name = "RejectSignal";
  }
}

export class ForwardSignal extends Error {
  constructor(readonly target: string) {
    super(`forward to ${target}`);
    this.name = "ForwardSignal";
  }
}

export function createReject(): GatewayContext["reject"] {
  return (status: number, message?: string): never => {
    throw new RejectSignal(status, message);
  };
}

export function createForward(): GatewayContext["forward"] {
  return (target?: string): never => {
    if (!target) {
      throw new Error("forward requires a target URL");
    }
    throw new ForwardSignal(target);
  };
}
