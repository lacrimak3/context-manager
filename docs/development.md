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
- `internal/cli`: thin Cobra CLI adapter and text/JSON rendering (`cli.go`, `commands.go`).
- `internal/core`: all domain logic, validation, search, and Git-backed storage:
  - `home.go`: home discovery, directory layout (`knowledge/`, `specs/`, `tasks/`, `skills/`), locking, scopes, path rules, and structured errors (`ErrNotFound`, `ErrInvalidPath`, `ErrConflict`/`ConflictError`, `ErrDoneBlocked`/`DoneBlockedError`).
  - `doc.go`: YAML 1.2 frontmatter parsing, permissive OKF v0.3 model, computed trust tiers and demotion, and high-level view loaders (`Overview`, `SpaceView`, `ReadDetail`).
  - `okf.go`: relative Markdown link extraction, `index.md` sync, `log.md` updates, structured concept write/update (`WriteConcept`, `UpdateConcept` with optional `Verify` and `Base`), verify/unverify/deprecate/restore/delete, neighbors, and session start summary (`EntryDoc` from `start.md` + index paths).
  - `optional.go`: `Opt[T]` tri-state optional field type distinguishing omitted vs. explicitly cleared fields in structured updates.
  - `merge.go`: `base` commit 3-way merge across attributes, task sections, and body blocks with `ConflictError` reporting.
  - `search.go`: zero-dependency in-memory Okapi BM25 search, unified inline query parser (`scope:`, `type:`, `trust:`, `status:`, `tag:`/`#tag`, `include:specs`, `include:tasks`, `include:deprecated`, `match:all` with quote escaping), Korean stem matching, default limit (`DefaultSearchLimit = 20`), total match count, parsed filter state, and folder-based `ListKnowledge` (`KnowledgeList`, `KnowledgeFolder`, `-R` recursive mode).
  - `validate.go`: OKF v0.3 conformance and drift validation (`okf_version`, subdir `index.md`, `log.md`, timestamps, broken links, `stale_after`, demotion, source drift, index drift, spec item IDs, task dependency graph and spec coverage refs, plus `--drift` quality warnings: `empty_spec_section`, `uncovered_requirement`, `empty_task_section`).
  - `history.go`: Git commit history, diff, revert, and OKF attention report (knowledge `draft` is included in `start`/search but excluded from attention).
  - `migrate.go`: legacy CTM home migration into OKF v0.3 layout (knowledge and tasks).
  - `spec.go`: OKF v0.3 spec documents under `specs/<ws>/<slug>/spec.md`, per-document IDs (`US`/`R`/`D`/`Q`), structured update (`SpecUpdate` with `Verify`/`Base`), coverage derivation, status transitions (blocking direct `done` bypass; allowing reopen from `done`), and `SpecDone` (`DoneBlockedError`). Auxiliary files under a spec folder (`specs/<ws>/<slug>/<other>.md`) may still be verified or unverified directly via `VerifyDoc`/`UnverifyDoc`, but do not have an independent status lifecycle and are excluded from `NeedsAttention`, `Stats`, and web spec status/verification controls.
  - `task.go`: OKF v0.3 task documents under `tasks/<ws>/`, structured update (`TaskUpdate` with `Base`), checklist toggling (`TaskCheck` with optional item text matching; blocked on `done` tasks), `x-depends-on` frontier scheduling, `TaskDone` (`DoneBlockedError`), and automatic parent spec reopen to `active` (preserving verification) when reopening a task under a `done` spec.
  - `skill.go`, `skillfiles.go`: standalone skill library and symlink exposure under `skills/` (`ErrSkillConflict`).
  - `git.go`: Git wrapper.
  - `guide.go`, `builtin/`: embedded `setup.md`, `start.md`, `spec-guide.md`, and `task-guide.md` guides (`Guide`, `BuiltinGuides`, `GuideByURI`).
- `internal/mcp`: thin pure-Go stdio MCP adapter (JSON-RPC 2.0 tools and `ctm:///` document + `ctm:///guides/*.md` authoring guide resources) calling `internal/core`.
- `internal/web`: thin HTTP API and embedded viewer adapter (`web.go`, `web/`) calling `internal/core`.
- `internal/contract`: cross-interface contract tests verifying CLI, MCP, and web equivalence (search, structured editing, base-commit merge/conflicts, checklist text matching, done/reopen/draft).
- `internal/lint`: static lint tests enforcing no code comments (`comments_test.go`) and package import boundaries (`imports_test.go`).

