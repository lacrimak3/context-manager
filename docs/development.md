# Development

This repository builds the pure-Go `ctm` executable with embedded web assets (`internal/web/web/`), core guides (`internal/core/builtin/`), and plugin guides (`internal/plugins/*/*.md`). Git must be on `PATH` at runtime.

## Build and check

```sh
cd web && npm run typecheck && npm run build
gofmt -l cmd internal
go vet ./...
go test ./...
go build -o ctm ./cmd/ctm
```

Browser check (needs Playwright + Chromium):

```sh
NODE_PATH="$HOME/.local/lib/node_modules" CTM_BIN=./ctm node scripts/check-mermaid.cjs
```

## 3-Tier Architecture

- `cmd/ctm`: composition root wiring `internal/plugins/defaults.Registry()` into `internal/cli.Run`.
- `internal/store`: pure Markdown document store (`knowledge/` only), lossless YAML frontmatter parsing/updating, arbitrary `Meta` filtering (scalar, slice, dot-path, inline `[key]` / `[key:val]`), markdown links, Git history, and 3-way `base` merge.
- `internal/okf`: OKF v0.3 convention layer — standard fields, trust tier (`unverified`, `machine-confirmed`, `human-reviewed`, `demoted`, `stale`), `index.md` generation, frontmatter mutations, and base validation.
- `internal/core`: `Home` facade, `Doc` (embeds `store.Doc` and `okf.Fields`), skill library, bindings, and plugin interfaces/registry (`Plugin`, `WriteChecker`, `WebPlugin`).
- `internal/plugins/spec`: matches `type: spec`, embeds `spec-guide.md`, provides `Inspect` (R/US/D/Q + linked task coverage), `Validate`, `CheckWrite`, and web actions (`GET board`, `POST resolve`).
- `internal/plugins/task`: matches `type: task`, embeds `task-guide.md`, provides `Inspect` (checklist + deps/frontier), `Validate`, `CheckWrite`, CLI command `ctm task next`, and web actions (`GET next`, `POST check`).
- `internal/plugins/defaults`: builds the default `*core.Registry`.
- `internal/cli`, `internal/web`: thin adapters over `internal/core` with no concrete plugin imports.
- `web/`: React/TypeScript/Vite frontend compiled into `internal/web/web/`, with an Obsidian-style plugin registry under `web/src/plugins/` (`views`, `sidebarSections`, `decorateNode`, `docView`, `createTemplates`).
- `internal/contract`: cross-interface contract tests verifying behavior equivalence across CLI and web.
- `internal/lint`: static checks enforced by `go test ./...`.

## Rules enforced by `internal/lint`

- **No comments (`comments_test.go`)**: Go, JS, CSS, and HTML files must contain no comments; only Go directives (`//go:`) are allowed.
- **Import boundaries (`imports_test.go`)**:
  - `internal/store` must not import `okf`, `core`, or `plugins`.
  - `internal/okf` must not import `store`, `core`, or `plugins`.
  - `internal/core` must not import `plugins`, `cli`, or `web`.
  - `internal/cli` must not import `plugins`.
  - `internal/web` must not import `os`, `os/exec`, `io/fs`, `path/filepath`, YAML packages, or `plugins`.
- **Web `--base-path` discipline (`web_paths_test.go`)**: `web/src/` must not call `fetch(` directly outside `api.ts`, hardcode root `href="/`/`src="/` or `/api/` literals, or read `ctm-base` outside `base.ts`. Route API calls through `api.ts` and navigation URLs through `nav.ts` / `appPath()`.

## Web HTTP conventions

`ctm web` serves the embedded SPA and JSON API under optional `--base-path` (default `""`), redirecting `<base>` to `<base>/` (308) and injecting `<meta name="ctm-base">`. See `internal/web/web.go` for the exact endpoint list.

- Generic document endpoints: `GET overview`, `GET tree`, `GET docs`, `GET doc` (includes `inspect`), `POST doc-save`, `POST doc-update`, `POST doc-create`, `POST doc-verify`, `POST doc-unverify`, `POST doc-deprecate`, `POST doc-restore`, `POST doc-delete`, `POST folder-create`, `POST folder-delete`, `GET search`, `GET guides`, `GET help`, `GET attention`, `GET attention-count`, `GET doc-history`, `GET doc-diff`, `GET history-diff`, `POST history-revert`, `GET start-preview`, `GET events`, `skill-*`.
- Plugin endpoints dispatch through `/api/plugins/<name>/<action>` to `WebPlugin.HandleWeb`.
- All `POST /api/*` requests require `X-CTM: 1` (8 MiB body limit) and exchange UTF-8 JSON.
- Error responses return `{"error": "<message>", "code": "<code>", ...}`:
  - `404` `not_found` (`core.ErrNotFound`)
  - `409` `conflict` (`core.ErrConflict` / `*core.ConflictError`), `write_blocked` (`core.ErrWriteBlocked` / `*core.WriteBlockedError`, includes `issues`), `skill_conflict` (`core.ErrSkillConflict`)
  - `400` `failed` (validation and domain errors)
  - `403` / `405` (missing `X-CTM: 1` or unsupported method)
