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

- `cmd/ctm`: composition root wiring `internal/plugins/defaults.Registry()`, `internal/server.Run`, `internal/client.SpawnDetachedServer`, and `internal/cli.Run`.
- `internal/server`: unified resident server hosting the local `host.Service`, `client.Manager` (persistent remote connection pool), local HTTP web server (`internal/web`), `tailcat` share controller (`.ctm/share.json`), and a secret-authenticated `127.0.0.1` TCP bridge (`.ctm/server.json`, mode `0600`).
- `internal/store`: Markdown document store (`knowledge/`), lossless YAML frontmatter parsing/updating, arbitrary `Meta` filtering (scalar, slice, dot-path, inline `[key]` / `[key:val]`), markdown links, immutable revision store (`.ctm/objects/`, `.ctm/revs/`, `.ctm/HEAD`), unified diff, and line-level diff3 3-way `base` merge.
- `internal/okf`: OKF v0.3 convention layer — standard fields, trust tier (`unverified`, `machine-confirmed`, `human-reviewed`, `demoted`, `stale`), `index.md` generation, frontmatter mutations, and base validation.
- `internal/core`: `Home` facade, `Doc` (embeds `store.Doc` and `okf.Fields`), host-side skill repository (`go-git` for `skills/vendor/`), and plugin interfaces/registry (`Plugin`, `WriteChecker`, `WebPlugin`).
- `internal/protocol`: transport-independent `Backend` interface, typed RPC requests/responses, structured errors, and framed JSON-RPC 2.0 client/server (`ServeRPC`, `RPCClient`).
- `internal/host`: `Service` implementing `protocol.Backend`, `PeerManager` (`.ctm/peers.json`, `.ctm/pairing-tickets.json`, in-memory temporary peers with RBAC), revision watcher/broadcaster, and `TailcatShare` adapter.
- `internal/transport/tailcat`: `github.com/tailscale/tailcat` WireGuard E2EE listener/dialer, persistent identity key storage, and pairing/auth handshake.
- `internal/transport/ssh`: `~/.ssh/config` parser and system `ssh` stream transport invoking remote `ctm server --bridge`.
- `internal/client`: server discovery/auto-start (`EnsureServer`, `DialServerRPC`, `DialServerRaw`, `QueryServerStatus`, `StopServer`), `Manager` (local in-process `host.Service` + remote RPC connection pool), `~/.ctm/hosts.json`, per-host `~/.ctm/bindings.json` (2-tier `Host → Binding` resolution), and copy-based skill sync (`~/.ctm/skills-state.json`).
- `internal/plugins/spec`: matches `type: spec`, embeds `spec-guide.md`, provides `Inspect`, `Validate`, `CheckWrite`, and web actions (`GET board`, `POST resolve`).
- `internal/plugins/task`: matches `type: task`, embeds `task-guide.md`, provides `Inspect`, `Validate`, `CheckWrite`, CLI command `ctm task next`, and web actions (`GET next`, `POST check`).
- `internal/plugins/defaults`: builds the default `*core.Registry`.
- `internal/cli`, `internal/web`: thin adapters over `internal/client` and `internal/protocol`.
- `web/`: React/TypeScript/Vite frontend compiled into `internal/web/web/`, with plugin registry under `web/src/plugins/`.
- `internal/contract`: cross-interface contract tests verifying behavior equivalence across CLI and web.
- `internal/lint`: static checks enforced by `go test ./...`.

## Rules enforced by `internal/lint`

- **No comments (`comments_test.go`)**: Go, JS, CSS, and HTML files must contain no comments; only Go directives (`//go:`) are allowed.
- **Import boundaries (`imports_test.go`)**:
  - `internal/store` must not import `okf`, `core`, `plugins`, `protocol`, `host`, `client`, or `server`.
  - `internal/okf` must not import `store`, `core`, `plugins`, `protocol`, `host`, `client`, or `server`.
  - `internal/protocol` must not import `store`, `okf`, `core`, `plugins`, `host`, `client`, `server`, `cli`, or `web`.
  - `internal/core` must not import `plugins`, `cli`, `web`, `protocol`, `host`, `client`, or `server`.
  - `internal/cli` must not import `plugins`, `core`, `store`, `host`, or `server`.
  - `internal/web` must not import `os`, `os/exec`, `io/fs`, `path/filepath`, YAML packages, `plugins`, `core`, `store`, `host`, or `server`.
- **Web `--base-path` discipline (`web_paths_test.go`)**: `web/src/` must not call `fetch(` directly outside `api.ts`, hardcode root `href="/`/`src="/` or `/api/` literals, or read `ctm-base` outside `base.ts`.

## Web HTTP conventions

`ctm web` prints the running server's web URL. The server serves the embedded SPA and JSON API under optional `--base-path` (default `""`), redirecting `<base>` to `<base>/` (308) and injecting `<meta name="ctm-base">`. All `/api/*` endpoints accept `?host=<id>` or `X-CTM-Host` header (default `"local"`).

- Host & device endpoints: `GET hosts`, `POST hosts/default`, `POST hosts/connect-pair`, `POST hosts/connect-ssh`, `POST hosts/remove`, `GET ssh-hosts`, `GET host-peers`, `POST host-share`, `POST host-pair-key`, `POST host-peer-revoke`, `POST skill-sync`.
- Document, search, history, guide, and skill endpoints: `GET overview`, `GET tree`, `GET docs`, `GET doc`, `POST doc-save`, `POST doc-update`, `POST doc-create`, `POST doc-verify`, `POST doc-unverify`, `POST doc-deprecate`, `POST doc-restore`, `POST doc-delete`, `POST folder-create`, `POST folder-delete`, `GET search`, `GET search-suggest`, `GET guides`, `GET help`, `GET attention`, `GET attention-count`, `GET doc-history`, `GET doc-diff`, `GET history-diff`, `POST history-revert`, `GET start-preview`, `GET events`, `skill-*`.
- Plugin endpoints dispatch through `/api/plugins/<name>/<action>` via `protocol.Backend.PluginCall`.
- All `POST /api/*` requests require `X-CTM: 1` (8 MiB body limit) and exchange UTF-8 JSON.
- Error responses return `{"error": "<message>", "code": "<code>", ...}` (`404 not_found`, `401 unauthorized`, `403 forbidden`, `409 conflict|write_blocked|skill_conflict`, `400 failed`).
