# Development instructions

This workspace develops the Go `ctm` CLI. Use `workspace` for the unit of working context and follow [GLOSSARY.md](GLOSSARY.md).

## User-facing documentation

사용자용 문서는 CTM 안에서 보는 명령 도움말(`-h`), `ctm setup` 출력, `ctm guide` 안내, 웹 도움말과 그 안의 템플릿·예시다.

- 사용자용 문서는 현재 사용자가 해야 할 행동과 결과만 설명한다. 불필요한 배경, 구현 상세, 변경 이력, 반복 설명을 넣지 않는다. 내부 시스템 경로는 노출하지 않는다.
- `ctm setup`이 출력하는 에이전트 템플릿은 처음 읽는 에이전트에게 필요한 최소 맥락과 진입 명령만 담는다. 기능을 추가할 때마다 상세 설명을 덧붙여 길게 늘리지 않는다.
- 명령 문법·옵션·예시는 `-h`, 자세한 사용법은 외부 사용 문서에 둔다. 템플릿을 반복하는 별도 필수 가이드를 만들지 않는다.
- 내장 참고 문서는 CTM이 준비되어 있다고 가정하며, 설치·시작 절차는 외부 문서에 둔다.

## Setup integration

- 설정 안내는 실행하는 에이전트에게 직접 지시한다. 기존 문서의 관련 절과 스타일에 맞추고 HTML 표시 블록을 추가하지 않는다.
- 기존 `AGENTS.md`, 다음으로 `CLAUDE.md`를 사용한다. 둘 다 없으면 어느 파일을 만들지 사용자에게 묻는다.
- `context.md`의 자동 생성된 `# Context` 기본 안내와 구분선은 보존한다.

## UI design

Before creating or changing web layouts, navigation, controls, or UI copy, run `ctm read --scope context-manager "workspaces/context-manager/research/toss-ui-principles.md"` and `ctm read --scope context-manager "UI 구성 기준"`. Apply the CTM review checklist and current workspace decisions, distinguish official source guidance from CTM-specific decisions, and verify the affected states in a browser before finishing.

## Implementation

- Keep README-linked usage and development documents in the repository. Investigation, design, and decision records belong in CTM memory.
- Implement the CLI in Go and use DuckDB 2.0 or later.
- Ship one ctm executable with embedded system documents and web assets. Use libraries' normal installation and linking methods; native libraries and models may remain separate files. Keep generated databases, indexes, user memory, and caches outside the executable. Prepare ctm-owned support files automatically. Keep the approved setup wording unchanged when changing packaging.
- Keep Markdown files and explicit settings as the source of truth. Derived query information must be rebuildable.
- Start the program only with the explicit ctm web command. Declare home, host, and port on web only. Keep the model, index, and web server in that process; ordinary argv commands reuse it through the shared API. Missing a subcommand is a usage error. Help is explicit, and there is no stdin command loop. Installation copies the executable without registering or starting a service. Keep parsing, transport, and memory operations separate.
- The CLI queries and interprets memory, scaffolds a workspace with `ctm create`, and restores explicitly selected document versions. Agents follow `ctm setup` to populate memory documents and edit agent entry instructions.
- Keep ctm system documents, shared memory, and workspace memory distinct.
- Keep support files in the private system directory under the installation home, not the OS cache. The user-visible home and info.home are the memory root selected at web startup, with shared and workspaces beneath it. All-scope queries exclude system files.
- Prepare ctm-owned support files automatically; do not add a separate ctm install command or require routine dependency management.
- Record workspace selection in agent instructions and command arguments. Do not add per-workspace configuration files. If an application configuration file becomes necessary, use JSON or YAML.
- Run formatting, linting, and meaningful behavior tests for implementation changes.

## CTM 사용법

CTM은 세션 간 기억과 할 일을 저장·조회하는 도구다.
- 워크스페이스: `context-manager` · 기억: `~/.ctm/data/workspaces/context-manager`
- 공용 기억: `~/.ctm/data/shared` — 여러 워크스페이스에서 재사용할 내용
- 시작할 때 `ctm read --scope context-manager context.md`를 읽는다.
- 이전 작업·결정·해결 방법이 필요하면 기존 기억을 먼저 조회한다.
- 재사용할 발견과 결정은 해당 기억 폴더의 Markdown에 기록하고 관련 문서를 연결한다.
- 시작·완료 시 `ctm task next --scope context-manager`로 이어갈 작업을 확인한다. 현재 사용자 지시를 우선하고 위임된 일만 이어간다. 중단 전에는 현재 상황과 다음 행동을 작업 문서에 남긴다(`ctm task update -h`).
- `context.md`의 `# Context` 기본 안내와 구분선은 보존한다. 추가 맥락은 구분선 아래, 상세 기록은 별도 문서에 둔다.
명령 목록은 `ctm -h`, 개별 사용법은 `ctm <명령어> -h`, 문서 연결 문법은 `ctm guide links`로 확인한다.