## Web HTTP API

`ctm web` supports a runtime `--base-path` prefix (default `""`, e.g. `--base-path /ctm`). The server redirects `<base>` to `<base>/` (308, preserving query parameters), injects `<meta name="ctm-base" content="<base>">` and prefixes static asset tags in `index.html`, and routes API/assets under `<base>/`. In `web/src/`, never hardcode root-relative `/...` URLs or concatenate a raw base string; route all API requests through `api.ts` and navigation URLs through `nav.ts` (which delegate to `appPath()` in `web/src/base.ts`).

All `POST /api/*` requests require the `X-CTM: 1` header (8 MiB body limit) and accept/return UTF-8 JSON.

### Read endpoints (`GET`)

- `/api/overview`: workspace list, counts, and attention summary.
- `/api/attention-count`: total attention item count for the topbar badge.
- `/api/space?id=<shared|workspace>&dir=<rel>&status=<filter>`: current folder's direct subfolders and knowledge documents (`ListKnowledge`), plus spec and task items for a space.
- `/api/doc?path=<rel>`: document metadata, `body`, rendered `html`, read-only `source`, `base` commit, `editable`/`edit_reason`, links, and spec/task details (`task_sections`).
- `/api/search`: unified search (`q`, `scope`, `type`, `trust`, `tag`, `status`, `deprecated=1`, `specs=1`, `tasks=1`, `all_terms=1`, `limit`); returns results, `total`, and `parsed` filter state.
- `/api/attention`: attention items, pending skill updates, recent 20 commits, and validation issues.
- `/api/history-diff`: commit diff (`?id=<commit>`) or skill update diff (`?skill=<source>`).
- `/api/skill-browse?path=<rel>`, `/api/skill-file?path=<rel>`, `/api/skill-folders`: skill library browsing.
- `/api/help`, `/api/start-preview?scope=<ws>`: embedded help (including `spec_guide`, `task_guide`) and `ctm start` preview.

### Write endpoints (`POST`, `X-CTM: 1`)

- Structured editing: `/api/concept-update`, `/api/spec-update`, `/api/task-update`, `/api/task-check` (accepts `base` for 3-way merge and `verify` for single-commit verification on knowledge/specs; raw source overwrite is not supported).
- Lifecycle & verification: `/api/spec-done`, `/api/task-done`, `/api/spec-status`, `/api/doc-verify`, `/api/doc-unverify`, `/api/doc-deprecate`, `/api/doc-restore`, `/api/doc-delete`.
- History: `/api/history-revert`.
- Skills: `/api/skill-mkdir`, `/api/skill-rmdir`, `/api/skill-move`, `/api/skill-fork`, `/api/skill-set`, `/api/skill-add`, `/api/skill-remove`, `/api/skill-fetch`, `/api/skill-resolve`.

### Error responses

Error responses return JSON `{"error": "<message>", "code": "<code>", ...}`:

- `404` `not_found`: `core.ErrNotFound`.
- `409` `conflict`: `core.ErrConflict` / `*core.ConflictError` (includes `conflicts: string[]` when present).
- `409` `done_blocked`: `core.ErrDoneBlocked` / `*core.DoneBlockedError` (includes `target`, `message`, `items: BlockingItem[]`).
- `409` `skill_conflict`: `core.ErrSkillConflict`.
- `400` `failed`: validation or other domain errors.
- `403` / `405`: missing `X-CTM: 1` header or unsupported HTTP method.

## Verification

- `internal/lint/comments_test.go` fails on any comment in Go, JS, CSS, or HTML files other than Go directives (`//go:`).
- `internal/lint/imports_test.go` fails if `internal/web` or `internal/mcp` directly imports `os`, `os/exec`, `io/fs`, `path/filepath`, or `gopkg.in/yaml.v3`.
- `internal/lint/web_paths_test.go` fails if `web/src/` contains direct `fetch(` outside `api.ts`, hardcoded root `href="/`/`src="/` attributes, `/api/` literals, or `ctm-base` lookups outside `base.ts`.
