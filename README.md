# Conduit Gateway

Conduit is a programmable API gateway. **You customize its behavior by writing TypeScript plugins** — drop a file in `./plugins`, and Conduit runs it on every request.

You do not need to touch, build, or understand the Go core. That layer proxies traffic and loads your plugins; treat it as infrastructure you can ignore while you work in `./plugins` against the `ctx` API.

## Quick start

### 1. Run the gateway (minimal setup)

```bash
git clone https://github.com/your-org/conduit.git
cd conduit
go run ./cmd/conduit -config conduit.config.json
```

This starts the gateway on `:8080` and boots the Deno plugin runtime, which hot-reloads plugins when `.ts` files change in `./plugins`. You only need this running so you can try plugins locally — the gateway itself is not what you customize.

### 2. Write a plugin (this is the main workflow)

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

Save the file, then send a request. Your `beforeRequest` hook runs before the upstream call; `afterResponse` runs after, with `ctx.response` populated.
Hot reload picks up plugin `.ts` file create/modify/remove events automatically; restart is only needed for runtime-level config or process changes.

Types for `ctx` live in `[runtime/shared/types.ts](runtime/shared/types.ts)`.

## Writing your first plugin

Every plugin is a default export with one or more **lifecycle hooks**:


| Hook            | When it runs                                     |
| --------------- | ------------------------------------------------ |
| `onLoad`        | Once at startup — warm caches, read config       |
| `beforeRequest` | Before the request is proxied upstream           |
| `afterResponse` | After the upstream response is captured          |
| `onError`       | When a hook in *this* plugin throws unexpectedly |


**Request flow:** all plugins' `beforeRequest` hooks (in filename order) → upstream proxy → all plugins' `afterResponse` hooks.

**Filename order:** prefix files with numbers when order matters — `001-auth.ts` runs before `002-logging.ts`.

- Prefixes are recommended for predictable ordering (`001-`, `002-`, `003-`, ...).
- Prefixes are optional if ordering truly does not matter.
- Without prefixes, files still load and run in lexical filename order.

**Plugin folder organization (recommended):**

- Keep plugin **entry files** at the top level of `./plugins` (for example `001-auth.ts`).
- It is safe to create folders for shared code and organization (for example `plugins/lib`, `plugins/domain`, `plugins/shared`).
- Import helpers from those folders into top-level entry plugins.
- Files inside subfolders are helper modules by default; top-level `.ts` files are what Conduit loads as plugin entries.

Example layout:

```text
plugins/
  001-auth.ts
  002-logging.ts
  003-header-rewrite.ts
  lib/
    auth/
      token.ts
    http/
      headers.ts
  domain/
    tenant/
      policy.ts
```

**Shared data on `ctx`:**

- `ctx.request` — **read-only** inbound snapshot (`method`, `path`, `headers`, `query`, `body`); frozen, so mutate via the APIs below instead
- `ctx.response` — outbound builder: `setStatus(code)`, `setHeader(name, value)`, `setBody(body)`
- `ctx.user` — identity set by auth plugins, readable by later plugins
- `ctx.state` — per-request store shared across hooks: `state.get(key)`, `state.set(key, value)`, `state.has(key)`
- `ctx.log` — structured logging (`info`, `warn`, `error`)
- `ctx.reject(status, message)` — stop the pipeline and return an HTTP error
- `ctx.forward(target)` — proxy to a different upstream URL instead
- `ctx.services` — `http` and `cache` helpers for side effects inside hooks

When a request has `traceId`, runtime and plugin logs are prefixed with `[trace:<id>]` for grouped CLI scanning.

`ctx.reject()` is intentional control flow, not an error. `onError` is for unexpected throws.

See the bundled examples for fuller patterns:

- `[plugins/001-auth.ts](plugins/001-auth.ts)` — gate requests with a bearer token, populate `ctx.user`
- `[plugins/002-logging.ts](plugins/002-logging.ts)` — log request start/finish and measure duration via `ctx.state`
- `[plugins/003-header-rewrite.ts](plugins/003-header-rewrite.ts)` — rewrite response headers in `afterResponse`
- `[plugins/004-route-control.ts](plugins/004-route-control.ts)` — reject blocked routes or forward selected routes in `beforeRequest`

```bash
# allowed (auth plugin sets user, logging plugin records it)
curl -H 'Authorization: Bearer dev-token' http://localhost:8080/your-route

# rejected with 401
curl http://localhost:8080/your-route
```

## Multi-service routing example

You can route multiple backend services behind one gateway and run the same plugin chain before forwarding.

Example services:

- `user-service:2001`
- `admin-service:2002`
- `chat-service:2003`

Example route config:

```json
{
  "listen": ":8080",
  "pluginsDir": "./plugins",
  "pluginPoolSize": 4,
  "routes": [
    { "path": "/user-service/*", "upstream": "http://user-service:2001" },
    { "path": "/admin-service/*", "upstream": "http://admin-service:2002" },
    { "path": "/chat-service/*", "upstream": "http://chat-service:2003" }
  ]
}
```

How requests flow:

1. Request hits gateway (`:8080`), e.g. `/user-service/profile`.
2. All `beforeRequest` hooks run in plugin file order (`001`, `002`, ...).
3. If checks pass, gateway proxies once to the matched upstream (`user-service:2001` here).
4. All `afterResponse` hooks run in the same plugin order.
5. Final response returns to client.

Use this pattern to implement per-service policy checks in plugins (Redis lookups, hash/signature verification, role checks, tenant policy, and so on).

Typical policy plugin sketch:

```typescript
import type { GatewayContext } from "../runtime/shared/types.ts";

const USER_PREFIX = "/user-service/";
const ADMIN_PREFIX = "/admin-service/";
const CHAT_PREFIX = "/chat-service/";

function readPath(ctx: GatewayContext): string {
  const path = ctx.request?.path;
  return typeof path === "string" ? path : "/";
}

export default {
  beforeRequest(ctx: GatewayContext): void {
    const path = readPath(ctx);

    if (path.startsWith(ADMIN_PREFIX)) {
      // Example: strict admin checks (redis/session/hash/role)
      // ctx.reject(403, "admin check failed");
    } else if (path.startsWith(USER_PREFIX)) {
      // Example: user checks
    } else if (path.startsWith(CHAT_PREFIX)) {
      // Example: chat checks
    }
  },
};
```

## Adding plugin dependencies for prechecks

For this project, the best default precheck example is Redis, because Redis is already available in the compose stack (`cache` profile) and `ctx.services.cache` is exposed in plugin context.

### Deno-first dependency policy

Plugins run in the Conduit Deno runtime, not a Node runtime.

- Prefer `jsr:` packages first.
- Use `npm:` packages when needed and when they are compatible with Deno runtime execution.
- Avoid CommonJS/Node-only patterns in plugins (for example `require(...)` and assumptions about Node process/runtime globals).

In short: write plugins for Deno semantics to keep dependencies lightweight and predictable.

Redis precheck example:

```typescript
import type { GatewayContext } from "../runtime/shared/types.ts";

const TOKEN_PREFIX = "session:";

export default {
  beforeRequest(ctx: GatewayContext): void {
    const authHeader = (ctx.request?.headers as Record<string, string> | undefined)
      ?.Authorization;
    const token = authHeader?.replace("Bearer ", "").trim() ?? "";
    if (!token) {
      ctx.reject!(401, "missing token");
    }

    const cachedSession = ctx.services?.cache.get(`${TOKEN_PREFIX}${token}`);
    if (!cachedSession) {
      ctx.reject!(401, "invalid or expired session");
    }
  },
};
```

To use Redis-backed caching in the runtime, set `CONDUIT_REDIS_URL` and start the optional Redis profile:

```bash
export CONDUIT_REDIS_URL=redis://localhost:6379
docker compose --profile cache up --build
```

Password-protected Redis URL format:

```bash
export CONDUIT_REDIS_URL=redis://:yourpassword@localhost:6379
```

For team setup, copy [`.env.example`](.env.example) to `.env` and fill in your values:

```bash
cp .env.example .env
```

If your `beforeRequest` logic needs another external dependency (custom cache, SDK, verifier, etc.), you can still add it directly in plugin code (`npm:` or `jsr:` imports).

Example (non-Redis): JWT verification with a third-party library:

```typescript
import type { GatewayContext } from "../runtime/shared/types.ts";
import { jwtVerify } from "npm:jose";

const UNAUTHORIZED_STATUS = 401;

function readBearerToken(ctx: GatewayContext): string {
  const headers = ctx.request?.headers as Record<string, string> | undefined;
  const authHeader = headers?.Authorization ?? "";
  if (!authHeader.startsWith("Bearer ")) {
    return "";
  }
  return authHeader.slice("Bearer ".length).trim();
}

export default {
  async beforeRequest(ctx: GatewayContext): Promise<void> {
    const token = readBearerToken(ctx);
    if (!token) {
      ctx.reject!(UNAUTHORIZED_STATUS, "missing bearer token");
    }

    try {
      const secret = new TextEncoder().encode("dev-secret");
      await jwtVerify(token, secret);
    } catch {
      ctx.reject!(UNAUTHORIZED_STATUS, "invalid token");
    }
  },
};
```

Recommended structure:

- Keep top-level plugin files (`00N-*.ts`) focused on hook orchestration.
- Put dependency-heavy logic in folders like `plugins/lib/...` or `plugins/domain/...`.

### Runtime permission note (important)

Plugin dependencies that call external services need network permission in the Deno runtime.

- In Docker sidecar mode, update the runtime `--allow-net=...` list in `[docker-compose.yml](docker-compose.yml)`.
- In embedded mode, the allowlist is built by the supervisor from configured upstream hosts.

If a dependency needs environment variables (API keys, endpoints), ensure the runtime is configured to allow and provide those env vars before relying on them.

In short: adding a dependency is easy in plugin code, but external I/O also requires matching runtime permissions/config.

## Prerequisites

To **write plugins**, you need:

- [Deno](https://deno.com/) 1.46+ (`deno --version`) — for types and optional `deno test`

To **run the gateway locally**, you also need:

- Go 1.25.5+

Plugin authors working against a shared or Docker-hosted gateway may only need Deno (or any editor with TypeScript support) and access to `./plugins`.

## Tests

```bash
go test ./...
deno test runtime/patch/patch_test.ts
```

## Docker

### Build core image

```bash
docker build -t conduit:dev .
```

### Compose stack

```bash
docker compose up --build
```

Services:

- `core`: Go gateway container (includes Deno tooling).
- `runtime`: Deno runtime sidecar container.
- `upstream`: mock upstream service used by route examples.
- `redis` (profile `cache`) and `postgres` (profile `db`) are optional plugin-dev helpers; the gateway core does not require them.

`core` runs with `CONDUIT_EXTERNAL_RUNTIME=true` and uses `conduit.docker.config.json` so it connects to the sidecar socket at `/tmp/conduit.sock`.

Set runtime isolate count to match `pluginPoolSize` (default `4`):

```bash
export CONDUIT_PLUGIN_POOL_SIZE=4
```

Start optional dependencies only when needed:

```bash
docker compose --profile cache --profile db up --build
```

To optionally wire plugin cache writes to Redis from the runtime, set `CONDUIT_REDIS_URL` for the runtime process (for example `redis://localhost:6379`).