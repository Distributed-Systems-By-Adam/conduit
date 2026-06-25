# Conduit Maintainers Handbook

> **Plugin author?** You don't need this file. Start with `README.md` — it covers everything in `./plugins` and the `ctx` API.
>
> This handbook is for engineers working on Conduit's **Go gateway core** or **Deno runtime internals**.

---

## Contents

0. [Your first hour](#0-your-first-hour)
1. [System architecture](#1-system-architecture)
2. [Repository map](#2-repository-map)
3. [Local development and debugging](#3-local-development-and-debugging)
4. [Configuration and environment](#4-configuration-and-environment)
5. [Change playbooks](#5-change-playbooks)
6. [Quality gates and definition of done](#6-quality-gates-and-definition-of-done)
7. [Incident response](#7-incident-response)
8. [Glossary](#8-glossary)

---

## 0. Your first hour

The fastest way to understand Conduit is to watch a request go through it.

1. **Run the gateway with the embedded runtime** (no Docker needed):
   ```bash
   go run ./cmd/conduit -config conduit.local.config.json
   ```
2. **Send a request** to a route that hits a sample plugin (check `conduit.local.config.json` for the route list, or just `curl localhost:<port>/`).
3. **Watch the path it takes:** Go gateway → Unix socket → Deno worker pool → plugin hook → upstream (or back). The [architecture diagram](#1-system-architecture) below maps directly onto what you just saw.
4. **Make a one-line edit** to a plugin in `plugins/` and re-run the request — it should pick up the change without a restart (see [hot reload caveats](#hot-reload-caveats)). This is the fastest way to confirm your local setup actually works end-to-end.
5. **Pick a starting point** based on what you're touching:
   - Fixing a bug in routing, CORS, or config → start in [§4 Configuration and environment](#4-configuration-and-environment)
   - Working on plugin loading or the `ctx` API → start in [§5A](#a-add-or-change-plugin-context-apis) or [§5D](#d-edit-plugin-loader-or-hot-reload-behavior)
   - Touching the Go↔Deno wire protocol → read [§5C](#c-update-transport-protocol-or-ipc-contracts) carefully before writing code; this is the riskiest area in the repo
6. **Unfamiliar terms?** See the [glossary](#8-glossary) — "ABI," "isolate," and "worker pool" all show up early and aren't explained until later.

If you get stuck or something here is wrong, that's useful signal for this doc — flag it in your PR rather than working around it silently.

---

## 1. System architecture

Conduit is split into two runtime domains that communicate over a Unix socket:

| Domain | Responsibility |
|---|---|
| **Go gateway / core** | HTTP ingress, routing, upstream selection, runtime supervision |
| **Deno runtime** | Executes plugin hooks in a worker pool; serves requests over Unix socket |
| **Plugin loader** | Discovers top-level plugin entries, validates ABI shape, runs `onLoad` |
| **Transport layer** | Strict framing + worker protocol contracts between all three layers |

```mermaid
sequenceDiagram
  participant Client
  participant Gateway as Go Gateway
  participant Supervisor as Runtime Supervisor
  participant Pool as Deno WorkerPool
  participant Plugins as Plugin Hooks
  participant Upstream as Upstream Service

  Client->>Gateway: Client Request
  Gateway->>Supervisor: Forward request
  Supervisor->>Pool: Dispatch runtime execution
  Pool->>Plugins: Execute plugin chain
  Plugins->>Upstream: Call upstream service
  Upstream-->>Plugins: Response
  Plugins-->>Gateway: Processed response
  Gateway-->>Client: Final response
```

### Boundaries you must preserve

These are the invariants that keep Go, Deno, and plugin code independently evolvable. Violating them tends to cause subtle, hard-to-reproduce failures:

- **Go core stays plugin-agnostic.** Go code must not rely on plugin implementation details. *Why it matters:* if gateway logic starts assuming things about specific plugins, every future plugin change risks breaking the gateway in ways tests won't catch.
- **Transport contracts are backward-compatible.** `runtime/transport/worker_protocol.ts` is an internal ABI — change it only in lockstep with worker/pool code. *Why it matters:* Go and Deno are deployed and versioned separately; an uncoordinated schema change can make a gateway silently mis-parse runtime messages instead of failing loudly.
- **Plugin context API is stable.** Existing plugin files in `plugins/` must continue to work across runtime changes. *Why it matters:* plugin authors don't redeploy in lockstep with runtime releases — breaking the `ctx` surface breaks every plugin in production until they catch up.
- **Hot reload must not break active requests.** Normal plugin edit cycles should be transparent to in-flight requests. *Why it matters:* if reload can drop or corrupt an in-flight request, every routine plugin edit becomes a production risk.
- **Gateway owns routing; runtime owns execution.** Gateway selects the upstream; runtime executes hooks only. *Why it matters:* blurring this line tends to duplicate routing logic in two languages, which then drift out of sync.

---

## 2. Repository map

Risk levels reflect how likely a change is to cause cross-cutting or silent failures.

| Path | What lives here | Change risk |
|---|---|---|
| `internal/runtime/` | Go supervisor, runtime process lifecycle | 🟡 Restart/readiness logic is safe; startup compatibility is risky |
| `internal/ipc/` | Gateway-side runtime client, wire-level JSON contracts | 🔴 Schema drift can silently corrupt request lifecycle state |
| `runtime/core/` | Runtime entrypoint, worker pool, isolate lifecycle | 🟡 Pool internals are safe with tests; concurrency regressions are risky |
| `runtime/plugins/` | Plugin discovery, ordering, ABI validation, hot reload watcher | 🟡 Loader improvements are safe; plugin compatibility breaks are risky |
| `runtime/transport/` | IPC framing and worker message contracts | 🔴 Contract drift silently breaks gateway-runtime communication |
| `runtime/context/` | Plugin context construction and exposed helpers/services | 🔴 Directly affects the plugin API surface |
| `runtime/shared/` | Shared types and runtime options | 🔴 Exported types consumed by plugin authors |
| `plugins/` | Example/reference plugins | 🟢 Safe to evolve; keep aligned with public plugin APIs |

---

## 3. Local development and debugging

### Run modes

**Default (embedded runtime):**

```bash
go run ./cmd/conduit -config conduit.config.json
```

**Docker sidecar mode:**

```bash
docker compose up --build

# With optional Redis / Postgres helpers
docker compose --profile cache --profile db up --build
```

### Tests

```bash
# Go
go test ./...
go test ./internal/runtime/...

# Deno
deno test runtime/core/pool_test.ts
deno test runtime/patch/patch_test.ts
```

### Debugging entry points

Start here when something breaks — each file owns a specific layer:

| Symptom | File to inspect |
|---|---|
| Gateway / runtime lifecycle, backoff | `internal/runtime/supervisor.go` |
| Runtime startup, listener loop | `runtime/core/main.ts` |
| Isolate crash / replacement, request queuing | `runtime/core/pool.ts` |
| Socket framing failures | `runtime/transport/ipc.ts` |
| Worker contract mismatches | `runtime/transport/worker_protocol.ts` |
| Plugin load ordering, ABI errors | `runtime/plugins/loader.ts` |
| Browser CORS / preflight failures | `internal/gateway/cors.go`, `internal/gateway/server.go`, gateway `cors` config |

### Hot reload caveats

- Plugin file edits reload automatically through the runtime watcher — no gateway restart needed.
- A **runtime restart is required** for permission or config changes (e.g. adding a new net allowlist scope).
- In Docker sidecar mode, plugin/runtime mounts are read-only. If host mount state drifts, restart the containers.

---

## 4. Configuration and environment

Most contributors only ever need `cors`, `failPolicy`, and the body/timeout settings — the rest exist for sidecar deployments, SSRF hardening, and socket ownership edge cases. Skim the table below for orientation, then jump to the relevant subsection.

| Setting | Where it applies | Notes |
|---|---|---|
| `pluginPoolSize` (gateway config) | Gateway | Controls default worker isolate count |
| `CONDUIT_PLUGIN_POOL_SIZE` (env) | Runtime / compose | Sets worker count in sidecar mode |
| `CONDUIT_EXTERNAL_RUNTIME=true` (env) | Gateway | Disables embedded supervisor; expects external socket provider |
| `CONDUIT_REDIS_URL` (env) | Runtime | Enables cache client wiring for plugin services |
| `routes[].upstream` (gateway config) | Gateway | Drives `--allow-net` host allowlist generation in embedded mode |
| `bodyThresholdBytes` (gateway config) | Gateway | Inline body threshold for plugin context (default 64 KiB); accepts `"64kb"` or legacy byte integers |
| `maxRequestBodyBytes` (gateway config) | Gateway | Hard cap on inbound request body size; returns `413` before plugins run (default 16 MiB); accepts `"16mb"` or legacy byte integers (max `1gb`) |
| `httpServer` (gateway config) | Gateway | `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout`, and `IdleTimeout` for the HTTP listener; accepts duration strings (`"10s"`, `"2m"`) or legacy millisecond integers (defaults: 10s / 60s / 60s / 120s) |
| `socketPath` / `socketMode` (gateway config) | Gateway + runtime | IPC Unix socket path and permission bits (octal, default `0600`); see [Unix socket ownership](#unix-socket-ownership) |
| `cors` (gateway config) | Gateway | Browser CORS headers and `OPTIONS` preflight handling before plugins |
| `forward` (gateway config) | Gateway | Validates plugin `ctx.forward()` targets; see [Forward target validation](#forward-target-validation) |
| `proxy` (gateway config) | Gateway | Upstream reverse-proxy header policy; see [Upstream proxy headers](#upstream-proxy-headers) |
| `failPolicy` (gateway config) | Gateway | Behavior when the Deno runtime is unavailable: `"closed"` (503, default) or `"open"` (proxy without plugins); see [Plugin runtime fail policy](#plugin-runtime-fail-policy-failpolicy) |
| `routes[].failPolicy` (gateway config) | Gateway | Per-route override of global `failPolicy`; inherits global default when omitted |

### CORS (`cors` block)

Implemented in `internal/gateway/cors.go` and applied in `server.ServeHTTP` **before** the plugin pipeline.

| Behavior | Detail |
|---|---|
| Preflight | `OPTIONS` requests with a matching `Origin` are answered by the gateway (`204`) and never reach plugins or upstream |
| Response headers | `Access-Control-Allow-Origin` (and credentials headers when enabled) are injected on all gateway responses, including plugin rejects |
| Wildcard | `allowedOrigins: ["*"]` disables `allowCredentials` (browser spec); validation rejects `*` + `allowCredentials: true` |
| Defaults | Methods/headers/max-age are filled in when omitted; see `internal/config/config.go` |

**Debugging CORS:** if browser DevTools shows a CORS error but gateway logs show `OPTIONS ... 401` with a plugin name, preflight is not being handled at gateway level — check config load, gateway restart, and that `Origin` matches `allowedOrigins`.

> **Production note:** Local defaults are tuned for development. Production-sensitive values include pool size, network allowlist scope, socket path ownership, cache/backend endpoints, explicit CORS origin allowlists, HTTP server timeouts, and request body size limits.

### Duration and size parsing

Implemented in `internal/config/duration.go` and `internal/config/size.go`.

| Type | Fields | String format | Legacy numeric |
|---|---|---|---|
| Duration | `httpServer.*TimeoutMs` | `"10s"`, `"1500ms"`, `"2m"`, `"1h"` (`ms` / `s` / `m` / `h`) | Milliseconds (`60000` ≡ `"60s"`) |
| Size | `bodyThresholdBytes`, `maxRequestBodyBytes` | `"64kb"`, `"16mb"`, `"1gb"` (binary units, case-insensitive) | Bytes (`65536` ≡ `"64kb"`) |

| Validation | Detail |
|---|---|
| Zero / negative | Rejected for all duration and size fields |
| Sub-millisecond durations | Rounded up to `1ms` |
| `maxRequestBodyBytes` cap | Hard limit `1gb`; values above are rejected at parse time |
| Timeouts > 24h | Allowed but logged as a likely misconfiguration on config load |

**Debugging parse errors:** malformed values fail at `config.Load` with `invalid duration format: …` or `invalid size format: …`. Check for internal spaces (`"16 mb"`), unknown units (`"10d"`), or mixed legacy assumptions (numeric timeout values are always milliseconds, not seconds).

### Plugin runtime fail policy (`failPolicy`)

Implemented in `internal/gateway/pipeline.go` (`handleRuntimeUnavailable`).

| Value | When runtime IPC pool cannot be acquired |
|---|---|
| `closed` (default) | `503 plugin runtime unavailable` — no upstream proxy |
| `open` | Skip plugin hooks; proxy to matched upstream |

| Scope | Detail |
|---|---|
| Global | `failPolicy` in top-level config; applied to all routes unless overridden |
| Per-route | `routes[].failPolicy`; inherits global when omitted (`ApplyDefaults` in `config.go`) |
| No plugins | If `pluginsDir` has no loadable plugins, runtime acquisition is skipped entirely — fail policy does not apply |

**Production default:** keep `closed` when plugins enforce security. Use per-route `open` only for routes that must stay reachable during runtime outages (e.g. `/health`).

**Not the same as hook timeout:** `hookTimeoutMs` / `hardCeilingMs` govern individual hook execution; exceeding them logs a warning and the gateway continues proxying.

### Unix socket ownership

The gateway and Deno runtime communicate over a Unix domain socket at `socketPath`. By default the runtime binds the socket and both sides set permissions to **`0600`** (owner read/write only) so other local users cannot connect and bypass the gateway.

| Setting | Default | Notes |
|---|---|---|
| `socketMode` | `"0600"` | Octal permission bits; world (other) bits must be `0`. Use `"0660"` when gateway and runtime run as different UIDs in the same group. |
| `socketPath` | `/tmp/conduit.sock` | Prefer a restricted directory in production (e.g. `/run/conduit/conduit.sock`) with directory permissions that limit who can create or traverse the path. |

**Ownership expectations:**

- **Embedded mode:** The supervisor spawns Deno; the socket is owned by the same user that starts `conduit`. The gateway process must run as that user (or as a group member when using `0660`).
- **Sidecar mode (`CONDUIT_EXTERNAL_RUNTIME=true`):** The external runtime must create the socket with matching `socketMode` (or equivalent `chmod` after bind). Mount a shared volume only between gateway and runtime containers; do not expose the socket path to unrelated workloads.

The runtime applies `chmod` immediately after `Deno.listen`. The supervisor verifies the resulting mode after readiness (it does not re-`chmod` an active listener).

### Forward target validation (`forward` block)

Implemented in `internal/gateway/forward_validate.go` and applied when a plugin returns a `forward` action from `beforeRequest`.

| Behavior | Detail |
|---|---|
| Scheme allowlist | Defaults to `http` and `https`; rejects other schemes |
| Host allowlist | Optional `allowedHosts` (exact, `*`, or suffix like `.example.com`) |
| Private networks | `blockPrivateNetworks` defaults to `true`; blocks loopback, RFC1918, link-local, and `localhost` hostnames |
| Userinfo | URLs with embedded credentials (`http://user@host`) are rejected |
| On failure | Invalid targets are logged; the pipeline treats the forward as a no-op and continues on the matched route |

**Local dev:** `conduit.local.config.json` sets `blockPrivateNetworks: false` so example plugins can forward to `localhost` backends. Production configs should keep private-network blocking enabled and use an explicit `allowedHosts` list.

### Upstream proxy headers (`proxy` block)

Implemented in `internal/gateway/proxy_headers.go` and applied in `internal/gateway/proxy.go` for all upstream proxying (including plugin `ctx.forward`).

| Behavior | Detail |
|---|---|
| Hop-by-hop | Strips `Connection`, `Keep-Alive`, `Transfer-Encoding`, `Upgrade`, and headers listed in `Connection` |
| Forwarded headers | Overwrites `X-Forwarded-For` and `X-Forwarded-Proto` from the gateway connection (client-supplied values are not trusted) |
| Authorization | Optional `stripAuthorization: true` removes inbound bearer/basic credentials before upstream |

Uses `httputil.ReverseProxy.Rewrite` so the standard library strips inbound forwarding headers before the gateway sets trusted values.

> **TLS:** The gateway listener is plain HTTP. Production deployments should terminate TLS at an edge proxy or load balancer in front of Conduit.

---

## 5. Change playbooks

### A) Add or change plugin context APIs

**You're here if:** you're adding (or changing) something plugins can read or call from `ctx`, e.g. a new helper, service, or field.

**Files:** `runtime/context/`, `runtime/shared/types.ts`, `README.md`

1. Update the runtime context builder and shared types together.
2. Confirm existing sample plugins compile and run without changes.
3. Verify no behavior regression for existing hooks: `onLoad`, `beforeRequest`, `afterResponse`, `onError`.

**Backward compat:** additive context fields are safe. Renaming or removing context members is a **breaking plugin API change** and requires migration guidance in `README.md`.

---

### B) Adjust runtime pool or worker behavior

**You're here if:** you're changing how isolates are acquired, queued, recycled, or replaced after a crash.

**Files:** `runtime/core/pool.ts`, `runtime/core/worker.ts`, `runtime/core/main.ts`, `runtime/core/pool_test.ts`

1. Cover queueing, acquire, and release semantics in tests.
2. Verify broken-worker replacement behavior remains stable.
3. Smoke test multiple concurrent requests through the full gateway stack.

**Backward compat:** hook execution semantics and per-request isolation guarantees must be preserved.

---

### C) Update transport protocol or IPC contracts

**You're here if:** you're changing the wire format or message contract that Go and Deno use to talk over the Unix socket. This is the highest-risk playbook in this doc — read it fully before writing code.

**Files:** `runtime/transport/ipc.ts`, `runtime/transport/worker_protocol.ts`, `internal/runtime/` (Go client side)

1. Keep message framing and size limits consistent across Go and Deno.
2. Confirm gateway and runtime agree on payload schema end-to-end.
3. Verify error paths for malformed or closed connections.

**Backward compat:** any protocol schema change requires a **coordinated gateway + runtime update** — these cannot be deployed independently.

---

### D) Edit plugin loader or hot-reload behavior

**You're here if:** you're changing how plugins are discovered, ordered, validated, or rehydrated when files change on disk.

**Files:** `runtime/plugins/loader.ts`, `runtime/plugins/plugin-watcher.ts`, `plugins/`

1. Confirm plugin ordering behavior is deterministic.
2. Confirm ABI validation errors surface actionable messages.
3. Verify create/modify/remove file events each correctly rehydrate runtime state.

**Backward compat:** loader strictness changes can invalidate previously accepted plugin files — document this explicitly in the PR.

---

### E) Patch ACL, invariants, and staged-write semantics

**You're here if:** you're changing how plugin patches are filtered, validated before commit, or how hook context reads/writes behave.

**Role split (do not violate):**

| Layer | Responsibility |
|---|---|
| **Deno executor** (`runtime/core/acl.ts`, `executor.ts`) | Sole ACL engine: filter patch vs declared `policy.writes`; emit `cleanPatch` + `violations` |
| **Go pipeline** (`internal/gateway/pipeline_patch.go`, `internal/gctx/invariants.go`) | Safety re-check (wire shape), **pre-commit invariant preview**, `ApplyPatch` — **no Go-held policy registry** |

**Per-hook pipeline in `runHookChain`:**

```text
patch → [Deno ACL already applied] → safety re-check → invariant preview → apply
```

NOT: `patch → apply → detect failure → rollback`.

**v1 structural invariants** (`CheckInvariants`):

| Invariant | Rule |
|---|---|
| `request_immutable` | `request` in preview equals current `request` |
| `user_before_request_only` | `user` changes only in `beforeRequest` |
| `response_status_once` | `response.status` at most one change per request (pipeline-local tracker) |

On invariant failure: follow `patchPolicy`. **No rollback** — state is never partially committed because invariants run on `(ctx, patch)` preview before `ApplyPatch`.

**Committed-read / staged-write** (`runtime/context/`): hook reads use the committed snapshot; writes stage locally. Plugin API shape is unchanged (`ctx.user =`, `ctx.state.set`). Document behavior changes in `README.md` and `runtime/shared/types.ts` JSDoc — this is an author-facing guarantee, not an implementation detail.

**Do not add:** a Go-side ACL re-filter against a plugin policy registry. That creates split-brain failure modes (Deno strips, Go allows, or vice versa).

---

## 6. Quality gates and definition of done

### Required before merge

- [ ] `go test ./...` passes
- [ ] Deno tests pass for all touched runtime areas
- [ ] At least one sample request path smoke-tested through the full plugin chain
- [ ] No unintentional break to `runtime/shared/types.ts` or the `ctx` context surface
- [ ] Log and failure messages remain actionable for operators
- [ ] Any gateway/runtime contract updates verified end-to-end in both Go and Deno
- [ ] Reviewer can follow rollback strategy from PR notes without asking the author

### Definition of done guardrails

- Every behavior change is covered by an automated test **or** an explicit, reproducible manual smoke test.
- Cross-process changes (`internal/runtime/`, `internal/ipc/`, `runtime/transport/`, `runtime/core/`) include compatibility verification notes.
- Operational impact on startup, supervision, transport, or reload behavior is documented here.
- Plugin-facing API impact is documented in `README.md` with migration guidance.
- Failure modes are deterministic: timeout, retry, and error behavior is explicit and visible in logs.

---

## 7. Incident response

### First response by symptom

| Symptom | Where to look |
|---|---|
| Runtime not ready at startup | Supervisor logs, socket path state; check Deno availability and permissions |
| Plugin crashes or hook failures | Runtime logs; identify offending plugin/hook; verify loader and worker replacement |
| Startup / config mismatch | Compare gateway config (`pluginPoolSize`, routes, `cors`) vs runtime args/env (`--pool-size`, net allowlist) |
| Browser CORS errors | Verify `cors.allowedOrigins` includes frontend origin; confirm `OPTIONS` is not reaching plugins (gateway log should not show plugin timing for preflight) |
| Plugin forward ignored / SSRF blocks | Check gateway logs for `invalid forward target`; verify `forward.allowedHosts` and `blockPrivateNetworks` match intended backends |
| Upstream receives client `Authorization` | Set `proxy.stripAuthorization: true` when upstream should not see client credentials |
| Sidecar connectivity issues | Verify `CONDUIT_EXTERNAL_RUNTIME`, shared socket mount, and runtime listener path match |

### Log locations

- **Gateway (Go):** supervisor lifecycle events
- **Runtime (Deno):** startup, connection errors, worker and plugin execution failures

### Escalation checklist

Before escalating, gather:

1. Reproduce with a **minimal plugin set** to isolate the layer.
2. Capture the failing request + relevant config/env snapshot.
3. Identify which layer is at fault: protocol, pool lifecycle, loader/hot reload, or plugin contract.

**Who to ask:** if you're stuck after the above, post in the maintainers channel with your repro, config snapshot, and which layer you suspect — don't sit on a half-isolated bug. *(Fill in your team's actual channel/contact here.)*

---

## 8. Glossary

| Term | Meaning |
|---|---|
| **ABI** | Application Binary Interface — here, the shape/contract a plugin file must conform to for the loader to accept it |
| **Isolate** | A single Deno V8 isolate — an independent JS execution context used to run one worker in the pool |
| **Worker pool** | The set of isolates the Deno runtime keeps warm to execute plugin hooks concurrently |
| **Hook** | A named plugin function (`onLoad`, `beforeRequest`, `afterResponse`, `onError`) the runtime calls at a specific point in the request lifecycle |
| **Transport / IPC** | The framing and message contract Go and Deno use to talk over the Unix socket |
| `failPolicy` | The gateway's behavior (`closed` or `open`) when the Deno runtime can't be reached |
| **Patch policy** | Gateway `strip` vs `strict` behavior when ACL or invariant violations occur |
| **Plugin policy** | Per-plugin `writes[]` declaration — enforced only in Deno (`runtime/core/acl.ts`) |
| **Staged write** | Hook-local write accumulator; reads show committed ctx until patch commit |
| **Sidecar mode** | Running the Deno runtime as a separate container/process instead of embedding it in the gateway process |