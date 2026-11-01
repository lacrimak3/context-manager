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
python3 scripts/check-behavior.py
python3 scripts/check-single-file.py
GOBIN="$HOME/.local/bin" go install -trimpath ./cmd/ctm
```

`go install` defaults to Go's configured binary directory; `GOBIN` selects an existing PATH directory explicitly. Building and installing do not start the program or register a service. Kiwi is an ordinary separately installed shared library; a target machine must have it installed in the configured runtime search path. A copied executable needs no source checkout, adjacent documentation, or frontend process. Python is used only by optional verification tools, never to build or prepare runtime dependencies.

## Assets and runtime files

`internal/ctm/assets.go` embeds its adjacent `system/*.md` and `web/*` using `go:embed`. Guide/setup/link documents are read directly from embedded bytes; filesystem copies do not override them. The setup text remains an instruction recipe for the executing agent, who creates workspace memory and integrates guidance into an existing agent instruction document.

The installation's private system directory holds connection discovery, the lifetime lock, DuckDB extensions, and Kiwi models. The first explicit `ctm web` startup downloads missing models using Go and installs required DuckDB Markdown/YAML/FTS extensions through DuckDB; later startups reuse those files. `KIWI_MODEL_PATH` can select an existing model directory. Kiwi library selection follows standard native linker/loader configuration. Libraries, model archives, extension archives, databases, indexes, and user memory are not embedded as assets.

The user-visible home is the selected memory root, with `shared/` and `workspaces/` beneath it. `info.home` reports that root. System files and unknown top-level directories are excluded even from all-scope queries. Scope selection uses `--scope` or `CTM_SCOPE`, with shared memory as the default. No per-workspace configuration file is created.

## Modules

The executable entry point is in `cmd/ctm`, argument parsing and terminal output are in `internal/cli`, and the application core is in `internal/ctm`. Core files keep memory operations independent of command parsing and terminal I/O:

- `config`, `assets`: storage locations, scopes, embedded documents, and setup output.
- `engine`: one dedicated in-memory DuckDB connection per snapshot and extension-backed parsing/rendering.
- `markdown`, `catalog`, `resolve`: source positions, heading boundaries, code masking, metadata, extracted links, and shared name/path/section resolution.
- `search`: one reusable Kiwi model, mixed-language normalization, token occurrence counts, FTS/BM25 queries, and cached per-line terms for snippets.
- `query`, `view`: complete derived snapshots, resolved relationships, retrieval, and HTML built from the same document snapshot.
- `service`: model and snapshot lifetime, background refresh, status, and explicit refresh.
- `files`: confined Markdown listing/creation/writes, optimistic version checks, atomic saves, and attachment reads.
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

Go tests cover scopes, resolution, metadata diagnostics, code masking, duplicate headings, mixed-language and conjunctive search, snippets, links/backlinks, view generation, automatic/explicit/periodic refresh, failed-build recovery, file path confinement, symlinks, conflicts, web writes, and common command requests. CLI tests check command-specific flags, usage failures, embedded guides, and identical CLI/web help.

`scripts/check-behavior.py` starts an isolated server and invokes independent CLI processes to verify shared PID/generation, custom memory home, missing-server errors without autostart, scope selection, queries, refresh, diagnostics, and HTTP/help parity. Its optional `--reference /path/to/ctm` compares complete results, HTML, token sequences, and BM25 scores against another executable. Tests use fixture memory, never the user's memory documents. Native dependency assets may require network access on the first test run.

`scripts/check-single-file.py` verifies that a relocated executable uses normally installed native dependencies and embedded documents from an otherwise empty home. It checks for unresolved native dependencies rather than requiring static linking.

For browser checks, create an isolated fixture with `shared/팀 규칙.md` (alias `팀 규칙`, heading `검토`) and `workspaces/context-manager/개요.md` containing `[[팀 규칙#검토|검토 기준]]`, a Markdown link to that document, and `websearchsentinel`. Start the binary with that fixture's memory and a separate `CTM_HOME`, then run:

```sh
NODE_PATH="$HOME/.local/lib/node_modules" \
CTM_WEB_URL=http://127.0.0.1:17420 \
CTM_WEB_FIXTURE="$PWD/.test-home/web-check" \
node scripts/check-web.cjs
```

Set `NODE_PATH` to the existing global installation's `node_modules` directory; the example uses the user's `~/.local` prefix. The browser check exercises navigation, links, search, explicit save/cancel, document creation, every public help page, themes, mobile layout, and absence of page errors. Set `CTM_CHROMIUM` to select an existing Chromium executable when needed.
