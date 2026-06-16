/**
 * Isolate worker pool runtime.
 *
 * Owns worker lifecycle, leasing, crash replacement, and request correlation
 * so hook execution remains bounded and resilient under concurrency.
 */
import type { HookInput, HookOutput } from "../shared/types.ts";
import type {
  HookRequest,
  InitRequest,
  WorkerToPoolMessage,
} from "../transport/worker_protocol.ts";

interface Deferred<T> {
  readonly promise: Promise<T>;
  resolve(value: T): void;
  reject(reason: unknown): void;
}

function createDeferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

/** A single Deno isolate that has loaded all plugins and runs hooks on demand. */
class PluginWorker {
  readonly #worker: Worker;
  readonly #pending = new Map<number, Deferred<HookOutput>>();
  readonly #ready = createDeferred<void>();
  #nextId = 0;
  #broken = false;

  constructor(workerUrl: URL, pluginsDir: string, onBroken: (worker: PluginWorker) => void) {
    this.#worker = new Worker(workerUrl, { type: "module" });
    this.#worker.onmessage = (event: MessageEvent<WorkerToPoolMessage>) =>
      this.#onMessage(event.data);
    this.#worker.onerror = (event: ErrorEvent) => this.#fail(event.message, onBroken);
    const init: InitRequest = { type: "init", pluginsDir };
    this.#worker.postMessage(init);
  }

  whenReady(): Promise<void> {
    return this.#ready.promise;
  }

  isBroken(): boolean {
    return this.#broken;
  }

  run(input: HookInput): Promise<HookOutput> {
    if (this.#broken) {
      return Promise.reject(new Error("plugin worker is broken"));
    }
    const id = this.#nextId++;
    const deferred = createDeferred<HookOutput>();
    this.#pending.set(id, deferred);
    const request: HookRequest = { type: "hook", id, input };
    this.#worker.postMessage(request);
    return deferred.promise;
  }

  terminate(): void {
    this.#broken = true;
    this.#worker.terminate();
    this.#rejectAll(new Error("plugin worker terminated"));
  }

  #onMessage(message: WorkerToPoolMessage): void {
    if (message.type === "ready") {
      this.#ready.resolve();
    } else if (message.type === "init-error") {
      this.#ready.reject(new Error(message.message));
    } else if (message.type === "result") {
      this.#settle(message.id, message.output);
    } else {
      this.#settleError(message.id, new Error(message.message));
    }
  }

  #settle(id: number, output: HookOutput): void {
    const deferred = this.#pending.get(id);
    if (!deferred) {
      return;
    }
    this.#pending.delete(id);
    deferred.resolve(output);
  }

  #settleError(id: number, error: Error): void {
    const deferred = this.#pending.get(id);
    if (!deferred) {
      return;
    }
    this.#pending.delete(id);
    deferred.reject(error);
  }

  #fail(message: string, onBroken: (worker: PluginWorker) => void): void {
    if (this.#broken) {
      return;
    }
    this.#broken = true;
    const error = new Error(`plugin worker crashed: ${message}`);
    this.#ready.reject(error);
    this.#rejectAll(error);
    onBroken(this);
  }

  #rejectAll(error: Error): void {
    for (const deferred of this.#pending.values()) {
      deferred.reject(error);
    }
    this.#pending.clear();
  }
}

/** A pre-warmed pool of plugin isolates that hooks are dispatched to. */
export class WorkerPool {
  readonly #workerUrl: URL;
  readonly #pluginsDir: string;
  readonly #all = new Set<PluginWorker>();
  readonly #idle: PluginWorker[] = [];
  readonly #waiters: Array<Deferred<PluginWorker>> = [];
  #closed = false;

  private constructor(workerUrl: URL, pluginsDir: string) {
    this.#workerUrl = workerUrl;
    this.#pluginsDir = pluginsDir;
  }

  /** Spawns `size` isolates and resolves once every isolate has loaded plugins. */
  static async create(
    size: number,
    pluginsDir: string,
    workerUrl: URL,
  ): Promise<WorkerPool> {
    const pool = new WorkerPool(workerUrl, pluginsDir);
    await pool.#warmUp(size);
    return pool;
  }

  /** Leases an idle isolate, queueing the caller when all are busy. */
  acquire(): Promise<PluginWorker> {
    if (this.#closed) {
      return Promise.reject(new Error("worker pool is closed"));
    }
    const idle = this.#idle.shift();
    if (idle) {
      return Promise.resolve(idle);
    }
    const waiter = createDeferred<PluginWorker>();
    this.#waiters.push(waiter);
    return waiter.promise;
  }

  /** Returns an isolate to the pool, or discards it when broken or closed. */
  release(worker: PluginWorker): void {
    if (this.#closed || worker.isBroken()) {
      return;
    }
    const waiter = this.#waiters.shift();
    if (waiter) {
      waiter.resolve(worker);
      return;
    }
    this.#idle.push(worker);
  }

  /** Runs a hook on a leased isolate and releases it afterwards. */
  async execute(input: HookInput): Promise<HookOutput> {
    const worker = await this.acquire();
    try {
      return await worker.run(input);
    } finally {
      this.release(worker);
    }
  }

  /** Terminates every isolate and rejects any queued acquirers. */
  close(): void {
    this.#closed = true;
    for (const worker of this.#all) {
      worker.terminate();
    }
    this.#all.clear();
    this.#idle.length = 0;
    for (const waiter of this.#waiters) {
      waiter.reject(new Error("worker pool is closed"));
    }
    this.#waiters.length = 0;
  }

  async #warmUp(size: number): Promise<void> {
    const workers = Array.from({ length: size }, () => this.#spawn());
    await Promise.all(workers.map((worker) => worker.whenReady()));
    this.#idle.push(...workers);
  }

  #spawn(): PluginWorker {
    const worker = new PluginWorker(
      this.#workerUrl,
      this.#pluginsDir,
      (broken) => this.#replace(broken),
    );
    this.#all.add(worker);
    return worker;
  }

  async #replace(broken: PluginWorker): Promise<void> {
    this.#discard(broken);
    if (this.#closed) {
      return;
    }
    const replacement = this.#spawn();
    try {
      await replacement.whenReady();
    } catch (error) {
      console.error("plugin worker replacement failed:", error);
      return;
    }
    this.release(replacement);
  }

  #discard(worker: PluginWorker): void {
    this.#all.delete(worker);
    const index = this.#idle.indexOf(worker);
    if (index >= 0) {
      this.#idle.splice(index, 1);
    }
  }
}
