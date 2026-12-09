# Development

This repository builds the pure-Go `ctm` executable with embedded web assets (`internal/web/web/`) and authoring/setup guides (`internal/core/builtin/`). Git must be on `PATH` at runtime.

## Build and check

```sh
go build -o ctm ./cmd/ctm
gofmt -l cmd internal
go vet ./...
go test ./...
go install ./cmd/ctm
```

Frontend (`web/` builds into `internal/web/web/`):

```sh
cd web && npm run typecheck && npm run build
```

Browser check (needs Playwright + Chromium):

```sh
NODE_PATH="$HOME/.local/lib/node_modules" CTM_BIN=./ctm node scripts/check-web.cjs
```

## Structure

- `cmd/ctm`: entry point and signal handling.
- `internal/core`: all domain rules, OKF v0.3 parsing, search, validation, 3-way `base` merge, local bindings, skill library, Git storage, and embedded guides (`builtin/`).
- `internal/cli`, `internal/mcp`, `internal/web`: thin adapters over `internal/core`.
- `web/`: React/TypeScript/Vite frontend compiled into `internal/web/web/`.
- `internal/contract`: cross-interface contract tests verifying behavior equivalence across CLI, MCP, and web.
- `internal/lint`: static checks enforced by `go test ./...`.

## Rules enforced by `internal/lint`

- **No comments (`comments_test.go`)**: Go, JS, CSS, and HTML files must contain no comments; only Go directives (`//go:`) are allowed.
- **Adapter import boundaries (`imports_test.go`)**: `internal/web` and `internal/mcp` must not directly import `os`, `os/exec`, `io/fs`, `path/filepath`, or YAML packages.
- **Web `--base-path` discipline (`web_paths_test.go`)**: `web/src/` must not call `fetch(` directly outside `api.ts`, hardcode root `href="/`/`src="/` or `/api/` literals, or read `ctm-base` outside `base.ts`. Route API calls through `api.ts` and navigation URLs through `nav.ts` / `appPath()`.

## Web HTTP conventions

`ctm web` serves the embedded SPA and JSON API under optional `--base-path` (default `""`), redirecting `<base>` to `<base>/` (308) and injecting `<meta name="ctm-base">`. See `internal/web/web.go` for the exact endpoint list.

- All `POST /api/*` requests require `X-CTM: 1` (8 MiB body limit) and exchange UTF-8 JSON.
- Error responses return `{"error": "<message>", "code": "<code>", ...}` mapped from `internal/core` sentinel errors:
  - `404` `not_found` (`core.ErrNotFound`)
  - `409` `conflict` (`core.ErrConflict` / `*core.ConflictError`), `done_blocked` (`core.ErrDoneBlocked` / `*core.DoneBlockedError`), `skill_conflict` (`core.ErrSkillConflict`)
  - `400` `failed` (validation and domain errors)
  - `403` / `405` (missing `X-CTM: 1` or unsupported method)
