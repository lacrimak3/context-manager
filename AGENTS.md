# Development instructions

This workspace develops the Rust `ctm` CLI. Use `workspace` for the unit of working context and follow [GLOSSARY.md](GLOSSARY.md).

## User-facing documentation

The README and docs directory are development documentation. Runtime help and bundled guide/setup/link documents are user-facing documentation; apply the following user-facing rules to those surfaces.

Help output, bundled usage guides, setup instructions, generated agent instructions, examples, and other documentation shown to users must describe only the current version's behavior and usage.

Explain directly what the commands do and how to use them. Keep comparisons with previous versions, migration narratives, implementation history, and phrases such as “the new implementation” out of user-facing documentation. Development notes in this repository may record design history when useful.

User-facing documents explain user tasks, command usage, and observable results. Keep development details such as runtimes, database engines, extensions, tokenizers, models, indexing algorithms, build architecture, and internal rebuilding out of help, bundled guides, and generated agent usage instructions. Put development information in repository development documents. Expose a technical detail to users only when they must act on it to complete their task.

Do not expose the internal system directory in user guides, help, setup instructions, or normal command output. Users edit memory documents only; provide system documents through commands.

Keep support files in the private system directory under the ctm installation home, not in the OS cache. The user's home is the memory root selected once at web startup: info.home must point there, with shared and workspaces beneath it. Do not expose the outer installation home or data/system container entries. An all-scope query must never include system files.

Setup instructions address the executing agent directly. Follow the existing instruction document's sections and style when adding memory guidance; use its related section rather than generated HTML marker blocks. Refer to the setup-matt-pocock-skills workflow for exploration and integration into existing agent instructions.

For ctm setup, prefer an existing AGENTS.md, then an existing CLAUDE.md. If neither exists, ask the user which file to create before writing it.

Usage guides assume ctm is installed and ready to run. Start workspace onboarding with `ctm setup`. Prepare ctm-owned support files automatically; do not add a separate `ctm install` command or require users to manage implementation dependencies during ordinary use.

## Implementation

- Implement the CLI in Rust and use DuckDB 2.0 or later.
- Ship one executable with embedded system documents and statically linked DuckDB. Keep generated databases, indexes, user memory, and caches outside the executable. Separately loaded libraries, extensions, and model files require an explicit packaging decision; retain their automatic provisioning unless requested otherwise. Keep the approved setup wording unchanged when changing packaging.
- Keep Markdown files and explicit settings as the source of truth. Derived query information must be rebuildable.
- Start the program only with the explicit ctm web command. Declare home, host, and port on web only. Keep the model, index, and web server in that process; ordinary argv commands reuse it through the shared API. Missing a subcommand is a usage error. Help is explicit, and there is no stdin command loop. Installation copies the executable without registering or starting a service. Keep parsing, transport, and memory operations separate.
- The CLI queries and interprets memory. Agents perform workspace memory creation and editing by following `ctm setup` instructions.
- Keep ctm system documents, shared memory, and workspace memory distinct.
- Record workspace selection in agent instructions and command arguments. Do not add per-workspace configuration files. If an application configuration file becomes necessary, use JSON or YAML.
- Run formatting, linting, and meaningful behavior tests for implementation changes.
