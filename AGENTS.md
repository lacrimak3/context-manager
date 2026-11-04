# Development instructions

This workspace develops the Go `ctm` CLI. Use `workspace` for the unit of working context and follow [GLOSSARY.md](GLOSSARY.md).

## User-facing documentation

The README and docs/usage.md are external user-facing documentation, available without starting ctm. Keep the README-linked docs/development.md in the repository as the build and development guide. Investigation, design, decision, and work records belong in CTM workspace memory. Runtime help and bundled guide/setup/link documents are also user-facing documentation; apply the following user-facing rules to those surfaces.

Help output, bundled usage guides, setup instructions, generated agent instructions, examples, and other documentation shown to users must describe only the current version's behavior and usage.

Keep agent entry templates concise and self-contained for an agent with no conversation history. State the purpose, memory locations, startup reading, retrieval/recording triggers, delegated task lookup, and Context preservation. Required actions must name the minimal runnable command, including `ctm task next --scope <WORKSPACE_ID>` for task lookup; avoid vague directions such as "check tasks". Do not expand the template with detailed usage, command catalogs, options, examples, or field schemas; keep those in `-h` or external documentation.

Keep `ctm guide` short and limited to when to read and record memory, how to resume delegated work, and what to preserve. Put command syntax, flags, examples, and task field values in the relevant `-h` output; detailed walkthroughs belong in the README-linked external usage document. Apply this separation whenever adding a feature; do not lengthen the guide or agent template with its usage instructions.

Completion records must name the scope actually finished. Keep outstanding implementation work as separate tasks, distinguish it from optional extensions, and never describe a completed stage as the entire effort being finished.

Explain directly what the commands do and how to use them. Keep comparisons with previous versions, migration narratives, implementation history, and phrases such as “the new implementation” out of user-facing documentation. Development notes in CTM workspace memory may record design history when useful.

User-facing documents explain user tasks, command usage, and observable results. Keep development details such as runtimes, database engines, extensions, tokenizers, models, indexing algorithms, build architecture, and internal rebuilding out of help, bundled guides, and generated agent usage instructions. Put development information in repository development documents. Expose a technical detail to users only when they must act on it to complete their task.

Do not expose the internal system directory in user guides, help, setup instructions, or normal command output. Users edit memory documents only; provide system documents through commands.

Keep support files in the private system directory under the ctm installation home, not in the OS cache. The user's home is the memory root selected once at web startup: info.home must point there, with shared and workspaces beneath it. Do not expose the outer installation home or data/system container entries. An all-scope query must never include system files.

Setup instructions address the executing agent directly. Follow the existing instruction document's sections and style when adding memory guidance; use its related section rather than generated HTML marker blocks. Refer to the setup-matt-pocock-skills workflow for exploration and integration into existing agent instructions.

For ctm setup, prefer an existing AGENTS.md, then an existing CLAUDE.md. If neither exists, ask the user which file to create before writing it.

Bundled usage guides assume ctm is installed and ready to run. Keep installation, startup, and detailed feature walkthroughs in external documentation rather than embedded `ctm guide`. Start workspace onboarding with `ctm setup`. Prepare ctm-owned support files automatically; do not add a separate `ctm install` command or require users to manage implementation dependencies during ordinary use.

## UI design

Before creating or changing web layouts, navigation, controls, or UI copy, run `ctm read --scope context-manager "workspaces/context-manager/research/toss-ui-principles.md"` and `ctm read --scope context-manager "UI 구성 기준"`. Apply the CTM review checklist and current workspace decisions, distinguish official source guidance from CTM-specific decisions, and verify the affected states in a browser before finishing.

## Implementation

- Implement the CLI in Go and use DuckDB 2.0 or later.
- Ship one ctm executable with embedded system documents and web assets. Use libraries' normal installation and linking methods; native libraries and models may remain separate files. Keep generated databases, indexes, user memory, and caches outside the executable. Prepare ctm-owned support files automatically. Keep the approved setup wording unchanged when changing packaging.
- Keep Markdown files and explicit settings as the source of truth. Derived query information must be rebuildable.
- Start the program only with the explicit ctm web command. Declare home, host, and port on web only. Keep the model, index, and web server in that process; ordinary argv commands reuse it through the shared API. Missing a subcommand is a usage error. Help is explicit, and there is no stdin command loop. Installation copies the executable without registering or starting a service. Keep parsing, transport, and memory operations separate.
- The CLI queries and interprets memory, scaffolds a workspace with `ctm create`, and restores explicitly selected document versions. Agents follow `ctm setup` to populate memory documents and edit agent entry instructions.
- Keep ctm system documents, shared memory, and workspace memory distinct.
- Record workspace selection in agent instructions and command arguments. Do not add per-workspace configuration files. If an application configuration file becomes necessary, use JSON or YAML.
- Run formatting, linting, and meaningful behavior tests for implementation changes.

## CTM 사용법

CTM은 세션 간 기억과 할 일을 저장·조회하는 도구다.
- 워크스페이스: `context-manager` · 기억: `~/.ctm/data/workspaces/context-manager`
- 공용 기억: `~/.ctm/data/shared` — 여러 워크스페이스에서 재사용할 내용
- 시작할 때 `ctm guide`와 `ctm read --scope context-manager context.md`를 읽는다.
- 이전 작업·결정·해결 방법이 필요하면 기존 기억을 먼저 조회한다.
- 재사용할 발견과 결정은 해당 기억 폴더의 Markdown에 기록하고 관련 문서를 연결한다.
- 시작·완료 시 `ctm task next --scope context-manager`로 이어갈 작업을 확인한다. 현재 사용자 지시를 우선하고 위임된 일만 이어간다. 중단 전에는 진행과 다음 행동을 남긴다.
- `context.md`의 `# Context` 기본 안내와 구분선은 보존한다. 추가 맥락은 구분선 아래, 상세 기록은 별도 문서에 둔다.
명령 사용법은 `ctm -h`와 `ctm <명령어> -h`로 확인한다.
