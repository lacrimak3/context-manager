# Development

This repository builds the Go `ctm` executable. Keep dependency, parsing, model, database, and build information in development documents. Product help and the embedded documents in `internal/ctm/system/` explain user tasks.

## Build, check, and install

Go 1.27 and a C/C++ toolchain are required. `kiwigo` uses its normal CGO binding to an installed Kiwi shared library and headers. Install Kiwi v0.24.0 using [upstream's native build/install instructions](https://github.com/bab2min/Kiwi) with its matching headers. ctm does not download or install native libraries. Standard installations use normal compiler and loader paths; installations in another prefix use `CGO_CFLAGS`, `CGO_LDFLAGS`, and the usual loader paths.

DuckDB uses the official `github.com/duckdb/duckdb-go/v2` driver and its default prebuilt libraries. DuckDB 2.0.0 corresponds to driver v2.20000.0. Dependencies and checksums are pinned in `go.mod` and `go.sum`. No custom static extension loader or DuckDB archive assembly is needed. Arrow support is unused.

Use the standard Go toolchain directly; there is no separate build or installation program. With Kiwi installed in a standard compiler/loader path:

```sh
go build -o ctm ./cmd/ctm
./ctm --help
go install ./cmd/ctm
```

For a Kiwi installation in `~/.local`, set its normal CGO paths in the current shell first:

```sh
export CGO_ENABLED=1
export CGO_CFLAGS="-I$HOME/.local/include"
export CGO_LDFLAGS="-L$HOME/.local/lib -Wl,-rpath,$HOME/.local/lib"

go build -trimpath -o ctm ./cmd/ctm
gofmt -l cmd internal
go vet ./...
go test -race ./...
GOBIN="$HOME/.local/bin" go install -trimpath ./cmd/ctm
```

`go install` defaults to Go's configured binary directory; `GOBIN` selects an existing PATH directory explicitly. Building and installing do not start the program or register a service. Kiwi is an ordinary separately installed shared library; a target machine must have it installed in the configured runtime search path. A copied executable needs no source checkout, adjacent documentation, or frontend process.

## Assets and runtime files

`internal/ctm/assets.go` embeds its adjacent `system/*.md` and `web/*` using `go:embed`. Guide/setup/link documents are read directly from embedded bytes; filesystem copies do not override them. The setup text remains an instruction recipe for the executing agent, who may use `ctm create` to scaffold workspace memory and then maintains its context and integrates guidance into an existing agent instruction document.

The installation's private system directory holds connection discovery, the lifetime lock, DuckDB extensions, and Kiwi models. The first explicit `ctm web` startup downloads missing models using Go and installs required DuckDB Markdown/YAML/FTS extensions through DuckDB; later startups reuse those files. `KIWI_MODEL_PATH` can select an existing model directory. Kiwi library selection follows standard native linker/loader configuration. Libraries, model archives, extension archives, databases, indexes, and user memory are not embedded as assets.

The user-visible home is the selected memory root, with `shared/` and `workspaces/` beneath it. `info.home` reports that root. System files and unknown top-level directories are excluded even from all-scope queries. Scope selection uses `--scope` or `CTM_SCOPE`, with shared memory as the default.

## Modules

The executable entry point is in `cmd/ctm`, argument parsing and terminal output are in `internal/cli`, and the application core is in `internal/ctm`. Core files keep memory operations independent of command parsing and terminal I/O:

- `config`, `assets`: storage locations, scopes, embedded documents, and setup output.
- `engine`: one dedicated in-memory DuckDB connection per snapshot and extension-backed parsing/rendering.
- `markdown`, `catalog`, `resolve`: source positions, heading boundaries, code masking, metadata, extracted links, and shared name/path/section resolution.
- `index`: DuckDB tables for document source and properties, aliases, headings, rendered HTML, links, diagnostics, and search data.
- `search`: one reusable Kiwi model, mixed-language normalization, FTS/BM25, and indexed line terms for snippets.
- `query`, `view`: snapshot construction, rendering during indexing, and retrieval from the published database.
- `tasks`, `task_input`: task metadata validation, workspace task lists, next-task selection, creation, and structured partial updates. CLI and viewer use the same operations. Task Markdown is the source of truth. Updates read the selected file under the confined file lock and reuse indexed headings when they match that source. Refresh runs after the write lock is released.
- `service`: model and snapshot lifetime, background refresh, status, and explicit refresh.
- `files`: confined Markdown listing/creation/writes, optimistic version checks, atomic saves, and attachment reads.
- `operations`: directory creation and confined file/folder deletion, with targeted before/after document history.
- `history`: private Git repositories, periodic Markdown snapshots, file history, historical source, diffs, and deleted-document browsing.
- `connection`: the common request format, HTTP client, private discovery record, and process lifetime lock.
- `web`: `net/http` adaptation and embedded web assets using the common memory operations.
- `internal/cli`: Cobra argv definitions and text/JSON rendering. Web help is generated from these same definitions.
- `cmd/ctm`: executable entry point and signal handling.

## Lifetime and derived state

Only `ctm web` starts the application. Home, host, and port are startup-only options. The same process owns HTTP, the model, and the memory snapshot; ordinary CLI processes send typed requests to it and exit. They never start a server or rebuild an index. Missing a subcommand is a usage error. Help and embedded guides work without a running server.

A lifetime file lock prevents duplicate instances. A private connection record carries the chosen endpoint, PID, and instance identifier. Clients include the identifier so stale connection records cannot address another instance at a reused port. The lock is released by the OS on process exit, and manual startup replaces stale metadata. The existing tagged JSON command format is retained.

A goroutine scans file metadata every second, debounces changes for 300 ms, and rebuilds every 60 seconds even if metadata is unchanged. Explicit refresh waits for a completed rebuild. A builder uses its own DuckDB connection while queries retain the preceding snapshot. A successful build publishes the complete snapshot under a lock and closes the old connection after active readers finish. Failed builds retain the last good snapshot and record the error. Only the current snapshot is retained between builds.

The model is loaded once. Analysis calls are serialized by a mutex. During a rebuild, documents with the same path and source reuse the previous database's document and line terms. The Go parsing catalog is temporary, and the published snapshot serves document, link, diagnostic, task, and search reads from DuckDB. The in-memory database can be rebuilt from Markdown. Queries and documents use identical normalization for NFKC, lowercase technical identifiers and components, and Korean content morphemes. Scope and folder filtering happen before result limits. Search ties are ordered by path.

When adding a feature that works with documents, first check whether it can use or derive what it needs from the parsed data already stored in DuckDB. Parse the relevant source only when the feature needs information the snapshot does not provide.

Frontmatter is parsed by DuckDB's Markdown/YAML extensions directly into `documents.attributes`, a `VARIANT` column. The YAML extension's JSON conversion and correction for lost timestamp offsets stay inside SQL; conversion to `VARIANT` uses DuckDB's built-in cast. Index construction projects document properties into Go; task queries project their required fields from the stored variant. Full metadata is serialized from DuckDB as JSON only for document responses, without decoding it into a Go property map. An externally edited task uses the same SQL parsing expression to validate its latest identity before saving, without replacing the published attributes.

The ls command lists all documents in path order and has no attribute filter. Search accepts text, an attribute condition, or both. A condition-only search skips tokenization and FTS, orders results by path, applies the same result limit, omits the score, and uses the document beginning for optional content. A single `--filter` expression joins conditions with either `&` (AND) or `|` (OR); mixing operators in one expression is rejected. The parser splits on unquoted operators outside JSON values. The complete predicate is parenthesized so an OR branch cannot bypass scope or folder selection. Scalars and objects use native `VARIANT` equality, including its distinction between integer and floating-point values. Stored arrays use `variant_contains` so requested elements may appear in any order with extra stored elements allowed. Array filters require a JSON array needle; `[null]` tests null membership. Literal keys and object paths with RFC 6901 escaping are compiled into escaped constant field accesses; expected values are bound parameters cast from JSON to `VARIANT`. Array index traversal is unsupported. A separate presence check distinguishes an explicit null from an absent field. Search evaluates these predicates with scope and folder selection before ranking and limiting results. The common command API carries filters only for Search; Ls uses a plain tagged string request.

## Verification

Git must be installed on PATH at runtime. A private repository under the system directory is selected by the SHA-256 of the canonical memory home. Documents remain the work tree without a .git entry. CTM stages eligible regular Markdown files with `git add` in the private repository. Git evaluates ignore rules for both new and previously recorded paths. The viewer edits `.gitignore` in the memory root or selected workspace. Exclusion preserves the last recorded version and applies only to history. Work-tree attributes apply to staged content. The repository uses CTM’s author identity and isolated Git configuration. A separate worker records at startup and every five minutes, independently of parsing and indexing. Unchanged trees produce no commit. Failed scans leave the previous commit intact and report history status; later ticks retry. Source files are never changed by history operations. There is no retention policy or remote synchronization.

CLI history commands use the same HistoryRequest operations as the viewer. History is addressed by canonical memory-relative paths, including paths absent from the current catalog. Version IDs are validated commit IDs reachable from the history branch. History follows exact paths; moving a document records deletion and addition at their respective paths. Historical content is shown as source text, and diffs are rendered as text without executing document HTML.

File restore serializes with history recording and in-app writes. It stages the current file before replacing it, then stages the restored file. The checkpoints cover only the selected path. A document excluded from recording must be included before restoration. An explicit restore applies the selected version even when the file was changed or recreated after preview. The latest contents are recorded first. CTM then atomically writes the selected version to the target path. Versions without a document or valid UTF-8 source cannot be restored. A failure to preserve the current version aborts the write. A failure to record or refresh after a successful write is returned as an explicit warning, since the source file has already been restored.

Before UI work, read the Toss research with `ctm read --scope context-manager "workspaces/context-manager/research/toss-ui-principles.md"` and current workspace decisions with `ctm read --scope context-manager "UI 구성 기준"`. Apply their CTM review checklist. Investigation, design, decision, and work records are maintained in CTM workspace memory; this repository keeps the README-linked usage and development guides. History uses an overview of selectable records, a separate selected-record detail, one source/diff view control, progressively disclosed comparison settings, and a single restore action with a confirmation dialog.

The viewer's folder and document headers anchor an overflow menu in a stable position. The memory-root overview disables its menu; `shared` and `workspaces` themselves cannot be deleted. Directory creation and deletion enforce these root protections in the core as well as the viewer. `workspaces` accepts workspace directory creation; document creation starts inside a workspace or shared memory. Recursive folder deletion removes all contained items, including attachments, without following nested symlinks. Before removal, the selected subtree's eligible Markdown is recorded independently of other pending edits; after removal, deletion is recorded immediately. Empty folders and attachments are not part of document history.

Run `scripts/check-operations.cjs` with the same isolated fixture environment and marker as the history browser check. It verifies menu position and keyboard behavior, protected roots, creation, deletion/cancel, immediate history, nested folder deletion, and narrow layouts.

Go tests cover scopes, resolution, metadata diagnostics, code masking, duplicate headings, mixed-language and conjunctive search, snippets, links/backlinks, view generation, automatic/explicit/periodic refresh, failed-build recovery, file path confinement, symlinks, conflicts, web writes, and common command requests. Structured task tests cover partial checkpoint preservation, explicit execution delegation, state transitions, rejection without mutations, ambiguous sections and IDs, and workspace confinement. CLI process tests cover shared task selection and checkpoint persistence across restart.

`cmd/ctm/main_test.go` builds and copies the actual executable into an isolated directory, reads its embedded guides from an empty home, and starts a separate server process. Independent CLI processes verify the shared PID/generation, explicit IPv4 bind, custom memory home, missing-server errors without autostart, scope selection, queries, refresh, and HTTP/help parity. Run these tests with `go test ./cmd/ctm` or as part of `go test ./...`. Tests use fixture memory, never the user's memory documents. Native dependency assets may require network access on the first test run.

For browser checks, create an isolated fixture with `shared/팀 규칙.md` (alias `팀 규칙`, heading `검토`) and `workspaces/context-manager/개요.md` containing `[[팀 규칙#검토|검토 기준]]`, a Markdown link to that document, and `websearchsentinel`. Start the binary with that fixture's memory and a separate `CTM_HOME`, then run:

```sh
NODE_PATH="$HOME/.local/lib/node_modules" \
CTM_WEB_URL=http://127.0.0.1:17420 \
CTM_WEB_FIXTURE="$PWD/.test-home/web-check" \
node scripts/check-web.cjs
```

Set `NODE_PATH` to the existing global installation's `node_modules` directory; the example uses the user's `~/.local` prefix. The browser check exercises navigation, links, search, explicit save/cancel, document creation, every public help page, themes, mobile layout, and absence of page errors. Set `CTM_CHROMIUM` to select an existing Chromium executable when needed.

`scripts/check-history.cjs` uses the same isolated server and requires a `fixture-marker` file containing `ctm-history-browser-fixture\n` in `CTM_WEB_FIXTURE`. Seed `shared/복원 테스트.md`, `shared/other.md`, and `workspaces/gone/삭제 테스트.md`; start and stop the fixture server to record them. Change the restore test document and remove the entire `gone` folder before starting the server again. Run the history script with the same `NODE_PATH`, `CTM_WEB_URL`, and `CTM_WEB_FIXTURE` values. It verifies overview/detail hierarchy, keyboard and radio controls, confirmation cancel/Escape/focus, applying an explicit restore after an external edit, preserving the latest bytes, duplicate submission prevention, file isolation, deleted-file recreation, narrow layouts, larger dialog text, and dark mode. It edits only these fixture files.

`scripts/check-tasks.cjs` uses an isolated fixture marked `ctm-task-browser-fixture\n`. Under `workspaces/context-manager/tasks/`, seed `resume.md` with id `resume`, title `중단한 작업`, status `doing`, priority `low`, execution `auto`, and body text `여기서부터 다시 시작`. Add one manual `todo` and one automatic task each in `blocked`, `review`, and `done`; include a workspace `context.md` and the shared folder. Run with `CTM_WEB_URL`, `CTM_WEB_FIXTURE`, and `NODE_PATH` set to the isolated server and fixture. The check covers task selection, creation, raw editing, board/file navigation, validation, keyboard access, 320px and 390px layouts, and dark mode. CLI process tests also verify shared task responses, scope restrictions, manual defaults, and resumption after server restart.
