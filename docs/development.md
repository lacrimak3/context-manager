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

The user-visible home is the selected memory root, with `shared/` and `workspaces/` beneath it. `info.home` reports that root. System files and unknown top-level directories are excluded even from all-scope queries. Scope selection uses `--scope` or `CTM_SCOPE`, with shared memory as the default. No per-workspace configuration file is created.

## Modules

The executable entry point is in `cmd/ctm`, argument parsing and terminal output are in `internal/cli`, and the application core is in `internal/ctm`. Core files keep memory operations independent of command parsing and terminal I/O:

- `config`, `assets`: storage locations, scopes, embedded documents, and setup output.
- `engine`: one dedicated in-memory DuckDB connection per snapshot and extension-backed parsing/rendering.
- `markdown`, `catalog`, `resolve`: source positions, heading boundaries, code masking, metadata, extracted links, and shared name/path/section resolution.
- `search`: one reusable Kiwi model, mixed-language normalization, token occurrence counts, FTS/BM25 queries, and cached per-line terms for snippets.
- `query`, `view`: complete derived snapshots, resolved relationships, retrieval, and HTML built from the same document snapshot.
- `tasks`: task metadata validation, workspace task lists, context-preserving reads, next-task selection, and task document creation. CLI and viewer use the same operations; task documents remain the source of truth.
- `handoffs`: eight-item structured capture, Markdown record creation/update/closure, and source-preserving `context.md` links. Document selection uses the shared `Resolve` query. Metadata, headings, links, and source positions come from the catalog: unchanged source reuses cached analysis; changed source uses the common analysis path. Mutations use the shared command server and confined file lock. Record and index writes are serialized, not a filesystem transaction; failures after persistence identify the saved document and failed step. JSON is transport only, while Markdown is the source of truth.
- `service`: model and snapshot lifetime, background refresh, status, and explicit refresh.
- `files`: confined Markdown listing/creation/writes, optimistic version checks, atomic saves, and attachment reads.
- `operations`: directory creation and confined file/folder deletion, with targeted before/after document history.
- `history`: private Git repositories, periodic raw-document snapshots, file history, historical source, diffs, and deleted-document browsing.
- `connection`: the common request format, HTTP client, private discovery record, and process lifetime lock.
- `web`: `net/http` adaptation and embedded web assets using the common memory operations.
- `internal/cli`: Cobra argv definitions and text/JSON rendering. Web help is generated from these same definitions.
- `cmd/ctm`: executable entry point and signal handling.

## Lifetime and derived state

Only `ctm web` starts the application. Home, host, and port are startup-only options. The same process owns HTTP, the model, and the memory snapshot; ordinary CLI processes send typed requests to it and exit. They never start a server or rebuild an index. Missing a subcommand is a usage error. Help and embedded guides work without a running server.

A lifetime file lock prevents duplicate instances. A private connection record carries the chosen endpoint, PID, and instance identifier. Clients include the identifier so stale connection records cannot address another instance at a reused port. The lock is released by the OS on process exit, and manual startup replaces stale metadata. The existing tagged JSON command format is retained.

A goroutine scans file metadata every second, debounces changes for 300 ms, and rebuilds every 60 seconds even if metadata is unchanged. Explicit refresh waits for a completed rebuild. A builder uses its own DuckDB connection while queries retain the preceding snapshot. A successful build publishes the complete snapshot under a lock and closes the old connection after active readers finish. Failed builds retain the last good snapshot and record the error. Only the current snapshot is retained between builds.

The model is loaded once. Analysis calls are serialized by a mutex; indexing submits document and line work separately so queries can interleave. Unchanged source documents reuse processed terms and per-line terms. The in-memory database and all derived information are rebuilt from Markdown after restart. Queries and documents use identical normalization: NFKC, lowercase technical identifiers and components, and Korean content morphemes. Scope and folder filtering happen before result limits. Search ties are ordered by path. Read text, HTML, relationships, and snippets come from the same source snapshot.

## Verification

Git must be installed on PATH at runtime. A private repository under the system directory is selected by the SHA-256 of the canonical memory home. Documents remain the work tree without a .git entry. Git plumbing records only admitted Markdown files as exact source bytes, bypassing attributes, filters, hooks, user identity, and global Git configuration. A separate worker records at startup and every five minutes, independently of parsing and indexing. Unchanged trees produce no commit. Failed scans leave the previous commit intact and report history status; later ticks retry. Source files are never changed by history operations. There is no retention policy or remote synchronization.

CLI history commands use the same HistoryRequest operations as the viewer. History is addressed by canonical memory-relative paths, including paths absent from the current catalog. Version IDs are validated commit IDs reachable from the history branch. History follows exact paths; moving a document records deletion and addition at their respective paths. Historical content is shown as source text, and diffs are rendered as text without executing document HTML.

File restore serializes with history recording and in-app writes. It records the current bytes for that path before replacing the file, then records the restored content, leaving other files and their pending edits untouched. An explicit restore applies the selected version even when the file was changed or recreated after preview. The latest contents read at restore time are preserved first; the selected bytes are then atomically replaced at the target path. Versions without a document or valid UTF-8 source cannot be restored. A failure to preserve the current version aborts the write. A failure to record or refresh after a successful write is returned as an explicit warning, since the source file has already been restored.

Before UI work, read the Toss research with `ctm read --scope context-manager "workspaces/context-manager/research/toss-ui-principles.md"` and current workspace decisions with `ctm read --scope context-manager "UI 구성 기준"`. Apply their CTM review checklist. Investigation, design, decision, and work records are maintained in CTM workspace memory; this repository keeps the README-linked usage and development guides. History uses an overview of selectable records, a separate selected-record detail, one source/diff view control, progressively disclosed comparison settings, and a single restore action with a confirmation dialog.

The viewer's folder and document headers anchor an overflow menu in a stable position. The memory-root overview disables its menu; `shared` and `workspaces` themselves cannot be deleted. Directory creation and deletion enforce these root protections in the core as well as the viewer. `workspaces` accepts workspace directory creation; document creation starts inside a workspace or shared memory. Recursive folder deletion removes all contained items, including attachments, without following nested symlinks. Before removal, the selected subtree's current Markdown is recorded independently of other pending edits; after removal, deletion is recorded immediately. Empty folders and attachments are not part of document history.

Run `scripts/check-operations.cjs` with the same isolated fixture environment and marker as the history browser check. It verifies menu position and keyboard behavior, protected roots, creation, deletion/cancel, immediate history, nested folder deletion, and narrow layouts.

Go tests cover scopes, resolution, metadata diagnostics, code masking, duplicate headings, mixed-language and conjunctive search, snippets, links/backlinks, view generation, automatic/explicit/periodic refresh, failed-build recovery, file path confinement, symlinks, conflicts, web writes, and common command requests. Handoff tests exercise strict eight-item input rejection without mutations, multiple records, document-selection parity with the shared resolver, selective updates/closure, concurrent index preservation, and explicit errors after persistence. CLI process tests cover offline help without private state, scope precedence, discovery, lifecycle isolation from tasks, and persistence across restart.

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
