# Development instructions

This workspace develops the Go `ctm` CLI. Use `workspace` for the unit of working context and follow [GLOSSARY.md](GLOSSARY.md).

## User-facing documentation

The README and docs/usage.md are external user-facing documentation, available without starting ctm. Keep the README-linked docs/development.md in the repository as the build and development guide. Investigation, design, decision, and work records belong in CTM workspace memory. Runtime help and bundled guide/setup/link documents are also user-facing documentation; apply the following user-facing rules to those surfaces.

Help output, bundled usage guides, setup instructions, generated agent instructions, examples, and other documentation shown to users must describe only the current version's behavior and usage.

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

- 워크스페이스 ID: `context-manager`
- 워크스페이스 기억: `~/.ctm/data/workspaces/context-manager`
- 공용 기억: `~/.ctm/data/shared`

작업을 시작할 때 `ctm read --scope context-manager "workspaces/context-manager/context.md"`로 기억의 진입 문서를 읽는다. 이전 결정, 설계 근거, 해결 방법이나 이어갈 작업이 필요하면 `ctm search --scope context-manager,shared "검색어" --content`로 관련 기억을 확인한다. 문서 관계는 `ctm links`와 `ctm backlinks`로 탐색한다.

`context.md`가 없으면 `ctm create context-manager`로 생성한다. 자동 생성된 시작 안내와 구분선은 삭제하거나 바꾸지 않는다. 워크스페이스 맥락과 중요한 기억의 링크는 구분선 아래에 추가하고, 상세 기록은 별도 문서에 둔다.

시작할 때 `ctm task next --scope context-manager --json`으로 이어갈 작업을 확인한다. 현재 사용자의 지시를 우선하고, 완료한 뒤 위임된 다음 작업을 확인한다. 독립적으로 이어갈 일은 `ctm task add --scope context-manager "작업 제목"`으로 기록하고, 반환된 문서에 목표·완료 조건·관련 기억·진행과 다음 행동을 작성한다. 사용자가 자동 수행을 위임한 작업만 `execution: auto`로 둔다.

작업의 상태는 `todo`, `doing`, `blocked`, `review`, `done`으로 기록한다. 중단 전에는 다음 행동을, 완료 후에는 결과와 검증 근거를 남긴다. 파일을 직접 수정한 뒤 다음 작업을 조회하기 전에는 `ctm refresh`를 실행한다. 작업이 없거나 확인이 필요하면 임의로 일을 만들어 계속하지 않는다.

조사·설계·결정·작업 기록은 워크스페이스 기억의 Markdown에 작성하고 관련 문서와 링크로 연결한다. 기존 기억을 먼저 확인해 같은 주제는 해당 문서를 갱신한다. 여러 워크스페이스에서 재사용하는 지식은 공용 기억에 둔다. 저장소에 `docs/research`나 `docs/design`을 다시 만들지 않는다. README, README에서 연결한 사용법·개발 안내와 배포되는 도움말은 저장소에서 유지한다.

필요한 명령은 `ctm guide`, 문서 연결 문법은 `ctm guide links`로 확인한다. CTM을 조회할 수 없으면 위 기억 경로의 Markdown을 직접 읽고 편집한다.
