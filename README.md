# Conduit Gateway MVP

Programmable API gateway with a Go control plane and a Deno plugin runtime.

## Prerequisites

- Go 1.25.5+
- [Deno](https://deno.com/) 1.46+ (`deno --version`)

## Quick Start (Local)

```bash
git clone https://github.com/your-org/conduit.git
cd conduit
go run ./cmd/conduit -config conduit.config.json
```

The runtime supervisor starts `runtime/main.ts` automatically, loads plugins from `./plugins`, and listens on `:8080`.

## Example Plugins

- `plugins/001-auth.ts`: enforces `Authorization: Bearer dev-token` in `beforeRequest`.
- `plugins/002-logging.ts`: logs request start, response duration, and plugin errors.

## Tests

```bash
go test ./...
deno test runtime/patch_test.ts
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
- `redis` (profile `cache`) and `postgres` (profile `db`) are optional.

`core` runs with `CONDUIT_EXTERNAL_RUNTIME=true` and uses `conduit.docker.config.json` so it connects to the sidecar socket at `/tmp/conduit.sock`.

Start optional dependencies when needed:

```bash
docker compose --profile cache --profile db up --build
```
