# Conduit Gateway

Conduit is a programmable API gateway. You shape its behavior by writing **TypeScript plugins** — drop a file in `./plugins` and Conduit runs it on every request. No recompiling, no restarting. Just save and go.

> **New here?** The Go core proxies traffic and loads your plugins automatically. You don't need to touch it. Your work lives entirely in `./plugins`.
>
> Maintaining runtime internals instead? See `MAINTAINERS.md` for architecture boundaries, change playbooks, and merge quality gates.

---

## Who is this for?

| I want to… | Start here |
|---|---|
| Write plugins (TypeScript/Deno dev) | [Prerequisites](#prerequisites) → [Quick start](#quick-start) → [Writing plugins](#writing-plugins) |
| Run the gateway (DevOps / operator) | [Prerequisites](#prerequisites) → [Gateway configuration](#gateway-configuration) → [Docker](#docker) |
| Add Redis-backed auth or prechecks | [Plugin dependencies](#adding-plugin-dependencies) |
| See working examples | [`plugins/001-auth.ts`](plugins/001-auth.ts), [`002-logging.ts`](plugins/002-logging.ts), etc. |

---

## Prerequisites

**To write plugins**, you need:

- [Deno](https://deno.com/) 1.46+ — for types and `deno test`

**To run the gateway locally**, you also need:

- Go 1.25.5+

Plugin authors working against a shared or Docker-hosted gateway may only need Deno (or any TypeScript-capable editor) plus access to `./plugins`.

---

## Quick start

### Step 1 — Run the gateway

```bash
git clone https://github.com/your-org/conduit.git
cd conduit
go run ./cmd/conduit -config conduit.config.json
```

This starts the gateway on `:8080` and boots the Deno plugin runtime. Plugins hot-reload whenever `.ts` files change in `./plugins` — no restart needed.

### Step 2 — Write your first plugin

Create `plugins/003-hello.ts`:

```typescript
import type { GatewayContext } from "../runtime/shared/types.ts";

export default {
  beforeRequest(ctx: GatewayContext): void {
    ctx.log!.info("hello from my plugin", {
      method: ctx.request?.method,
      path: ctx.request?.path,
    });
  },

  afterResponse(ctx: GatewayContext): void {
    ctx.response!.setHeader("X-Plugin-Hello", "conduit");
  },
};
```

Save the file and send a request — your plugin runs immediately. Types for `ctx` live in [`runtime/shared/types.ts`](runtime/shared/types.ts).

---

## Writing plugins

Every plugin is a default-exported object with one or more **lifecycle hooks**:

| Hook | When it runs |
|---|---|
| `onLoad` | Once at startup — warm caches, read config |
| `beforeRequest` | Before the request is proxied upstream |
| `afterResponse` | After the upstream response is captured |
| `onError` | When a hook in *this* plugin throws unexpectedly |

**Request flow:** all plugins' `beforeRequest` hooks (in filename order) → upstream proxy → all plugins' `afterResponse` hooks.

### Plugin ordering

Prefix filenames with numbers when order matters — `001-auth.ts` always runs before `002-logging.ts`. Without a prefix, plugins load in lexical filename order.

### The `ctx` object

`ctx` is available in every hook. Here's what it gives you:

| Property / method | What it does |
|---|---|
| `ctx.request` | Read-only inbound snapshot: `method`, `path`, `headers`, `query`, `body` |
| `ctx.response` | Outbound builder: `setStatus(code)`, `setHeader(name, value)`, `setBody(body)` |
| `ctx.user` | Identity set by auth plugins. Like other committed context writes (`user`, `state`, `response`), it is readable by other hooks/plugins after commit. |
| `ctx.state` | Per-request store shared across hooks: `get(key)`, `set(key, value)`, `has(key)` |
| `ctx.log` | Structured logging: `info`, `warn`, `error` |
| `ctx.reject(status, message)` | Stop the pipeline and return an HTTP error |
| `ctx.forward(target)` | Proxy to a different upstream URL instead (validated against gateway `forward` config) |
| `ctx.services` | `http` and `cache` helpers for side effects inside hooks |

> **Note:** `ctx.reject()` is intentional control flow, not an error. `onError` is for unexpected throws.
>
> When a request has a `traceId`, all runtime and plugin logs are prefixed with `[trace:<id>]` for easy CLI filtering.

### Committed-read / staged-write semantics

Within a single hook, **reads always reflect the context state committed before that hook started** (not intermediate writes from *this* hook). **Writes are staged proposals** — they accumulate in a `ctxPatch` after the hook completes. The gateway then validates and commits the patch atomically. **A plugin cannot read its own pending writes.**

This prevents a class of bugs where a plugin's earlier writes accidentally influence later logic in the same hook, creating hard-to-debug interdependencies. It also prevents plugins from observing uncommitted patches from *earlier* plugins that may later be rejected.

**Wrong assumptions → Actual guarantees:**

| What you might assume | What actually happens |
|---|---|
| "If I write it, I can read it back in the same hook" | **No** — you read the pre-hook state. Stash values in local variables instead. |
| "My mutation affects the rest of this hook" | **No** — it only affects hooks that run *after* this one commits. |
| "I can branch on what I assigned to `ctx.user`" | **No** — the `if` sees the pre-hook committed user, not your assignment. |
| "Later plugins will see my writes" | **Yes, but only if the gateway accepts your patch.** If your patch violates policy or invariants, the gateway strips or rejects it. |

In day-to-day plugin code, this is uncommon: most hooks compute with local variables and emit writes once. You mainly need this mental model when debugging or reviewing read-after-write patterns inside one hook.

**Safe pattern** — use local variables for values you need multiple times in the same hook:

```typescript
// ✓ Correct: stash first, reuse without re-reading ctx
const userId = ctx.user?.id ?? null;
if (userId) {
  ctx.state!.set("authenticated", true);
  // Later in the hook: userId is still what you read, even if plugins after this one change ctx.user
}

// ✗ Wrong: read-after-write in the same hook
ctx.user = { id: "123" };
const id = ctx.user.id; // Still undefined — ctx.user hasn't been committed yet

ctx.state!.set("key", "value");
const value = ctx.state!.get("key"); // Still undefined — the set() hasn't committed
```

**Cross-hook behavior:** Plugin B *does* see Plugin A's committed writes from Plugin A's `afterResponse` (or `beforeRequest`, depending on when B reads). Reads and writes are always consistent *across* hooks — isolation only applies *within* a single hook.

**Why this matters:** This design prevents plugins from creating circular dependencies ("I check my own output") or accidentally poisoning their own logic with uncommitted state. It also means the gateway can safely validate and reject patches without plugins accidentally relying on invalid writes.

### Plugin write policy (`policy` export)

Each plugin may export a `policy` object declaring which context sections it may mutate:

```typescript
import type { PluginPolicy } from "../runtime/shared/types.ts";

export const policy: PluginPolicy = {
  writes: ["user", "state", "response"],
};
```

| Section | Typical use |
|---|---|
| `user` | Identity set during auth (`beforeRequest` only) |
| `state` | Per-request data shared across hooks |
| `response` | Status, headers, body (`afterResponse`) |
| `request` | Rare — request is frozen; omit unless you have a declared need |

**Scoped deny-default:** plugins without a `policy` export may write only `state` and `response`. Undeclared sections are stripped from the patch with a structured violation event. In practice, many plugins can rely on this default and skip a policy export; declare `policy` when you need extra scope (most commonly `user` in auth plugins).

This is an explicit, supported extension point: if your plugin legitimately needs to mutate `user` (or another allowed section), export `policy` and declare it.

### Patch policy (`patchPolicy`)

The gateway validates and enforces plugin patches against two layers of rules: **declared ACL** (what each plugin is allowed to write) and **structural invariants** (correctness rules that *no* plugin can violate, regardless of policy).

When a plugin's patch violates either rule, the gateway applies one of two policies:

```json
{
  "patchPolicy": "strip",
  "routes": [
    {
      "path": "/api/*",
      "upstream": "http://localhost:3001",
      "patchPolicy": "strict"
    }
  ]
}
```

| Policy | Behavior |
|---|---|
| `"strip"` *(default)* | **ACL violations:** undeclared writes are silently removed. **Structural violations:** patch is rejected and request returns `403 Forbidden`. Useful for permissive routes where a misbehaving plugin shouldn't crash the request, but structural bugs must fail fast. |
| `"strict"` | **Any violation (ACL or structural):** request returns `403 Forbidden` immediately. Plugin patches are not partially applied. Use this for sensitive paths (admin, payments) where any anomaly should be treated as a security event. |

**Structural invariants (cannot be overridden):**

- `request` cannot be mutated (read-only snapshot)
- `user` cannot be written in `afterResponse` hook (only in auth phases)
- `response.status` cannot be set twice in the same request
- `response.body` cannot exceed configured size limits

**Role split — key design for poison prevention:**

The **Deno runtime** is the **sole ACL enforcement layer**. It reads each plugin's declared `policy` export and filters the staged patch *before* returning it to the gateway. The **Go gateway** then performs a **re-check and pre-commit invariant validation** to catch runtime bugs or version skew; it does *not* re-interpret ACL rules.

This split prevents "split-brain" ACL where mismatched enforcement versions give a plugin unexpected write access. Deno's decision is final; the Go layer only verifies structural correctness.

```typescript
// Example: auth plugin declares its write scope
export const policy: PluginPolicy = {
  writes: ["user", "state"] // NOT "response"
};

export default {
  beforeRequest(ctx: GatewayContext): void {
    ctx.user = { id: "user-123", role: "admin" }; // ✓ Allowed
    ctx.state!.set("authed", true); // ✓ Allowed
    
    // This write is proposed but will be stripped by Deno before it reaches the gateway:
    ctx.response!.setHeader("X-Auth-Time", Date.now().toString()); // ✗ Not in policy
  }
};
```

If `patchPolicy` is `"strict"`, any attempt to write outside the declared scope terminates the request with `403`, making bugs visible rather than silent.

**Choose your policy by sensitivity:**

- **Dev/staging routes:** use `strip` to tolerate plugin mistakes without breaking the pipeline
- **Production / sensitive routes:** use `strict` to fail visibly on any anomaly
- **Admin, payment, auth paths:** always use `strict`

### Folder layout

Keep plugin **entry files** at the top level of `./plugins`. Use subfolders for shared helpers.

```text
plugins/
  001-auth.ts           ← entry file (Conduit loads this)
  002-logging.ts        ← entry file
  003-header-rewrite.ts ← entry file
  lib/
    auth/
      token.ts          ← helper module (not loaded directly)
    http/
      headers.ts
  domain/
    tenant/
      policy.ts
```

### Bundled examples

```bash
# Allowed (auth plugin sets user, logging plugin records it)
curl -H 'Authorization: Bearer dev-token' http://localhost:8080/your-route

# Rejected with 401
curl http://localhost:8080/your-route
```

- [`plugins/001-auth.ts`](plugins/001-auth.ts) — gate requests with a bearer token, populate `ctx.user`
- [`plugins/002-logging.ts`](plugins/002-logging.ts) — log request start/finish, measure duration via `ctx.state`
- [`plugins/003-header-rewrite.ts`](plugins/003-header-rewrite.ts) — rewrite response headers in `afterResponse`
- [`plugins/004-route-control.ts`](plugins/004-route-control.ts) — reject blocked routes or forward selected routes in `beforeRequest`

---

## Gateway configuration

### CORS (browser clients)

If your frontend runs on a different origin than Conduit (e.g. `localhost:3000` → `localhost:8090`), enable gateway-level CORS in config. Conduit handles `OPTIONS` preflight **before** plugins run.

```json
{
  "listen": ":8090",
  "cors": {
    "allowedOrigins": [
      "http://localhost:3000",
      "http://localhost:5173"
    ],
    "allowCredentials": true
  },
  "routes": [
    { "path": "/*", "upstream": "http://localhost:8080" }
  ]
}
```

| Field | Purpose |
|---|---|
| `allowedOrigins` | Origins allowed to call the gateway. Use explicit URLs in dev/prod. `"*"` allows any origin. |
| `allowCredentials` | Whether browsers may send cookies / auth headers cross-origin. Defaults to `true` for explicit origins; forced to `false` when using `"*"`. |
| `allowedMethods` | Optional. Defaults to `GET, POST, PUT, PATCH, DELETE, OPTIONS`. |
| `allowedHeaders` | Optional. Defaults include `Authorization`, `Content-Type`, `Accept`, `Origin`, `X-Requested-With`. |
| `maxAgeSeconds` | Optional preflight cache duration. Default `86400`. |

**`allowCredentials` in plain terms:** when `true`, the browser is allowed to include cookies and credential-bearing requests (`fetch(..., { credentials: 'include' })`) across origins. The gateway responds with `Access-Control-Allow-Credentials: true` and echoes the specific `Origin` — this cannot be combined with `allowedOrigins: ["*"]`.

**Common setups:**

| Frontend behavior | Config |
|---|---|
| Public API, no cookies | `"allowedOrigins": ["*"]` (credentials auto-disabled) |
| SPA with cookies / session auth | explicit origins + `"allowCredentials": true` |
| Bearer token only (no cookies) | either works; explicit origins recommended |

CORS is a **gateway concern**, not a plugin concern. Your upstream app's own CORS settings only matter for direct calls to the backend — traffic through Conduit uses the gateway `cors` block.

### Request limits and HTTP timeouts

The gateway enforces a maximum inbound body size and HTTP listener timeouts before traffic reaches plugins or upstream services.

Duration and size fields accept **human-readable strings** (preferred) or **legacy numeric values** (milliseconds for timeouts, bytes for sizes).

```json
{
  "bodyThresholdBytes": "64kb",
  "maxRequestBodyBytes": "16mb",
  "httpServer": {
    "readHeaderTimeoutMs": "10s",
    "readTimeoutMs": "60s",
    "writeTimeoutMs": "60s",
    "idleTimeoutMs": "120s"
  }
}
```

| Field | Purpose |
|---|---|
| `bodyThresholdBytes` | Bodies at or below this size are inlined in `ctx`; larger bodies are spilled to the body store. Default `"64kb"` (65536 bytes). |
| `maxRequestBodyBytes` | Requests larger than this limit are rejected with `413` before plugin hooks run. Default `"16mb"` (16 MiB). |
| `httpServer.readHeaderTimeoutMs` | Max time to read request headers. Default `"10s"`. |
| `httpServer.readTimeoutMs` | Max time to read the full request body. Default `"60s"`. |
| `httpServer.writeTimeoutMs` | Max time to write the response. Default `"60s"`. |
| `httpServer.idleTimeoutMs` | Max idle time on keep-alive connections. Default `"120s"`. |

**Duration strings** (`httpServer.*TimeoutMs`): `ms`, `s`, `m`, `h` — e.g. `"1500ms"`, `"60s"`, `"2m"`, `"1h"`. Legacy numbers are treated as milliseconds (`60000` ≡ `"60s"`). Zero and negative values are not accepted.

**Size strings** (`bodyThresholdBytes`, `maxRequestBodyBytes`): `b`, `kb`, `mb`, `gb` (binary units, case-insensitive) — e.g. `"64kb"`, `"16MB"`. Legacy numbers are treated as bytes (`65536` ≡ `"64kb"`). `maxRequestBodyBytes` is capped at `1gb`.

### Plugin forward targets (`ctx.forward`)

When a plugin calls `ctx.forward(url)`, the gateway validates the target before proxying. This blocks SSRF to private networks and restricts which hosts/schemes plugins may reach.

```json
{
  "forward": {
    "allowedHosts": ["api.example.com", ".trusted.example"],
    "allowedSchemes": ["https"],
    "blockPrivateNetworks": true
  }
}
```

| Field | Purpose |
|---|---|
| `allowedHosts` | Optional allowlist. Exact hostnames, `*` (any host), or suffix patterns like `.trusted.example`. When omitted, only scheme and private-network rules apply. |
| `allowedSchemes` | Permitted URL schemes. Default `["http", "https"]`. |
| `blockPrivateNetworks` | Rejects loopback, RFC1918, link-local, and `localhost` targets. Default `true`. Set `false` in local dev if plugins forward to `localhost`. |

When a forward target doesn't pass validation, it's logged and the request continues on the matched route instead of proxying to the rejected URL.

### Upstream proxy headers

The gateway strips hop-by-hop headers and overwrites `X-Forwarded-For` / `X-Forwarded-Proto` from the actual client connection (client-supplied forwarding headers are not trusted).

```json
{
  "proxy": {
    "stripAuthorization": true
  }
}
```

| Field | Purpose |
|---|---|
| `stripAuthorization` | When `true`, removes the inbound `Authorization` header before sending the request upstream. Default `false`. Enable when upstream services should not receive client credentials. |

### Plugin runtime fail policy (`failPolicy`)

Controls what happens when the Deno plugin runtime is **unavailable** — for example the runtime process crashed, the IPC socket is missing, or the worker pool cannot be reached. This applies only when plugins are configured (`pluginsDir` is non-empty).

```json
{
  "failPolicy": "closed",
  "routes": [
    {
      "path": "/api/*",
      "upstream": "http://localhost:3001"
    },
    {
      "path": "/health",
      "upstream": "http://localhost:3001",
      "failPolicy": "open"
    }
  ]
}
```

| Value | Behavior when runtime is unavailable |
|---|---|
| `"closed"` *(default)* | Return `503` with `plugin runtime unavailable`. Plugins do not run and the request is **not** proxied upstream. |
| `"open"` | Skip plugins and proxy to the matched upstream as if no hooks were configured. |

| Field | Purpose |
|---|---|
| `failPolicy` | Global default for all routes. Default `"closed"`. |
| `routes[].failPolicy` | Optional per-route override. Inherits the global value when omitted. |

Use `"closed"` in production when plugins enforce auth, rate limits, or other security gates — a dead runtime should not silently bypass them. Use `"open"` sparingly, typically for health-check or monitoring routes that must reach upstream even if plugins are down.

> **Note:** This is separate from hook timeouts. If a plugin hook exceeds `hookTimeoutMs`, the gateway logs a warning and continues proxying — it does not trigger the fail policy.

> **Production note:** Conduit serves plain HTTP by default. Terminate TLS at a load balancer or reverse proxy in front of the gateway, or place Conduit on a trusted internal network.

---

## Multi-service routing

Route multiple backend services through one gateway with a shared plugin chain.

**Example config (`conduit.config.json`):**

```json
{
  "listen": ":8080",
  "pluginsDir": "./plugins",
  "pluginPoolSize": 4,
  "routes": [
    { "path": "/user-service/*",  "upstream": "http://user-service:2001" },
    { "path": "/admin-service/*", "upstream": "http://admin-service:2002" },
    { "path": "/chat-service/*",  "upstream": "http://chat-service:2003" }
  ]
}
```

**How a request flows:**

1. Request arrives at `:8080` (e.g. `GET /user-service/profile`)
2. All `beforeRequest` hooks run in plugin file order
3. Gateway proxies once to the matched upstream (`user-service:2001`)
4. All `afterResponse` hooks run in the same order
5. Response returns to client

**Per-service policy plugin pattern:**

```typescript
import type { GatewayContext } from "../runtime/shared/types.ts";

export default {
  beforeRequest(ctx: GatewayContext): void {
    const path = ctx.request?.path ?? "/";

    if (path.startsWith("/admin-service/")) {
      // Strict admin checks (role, session hash, etc.)
      // ctx.reject(403, "admin check failed");
    } else if (path.startsWith("/user-service/")) {
      // User-level checks
    } else if (path.startsWith("/chat-service/")) {
      // Chat-specific checks
    }
  },
};
```

---

## Adding plugin dependencies

### Deno-first dependency policy

Plugins run in the Conduit **Deno** runtime — not Node.

- Prefer `jsr:` packages first
- Use `npm:` packages when needed and Deno-compatible
- Avoid CommonJS / Node-only patterns (`require(...)`, Node globals)

### Redis precheck (recommended default)

Redis is already available in the compose stack (`cache` profile) and exposed via `ctx.services.cache`:

```typescript
import type { GatewayContext } from "../runtime/shared/types.ts";

export default {
  beforeRequest(ctx: GatewayContext): void {
    const authHeader = (ctx.request?.headers as Record<string, string>)?.Authorization;
    const token = authHeader?.replace("Bearer ", "").trim() ?? "";

    if (!token) ctx.reject!(401, "missing token");

    const session = ctx.services?.cache.get(`session:${token}`);
    if (!session) ctx.reject!(401, "invalid or expired session");
  },
};
```

**Connect Redis via `CONDUIT_REDIS_URL`:**

The runtime reads a standard Redis connection URL. Set it before starting the gateway (or in `.env` for Docker Compose).

| Setup | `CONDUIT_REDIS_URL` example |
|---|---|
| Local, no auth | `redis://localhost:6379` |
| Password only | `redis://:yourpassword@localhost:6379` |
| Username + password (Redis ACL) | `redis://myuser:yourpassword@localhost:6379` |
| Docker Compose (`cache` profile) | `redis://:yourpassword@redis:6379` — host is the compose service name, not `localhost` |

**No password (local dev):**

```bash
export CONDUIT_REDIS_URL=redis://localhost:6379
docker compose --profile cache up --build
```

**Password-protected Redis:**

```bash
# Password-only auth (note the leading colon before the password)
export CONDUIT_REDIS_URL=redis://:yourpassword@localhost:6379
docker compose --profile cache up --build
```

**Docker Compose with password** — runtime runs inside the compose network, so point at the `redis` service:

```bash
export CONDUIT_REDIS_URL=redis://:yourpassword@redis:6379
docker compose --profile cache up --build
```

If your Redis server uses ACL usernames (Redis 6+):

```bash
export CONDUIT_REDIS_URL=redis://myuser:yourpassword@localhost:6379
```

URL-encode special characters in passwords (e.g. `@` → `%40`).

**Team setup** — copy `.env.example` to `.env` and set the URL there:

```bash
cp .env.example .env
# CONDUIT_REDIS_URL=redis://:yourpassword@redis:6379
docker compose --profile cache up --build
```

### Other dependencies (e.g. JWT)

```typescript
import type { GatewayContext } from "../runtime/shared/types.ts";
import { jwtVerify } from "npm:jose";

export default {
  async beforeRequest(ctx: GatewayContext): Promise<void> {
    const authHeader = (ctx.request?.headers as Record<string, string>)?.Authorization ?? "";
    const token = authHeader.startsWith("Bearer ") ? authHeader.slice(7).trim() : "";

    if (!token) ctx.reject!(401, "missing bearer token");

    try {
      const secret = new TextEncoder().encode("dev-secret");
      await jwtVerify(token, secret);
    } catch {
      ctx.reject!(401, "invalid token");
    }
  },
};
```

### Runtime permissions

> **Heads up:** Plugin dependencies that call external services need network permission in the Deno runtime.
>
> - **Docker sidecar mode:** update `--allow-net=...` in [`docker-compose.yml`](docker-compose.yml)
> - **Embedded mode:** the allowlist is built from configured upstream hosts
>
> If a dependency needs env vars (API keys, endpoints), make sure the runtime is configured to expose them.

---

## Tests

```bash
go test ./...
deno test runtime/patch/patch_test.ts
deno test runtime/core/executor_acl_test.ts
deno test runtime/context/context_semantics_test.ts
```

---

## Docker

### Build

```bash
docker build -t conduit:dev .
docker compose up --build
```

### Services

| Service | Description |
|---|---|
| `core` | Go gateway container (includes Deno tooling) |
| `runtime` | Deno runtime sidecar container |
| `upstream` | Mock upstream used by route examples |
| `redis` *(profile: `cache`)* | Optional — for plugin cache helpers |
| `postgres` *(profile: `db`)* | Optional — for plugin DB helpers |

`core` runs with `CONDUIT_EXTERNAL_RUNTIME=true` and uses `conduit.docker.config.json` to connect to the sidecar socket at `/tmp/conduit.sock`.

### Configuration

Match isolate count to `pluginPoolSize` (default `4`):

```bash
export CONDUIT_PLUGIN_POOL_SIZE=4
```

Start optional dependencies only when needed:

```bash
docker compose --profile cache --profile db up --build
```

To wire plugin cache writes to Redis from the runtime:

```bash
# No auth (compose network — host is the redis service name)
export CONDUIT_REDIS_URL=redis://redis:6379

# Password-protected Redis
export CONDUIT_REDIS_URL=redis://:yourpassword@redis:6379

docker compose --profile cache up --build
```

---

## Getting help

Something not working? Here are a few good places to start:

- **Check the logs** — all plugin errors and rejected requests are logged. If a `traceId` is present, filter with `[trace:<id>]` to follow a request end-to-end.
- **Browse the bundled examples** in `./plugins` — they cover auth, logging, header rewrites, and route control.
- **Open an issue** on GitHub if you think you've found a bug or something's missing from the docs.
- **Contributions are welcome** — PRs, bug reports, and feedback all help.