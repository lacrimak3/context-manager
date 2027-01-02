# Development

This repository builds the cross-platform pure-Go `ctm` executable (`CGO_ENABLED=0`) with embedded web assets (`internal/web/web/`), core guides (`internal/core/builtin/`), and plugin guides (`internal/plugins/*/*.md`).

## Build and check

```sh
cd web && npm run typecheck && npm run build
gofmt -l cmd internal
go vet ./...
go test -race ./...
CGO_ENABLED=0 go build -o ctm ./cmd/ctm
```

Browser check (needs Playwright + Chromium):

```sh
NODE_PATH="$HOME/.local/lib/node_modules" CTM_BIN=./ctm node scripts/check-mermaid.cjs
```

## Architecture

- `cmd/ctm`: composition root wiring `internal/plugins/defaults.Registry()`, `internal/api.NewServer` + `internal/api.NewLocalClient` (for standalone local CLI), `internal/server.Run` (for `ctm serve`), and `internal/cli.Run`.
- `internal/store`: Markdown document store (`knowledge/`), lossless YAML frontmatter parsing/updating, arbitrary `Meta` filtering (scalar, slice, dot-path, inline `[key]` / `[key:val]`), markdown links, immutable revision store (`.ctm/objects/`, `.ctm/revs/`, `.ctm/HEAD`), unified diff, and line-level diff3 3-way `base` merge.
- `internal/okf`: OKF v0.3 convention layer — standard fields, trust tier (`unverified`, `machine-confirmed`, `human-reviewed`, `demoted`, `stale`), `index.md` generation, frontmatter mutations, and base validation.
- `internal/core`: `Home` facade, `Doc` (embeds `store.Doc` and `okf.Fields`), host-side skill repository (`go-git` for `skills/vendor/`), per-device skill config (`.ctm/devices.json`), and plugin interfaces/registry (`Plugin`, `WriteChecker`, `WebPlugin`).
- `internal/api`: pure-domain HTTP API server (`Server`, `http.Handler`), peer & pairing ticket store (`PeerStore`, `.ctm/peers.json`, `.ctm/pairing-tickets.json`), Bearer & browser session authentication (`ctm_session`), SSE revision broadcaster (`/api/events`), and typed Go client (`Client`, supporting both in-memory `NewLocalClient` and remote HTTP `NewRemoteClient`).
- `internal/web`: pure static SPA `http.Handler` serving embedded `web/` assets under optional `--base-path` (injecting `<meta name="ctm-base">` and redirecting `<base>` to `<base>/`) and delegating `/api/*` to the injected `API` handler.
- `internal/server`: `ctm serve` runtime wiring `core.Discover`, `api.NewServer`, `web.NewHandler`, `CTM_HOST_TOKEN`, optional startup `--pair` ticket issuance, and graceful HTTP shutdown.
- `internal/client`: client-side connection config (`~/.ctm/client.json`, `CTM_CLIENT_CONFIG`), pairing code exchange (`ConnectWithPairCode`), local folder-to-workspace bindings (`~/.ctm/bindings.json`), and copy-based local skill sync & upload (`~/.ctm/skills-state.json`, `SyncSkills`, `PushSkillDir`).
- `internal/cli`: thin Cobra CLI adapter over `internal/api.Client` and `internal/client` with zero background daemon.
- `internal/plugins/spec`: matches `type: spec`, embeds `spec-guide.md`, provides `Inspect`, `Validate`, `CheckWrite`, and web actions (`GET board`, `POST resolve`).
- `internal/plugins/task`: matches `type: task`, embeds `task-guide.md`, provides `Inspect`, `Validate`, `CheckWrite`, CLI command `ctm task next`, and web actions (`GET next`, `POST check`).
- `internal/plugins/defaults`: builds the default `*core.Registry`.
- `web/`: React/TypeScript/Vite frontend compiled into `internal/web/web/`, with plugin registry under `web/src/plugins/`.
- `internal/contract`: cross-interface contract tests verifying behavior equivalence across local CLI, remote HTTP CLI, and web API.
- `internal/lint`: static checks enforced by `go test ./...`.

## Rules enforced by `internal/lint`

