# Development instructions

This workspace develops the Go `ctm` CLI. Use `workspace` for the unit of working context and follow [GLOSSARY.md](GLOSSARY.md).

## User-facing documentation

사용자용 문서는 CTM 안에서 보는 명령 도움말(`-h`), `ctm setup` 출력, 명령이 출력하는 안내(`internal/ctm/builtin`), 웹 도움말과 그 안의 템플릿·예시다.

- 사용자용 문서는 현재 사용자가 해야 할 행동과 결과만 설명한다. 불필요한 배경, 구현 상세, 변경 이력, 반복 설명을 넣지 않는다. 내부 시스템 경로는 노출하지 않는다.
- `ctm setup`이 출력하는 에이전트 템플릿은 처음 읽는 에이전트에게 필요한 최소 맥락과 진입 명령만 담는다. 기능을 추가할 때마다 상세 설명을 덧붙여 길게 늘리지 않는다.
- 명령 문법·옵션·예시는 `-h`, 자세한 사용법은 외부 사용 문서에 둔다. 템플릿을 반복하는 별도 필수 가이드를 만들지 않는다.
- 내장 참고 문서는 CTM이 준비되어 있다고 가정하며, 설치·시작 절차는 외부 문서에 둔다.

## Setup integration

- 설정 안내는 실행하는 에이전트에게 직접 지시한다. 기존 문서의 관련 절과 스타일에 맞추고 HTML 표시 블록을 추가하지 않는다.
- 기존 `AGENTS.md`, 다음으로 `CLAUDE.md`를 사용한다. 둘 다 없으면 어느 파일을 만들지 사용자에게 묻는다.
- 기억 사용법, 정리 방법, 검토 방법은 진입 문서나 스킬이 아니라 그 일을 시작하는 명령(`ctm start`, `ctm tidy start`, `ctm review start`)의 출력에 둔다. 원문은 `internal/ctm/builtin`에 있다.

## UI design

Before creating or changing web layouts, navigation, controls, or UI copy, follow the workspace UI guidelines and verify the affected states in a browser before finishing.

## Implementation

- Keep README-linked usage and development documents in the repository. Investigation, design, and decision records belong in CTM memory.
- Implement the CLI in pure Go. Use Git for history and approval; do not add a database, index, or model unless plain files stop being enough.
- Ship one ctm executable with embedded instructions and web assets. ctm installs no skills of its own.
- Keep Markdown files and explicit settings as the source of truth. Anything derived must be rebuildable, and losing ctm's bookkeeping under `.ctm/` must lose no memory.
- Every command works directly on the home folder. `ctm web` is only the viewer, where a person looks over memory and recent review decisions; no command depends on it running. Missing a subcommand is a usage error, and there is no stdin command loop.
- Memory has three layers decided by folder: tasks (free), memos (added by command only), notes (changed only through review). What agents read through ctm is the approved, committed content.
- Agents write memos and tasks through commands. During a tidy pass they edit note files directly, and the result waits for review by another agent session.
- Review decisions are commits with a reason. Keep every decision readable and undoable; do not add a way to change approved notes that leaves no record.
- Do not distinguish people from agents by how a command is run. A person's control is seeing what was decided and undoing it.
- The skill library keeps received sources unmodified and exposes only enabled skills. Only touch links that ctm created in an agent's skill folder.
- Record workspace selection in agent instructions and command arguments. Do not add per-workspace configuration files.
- Do not write comments in code (Go, JS, CSS, HTML). Only Go directives such as `//go:embed` are allowed. `go test ./...` fails on any other comment.
- Run formatting, linting, and meaningful behavior tests for implementation changes.

## CTM

세션 간 기억과 작업은 CTM에 있다. 워크스페이스: `context-manager`
- 작업을 시작할 때 `ctm start --scope context-manager`를 실행하고, 출력된 사용법을 따른다.
