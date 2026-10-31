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

The executable reads system documents directly from `include_str!` data. It does not write documentation files or accept filesystem copies as overrides. It prepares only the ctm-owned system and data parent directories. Workspace onboarding is an instruction recipe: the executing agent creates workspace memory and updates its existing instruction document. Scope selection is explicit through `--scope` or `CTM_SCOPE`; there is no per-workspace configuration file. A scope is a workspace name, `shared`, `all`, or a comma-separated union. With no selection the scope is shared memory.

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
- `cli`: commands, structured results, and text rendering.

## Derived state

Markdown files are read on each query. Document ownership comes from the `shared/` or `workspaces/<workspace>/` source path. Metadata is parsed using the YAML extension, retaining documents without metadata and reporting malformed metadata separately. Code examples are masked before wiki-link extraction.

Search indexes contain document paths and processed terms, not a persisted copy of the original documents. Search terms preserve occurrence counts. Both query and documents use the same normalization: Kiwi Korean content morphemes, lowercase English, complete technical identifiers, and identifier components. Source passages are read from the document snapshot. The native Kiwi version is pinned by `KIWI_VERSION`; the wrapper dependency is locked in Cargo.lock. `KIWI_LIBRARY_PATH` and `KIWI_MODEL_PATH` support a separately provisioned native installation.

Integration tests exercise setup output, scoped retrieval, YAML metadata, Markdown reference links, wikilinks, section reads, backlinks, mixed-language search, and source edits between queries. The initial integration run needs network access for dependency assets not present in the test ctm home.
