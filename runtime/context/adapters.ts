/**
 * Gateway context backing-store adapters.
 *
 * Implements response and state helpers with committed-read / staged-write
 * semantics: reads use the pre-hook snapshot; writes stage locally.
 */
import type { ResponseBuilder, StateStore } from "../shared/types.ts";
import { asRecord, isRecord } from "./object-utils.ts";
import type { WriteStage } from "./staged.ts";

/** Response builder that stages outbound mutations for patch emission. */
export class ResponseBuilderImpl implements ResponseBuilder {
  readonly #writeStage: WriteStage;

  constructor(committedResponse: Record<string, unknown>, writeStage: WriteStage) {
    this.#writeStage = writeStage;
    if (Object.keys(writeStage.responseData).length === 0) {
      const headers = { ...asRecord(committedResponse.headers) };
      writeStage.responseData = { ...committedResponse, headers };
    }
    if (!isRecord(this.#writeStage.responseData.headers)) {
      this.#writeStage.responseData.headers = {};
    }
  }

  setStatus(status: number): ResponseBuilder {
    this.#writeStage.responseData.status = status;
    return this;
  }

  setHeader(name: string, value: string): ResponseBuilder {
    (this.#writeStage.responseData.headers as Record<string, string>)[name] =
      value;
    return this;
  }

  setBody(body: unknown): ResponseBuilder {
    this.#writeStage.responseData.body = body;
    return this;
  }

  toData(): Record<string, unknown> {
    return this.#writeStage.responseData;
  }
}

/** State store with committed reads and staged writes. */
export class StateStoreImpl implements StateStore {
  readonly #committedState: Record<string, unknown>;
  readonly #writeStage: WriteStage;

  constructor(
    committedState: Record<string, unknown>,
    writeStage: WriteStage,
  ) {
    this.#committedState = committedState;
    this.#writeStage = writeStage;
  }

  get<T = unknown>(key: string): T | undefined {
    return this.#committedState[key] as T | undefined;
  }

  set(key: string, value: unknown): void {
    this.#writeStage.state[key] = value;
  }

  has(key: string): boolean {
    return key in this.#committedState;
  }

  toData(): Record<string, unknown> {
    return { ...this.#committedState, ...this.#writeStage.state };
  }
}

export function createResponseBuilder(
  committedResponse: unknown,
  writeStage: WriteStage,
): ResponseBuilderImpl {
  return new ResponseBuilderImpl(asRecord(committedResponse), writeStage);
}

export function createStateStore(
  committedState: unknown,
  writeStage: WriteStage,
): StateStoreImpl {
  return new StateStoreImpl(asRecord(committedState), writeStage);
}

/** Load-time state store with immediate read/write on one backing record. */
export class LoadStateStoreImpl implements StateStore {
  readonly #data: Record<string, unknown>;

  constructor(initial: Record<string, unknown> = {}) {
    this.#data = { ...initial };
  }

  get<T = unknown>(key: string): T | undefined {
    return this.#data[key] as T | undefined;
  }

  set(key: string, value: unknown): void {
    this.#data[key] = value;
  }

  has(key: string): boolean {
    return key in this.#data;
  }

  toData(): Record<string, unknown> {
    return this.#data;
  }
}

export function createLoadStateStore(
  initial: Record<string, unknown> = {},
): LoadStateStoreImpl {
  return new LoadStateStoreImpl(initial);
}

export function toBackingData(
  value: ResponseBuilder | StateStore | undefined,
): Record<string, unknown> | undefined {
  if (
    value instanceof ResponseBuilderImpl ||
    value instanceof StateStoreImpl ||
    value instanceof LoadStateStoreImpl
  ) {
    return value.toData();
  }
  return undefined;
}
