# Development

This repository builds the Rust `ctm` executable. Product help and bundled documents in `system/` describe commands and user tasks. Keep dependency, model, database, parsing, and build details in development documents.

## Build and checks

`scripts/build.sh` prepares the official DuckDB 2.0 static release library and invokes Cargo. `build.rs` links it into the executable. `scripts/install.sh` copies only the executable into the user prefix and prepares separately loaded search dependencies once.

```sh
sh scripts/build.sh
cargo fmt --check
sh scripts/build.sh clippy --release --all-targets -- -D warnings
sh scripts/build.sh test --release
python3 scripts/check-single-file.py
sh scripts/install.sh
```

For development against an official DuckDB 2.0 static release archive, extract `duckdb-static-libs-<platform>.tar.gz` from the DuckDB release and set `DUCKDB_LIB_DIR` to that directory. On Linux, `build.rs` links the provided archives as a group, including their extension dependencies.

```sh
DUCKDB_LIB_DIR=/absolute/path/to/duckdb-2.0.0 DUCKDB_STATIC=1 cargo test --release
DUCKDB_LIB_DIR=/absolute/path/to/duckdb-2.0.0 DUCKDB_STATIC=1 cargo clippy --release --all-targets -- -D warnings
```

The executable reads system documents directly from `include_str!` data. It does not write documentation files or accept filesystem copies as overrides. It creates the shared and workspace parent directories. Support files remain private under the installation home's system directory; they are neither user documents nor query candidates. The user-visible home reported by info is the memory root inside data. Workspace onboarding is an instruction recipe: the executing agent creates workspace memory and updates its existing instruction document. Scope selection is explicit through `--scope` or `CTM_SCOPE`; there is no per-workspace configuration file. A scope is a workspace name, `shared`, `all`, or a comma-separated union. With no selection the scope is shared memory.

## Distribution and runtime files

Distribute the executable alone. Do not package generated databases, indexes, user memory, or existing caches. DuckDB is statically linked, and the approved user documents are compiled into the executable. Kiwi's shared library and original model files, and DuckDB community extensions, remain separately loaded dependencies: the installer prepares them in the system area, and subsequent commands reuse them. A bare executable copied into an empty home can obtain missing dependencies on first use; that first provisioning requires network access. No dependency archive is embedded or unpacked on every command.

## Modules

- `config`: ctm home, workspace selection, and query scope.
- `system`: bundled documents, ctm storage locations, and setup output.
- `engine`: in-memory DuckDB connection and Markdown/YAML extension queries.
- `markdown`: source positions, heading boundaries, and code-region masking.
- `catalog`: source files, parsed document metadata, and extracted links.
- `resolve`: shared target-resolution rules for names, aliases, paths, and sections.
- `search`: Korean and technical-term analysis and DuckDB FTS/BM25 queries.
- `index`: complete DuckDB snapshots with document metadata, resolved relationships, and processed search terms.
- `query`: memory requests and retrieval logic, independent of command syntax and terminal I/O.
- `service`: snapshot lifetime, one shared analysis worker, background refresh, and the public Rust API.
- `cli`: command parsing, the foreground input loop, and text/JSON rendering.

## Derived state

The default invocation starts a single foreground session. The model is loaded once and the initial Markdown catalog, resolved relationship table, and FTS index are built once. Subsequent input lines query that state. No daemon, CLI client, socket, or child process is created. One-shot commands remain available; metadata-only commands (help, guide, setup, info) do not start the memory service. Document ownership comes from the `shared/` or `workspaces/<workspace>/` source path. Metadata is parsed using the YAML extension, retaining documents without metadata and reporting malformed metadata separately. Code examples are masked before wiki-link extraction.

A background thread scans source metadata every second, batches editor changes for 300 ms, and also rebuilds every 60 seconds. Explicit refresh waits for a completed rebuild. New snapshots are published only after all parsing and indexing succeeds; queries use the preceding snapshot during rebuilding or after a failed refresh. Only the latest completed pending snapshot is retained while input is idle. Changed content is analyzed again; unchanged documents reuse their processed terms and per-line terms. Deletions and renames are reflected in the next snapshot. Status reports the current generation and any refresh error.

A single analysis thread owns Kiwi and services both indexing and query tokenization through an in-process channel. The background builder submits work a document or line at a time, allowing query analysis to interleave without loading another model. DuckDB connections and immutable catalog data are transferred as complete snapshots. The database is in memory; restarting rebuilds all derived state from Markdown. The query service does not depend on Clap or terminal streams.

Search indexes contain document paths, ownership, and processed terms, not a persisted copy of the original documents. Search terms preserve occurrence counts. Both query and documents use the same normalization: Kiwi Korean content morphemes, lowercase English, complete technical identifiers, and identifier components. Source passages use the same document snapshot as the matching index. Per-line terms are retained to choose snippets without analyzing result documents on each command. BM25 statistics cover the catalog, and scope filtering is applied before result limits. The native Kiwi version is pinned by `KIWI_VERSION`; the wrapper dependency is locked in Cargo.lock. `KIWI_LIBRARY_PATH` and `KIWI_MODEL_PATH` support a separately provisioned native installation.

Integration tests exercise persistent stdin/stdout sessions, repeated requests without new generations or child processes, direct service requests, file-change refresh, forced refresh, periodic detection of edits with unchanged file metadata, preservation of the last good snapshot after a refresh failure, and recovery. They also retain setup output, scoped retrieval, YAML metadata, Markdown reference links, wikilinks, section reads, backlinks, and mixed-language search coverage. Private system documents and unknown root directories are excluded even from all-scope searches. The initial integration run needs network access for dependency assets not present in the test ctm home.
