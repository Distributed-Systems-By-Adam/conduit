/**
 * Gateway context backing-store adapters.
 *
 * Implements response and state helper objects backed by plain records so
 * mutations are observable and serializable through patch computation.
 */
import type { ResponseBuilder, StateStore } from "../shared/types.ts";
import { asRecord, isRecord } from "./object-utils.ts";

/** Response builder backed by a plain record the patch layer can diff. */
export class ResponseBuilderImpl implements ResponseBuilder {
  readonly #data: Record<string, unknown>;

  constructor(initial: Record<string, unknown>) {
    this.#data = { ...initial };
    if (!isRecord(this.#data.headers)) {
      this.#data.headers = {};
    }
  }

  setStatus(status: number): ResponseBuilder {
    this.#data.status = status;
    return this;
  }

  setHeader(name: string, value: string): ResponseBuilder {
    (this.#data.headers as Record<string, string>)[name] = value;
    return this;
  }

  setBody(body: unknown): ResponseBuilder {
    this.#data.body = body;
    return this;
  }

  toData(): Record<string, unknown> {
    return this.#data;
  }
}

/** State store backed by a plain record the patch layer can diff. */
export class StateStoreImpl implements StateStore {
  readonly #data: Record<string, unknown>;

  constructor(initial: Record<string, unknown>) {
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

export function createResponseBuilder(value: unknown): ResponseBuilderImpl {
  return new ResponseBuilderImpl(asRecord(value));
}

export function createStateStore(value: unknown): StateStoreImpl {
  return new StateStoreImpl(asRecord(value));
}

export function toBackingData(
  value: ResponseBuilder | StateStore | undefined,
): Record<string, unknown> | undefined {
  if (value instanceof ResponseBuilderImpl || value instanceof StateStoreImpl) {
    return value.toData();
  }
  return undefined;
}