- **No comments (`comments_test.go`)**: Go, JS, CSS, and HTML files must contain no comments; only Go directives (`//go:`) are allowed.
- **Import boundaries (`imports_test.go`)**:
  - Legacy directories `internal/protocol`, `internal/host`, and `internal/transport` must not exist.
  - `internal/store` must not import `okf`, `core`, `plugins`, `api`, `client`, `cli`, `web`, or `server`.
  - `internal/okf` must not import `store`, `core`, `plugins`, `api`, `client`, `cli`, `web`, or `server`.
  - `internal/core` must not import `plugins`, `api`, `client`, `cli`, `web`, or `server`.
  - `internal/api` may only import `ctm/internal/core` and Go stdlib (no `store`, `okf`, `plugins`, `client`, `cli`, `web`, `server`, or external packages).
  - `internal/client` must not import `store`, `okf`, `core`, `plugins`, `cli`, `web`, or `server`.
  - `internal/cli` must not import `store`, `okf`, `core`, `plugins`, or `server`.
  - `internal/web` must not import `os`, `os/exec`, `io/fs`, `path/filepath`, YAML packages, `store`, `okf`, `core`, `plugins`, `api`, `client`, `cli`, or `server`.
  - `internal/server` must not import `store`, `okf`, `plugins`, `client`, or `cli`.
- **Web `--base-path` discipline (`web_paths_test.go`)**: `web/src/` must not call `fetch(` directly outside `api.ts`, hardcode root `href="/`/`src="/` or `/api/` literals, or read `ctm-base` outside `base.ts`.

## HTTP API conventions

`ctm serve` serves the embedded SPA and single pure-domain `/api/*` JSON API under optional `--base-path` (default `""`), redirecting `<base>` to `<base>/` (308) and injecting `<meta name="ctm-base">`.

- **Authentication**:
  - Loopback binds (`127.0.0.1`, `localhost`, `::1`) enable `AllowLocalUnauth`, allowing browser and local API requests without a token as the `host` device.
  - Non-loopback binds require either `Authorization: Bearer <token>` (peer device token or `CTM_HOST_TOKEN`) or an HttpOnly `ctm_session` browser cookie obtained via `POST /api/auth/login`.
  - Auth endpoints (exempt from auth middleware): `GET /api/auth/session`, `POST /api/auth/login`, `POST /api/auth/logout`, `POST /api/pair/exchange`.
- **CSRF & body limits**:
  - All non-Bearer `POST /api/*` requests require `X-CTM: 1`.
  - Request bodies are UTF-8 JSON bounded to 8 MiB (`16 MiB` for `POST /api/skills/upload`).
- **Endpoints**:
  - Overview, docs, search, history, maintenance: `GET info`, `GET overview`, `GET tree`, `GET workspaces`, `GET start`, `GET builtin-guides`, `GET guides`, `GET help`, `GET docs`, `GET doc`, `GET doc/read`, `GET neighbors`, `POST doc/write`, `POST doc/create`, `POST doc/update`, `POST doc/save`, `POST doc/verify`, `POST doc/unverify`, `POST doc/deprecate`, `POST doc/restore`, `POST doc/delete`, `POST folder/create`, `POST folder/delete`, `GET|POST search`, `GET search/suggest`, `GET attention`, `GET attention/count`, `POST validate`, `POST sync-indexes`, `POST correct`, `POST dedup`, `GET history`, `GET diff`, `POST history/revert`, `GET events` (SSE).
  - Skills: `GET skills`, `GET skills/browse`, `GET skills/file`, `GET skills/folders`, `GET skills/updates`, `GET skills/manifest`, `POST skills/bundle`, `POST skills/upload`, `POST skills/new`, `POST skills/mkdir`, `POST skills/rmdir`, `POST skills/move`, `POST skills/fork`, `POST skills/add`, `POST skills/remove`, `POST skills/fetch`, `POST skills/resolve`.
  - Devices & pairing: `GET devices`, `GET devices/skills`, `POST devices/skills/apply`, `POST devices/skills/toggle`, `POST devices/skills/copy`, `POST devices/skills/synced`, `POST pair/tickets`, `POST pair/exchange`, `GET peers`, `POST peers/revoke`.
  - Plugins: `/api/plugins/<name>/<action>` dispatched to `core.WebPlugin`.
- **Error responses**: return `{"error": "<message>", "code": "<code>", ...}` (`404 not_found`, `401 unauthorized`, `403 forbidden`, `409 conflict|write_blocked|skill_conflict`, `400 invalid_path|failed`).
