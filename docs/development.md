# Development

This repository builds the `ctm` executable. It is pure Go with no native dependencies. Git must be on PATH at runtime.

## Build and check

```sh
go build -o ctm ./cmd/ctm
gofmt -l cmd internal
go vet ./...
go test ./...
go install ./cmd/ctm
```

Browser check (needs Playwright + Chromium):

```sh
NODE_PATH="$HOME/.local/lib/node_modules" CTM_BIN=./ctm node scripts/check-web.cjs
```

## Structure

- `cmd/ctm`: entry point and signal handling.
- `internal/cli`: Cobra commands and text/JSON rendering (`cli.go`, `commands.go`).
- `internal/ctm`:
  - `home.go`: home discovery, directory layout (`knowledge/`, `specs/`, `tasks/`, `skills/`), locking, scopes, and path rules.
  - `doc.go`: YAML 1.2 frontmatter parsing, permissive OKF v0.3 model, computed trust tiers and demotion, view loading.
  - `okf.go`: relative Markdown link extraction, `index.md` sync, `log.md` updates, concept write/verify/deprecate/delete, neighbors, session start summary.
  - `search.go`: zero-dependency in-memory Okapi BM25 search with OKF filters and Korean stem matching.
  - `validate.go`: OKF v0.3 conformance and drift validation (`okf_version`, subdir `index.md`, `log.md`, timestamps, broken links, `stale_after`, demotion, source drift, index drift, spec item IDs, task dependency graph and spec coverage refs).
  - `history.go`: Git commit history, diff, revert, and OKF attention report.
  - `migrate.go`: legacy CTM home migration into OKF v0.3 layout (knowledge and tasks).
  - `mcp.go`: embedded pure-Go stdio MCP server (JSON-RPC 2.0 tools and `ctm:///` resources).
  - `spec.go`: OKF v0.3 spec documents under `specs/<ws>/<slug>/spec.md`, per-document IDs (`US`/`R`/`D`/`Q`), coverage derivation, status transitions, and completion cleanup. Auxiliary files under a spec folder (`specs/<ws>/<slug>/<other>.md`) may still be verified or unverified directly via `VerifyDoc`/`UnverifyDoc`, but do not have an independent status lifecycle and are excluded from `NeedsAttention`, `Stats`, and web spec status/verification controls.
  - `task.go`: OKF v0.3 task documents under `tasks/<ws>/`, checklist verification gates, `x-depends-on` frontier scheduling, and reference-counted completion cleanup.
  - `skill.go`, `skillfiles.go`: standalone skill library and symlink exposure under `skills/`.
  - `git.go`: Git wrapper.
  - `web.go`, `web/`: HTTP API and embedded viewer assets.
  - `builtin/`: embedded `setup.md` and `start.md` guides.

## Verification

`internal/lint` fails on any comment in Go, JS, CSS, or HTML files other than Go directives (`//go:`).
