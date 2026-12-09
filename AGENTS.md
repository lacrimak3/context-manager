# Development instructions

This workspace develops the Go `ctm` CLI. Use `workspace` for the unit of working context and follow [GLOSSARY.md](GLOSSARY.md).

## User-facing documentation

사용자용 문서는 CTM 안에서 보는 명령 도움말(`-h`), `ctm setup` 출력, 명령이 출력하는 안내(`internal/core/builtin`), 웹 도움말과 그 안의 템플릿·예시다.

- 사용자용 문서는 현재 사용자가 해야 할 행동과 결과만 설명한다. 불필요한 배경, 구현 상세, 변경 이력, 반복 설명을 넣지 않는다. 내부 시스템 경로는 노출하지 않는다.
- `ctm setup`이 출력하는 에이전트 템플릿은 처음 읽는 에이전트에게 필요한 최소 맥락과 진입 명령만 담는다. 기능을 추가할 때마다 상세 설명을 덧붙여 길게 늘리지 않는다.
- 명령 문법·옵션·예시는 `-h`, 자세한 사용법은 외부 사용 문서에 둔다. 템플릿을 반복하는 별도 필수 가이드를 만들지 않는다.
- 내장 참고 문서는 CTM이 준비되어 있다고 가정하며, 설치·시작 절차는 외부 문서에 둔다.

## Setup integration

- 설정 안내는 실행하는 에이전트에게 직접 지시하며 전역 연동(`ctm setup global`)과 현재 폴더 연결(`ctm setup workspace`)로 분리한다. 기존 문서의 관련 절과 스타일에 맞추고 HTML 표시 블록을 추가하지 않는다.
- 전역 연동은 `SessionStart` 훅을 우선하고, 미지원 에이전트는 전역 `AGENTS.md`, 다음으로 `CLAUDE.md`에 `ctm start --if-bound`를 등록한다. 둘 다 없으면 어느 파일을 만들지 사용자에게 묻는다.
- 기억 사용법은 진입 문서나 스킬이 아니라 세션 시작 명령(`ctm start`)의 출력에 둔다. 원문은 `internal/core/builtin`에 있다.

## UI design

Before creating or changing web layouts, navigation, controls, or UI copy, follow the workspace UI guidelines and verify the affected states in a browser before finishing.

## Implementation

- Keep README-linked usage and development documents in the repository. Investigation, design, and decision records belong in CTM memory.
- Implement the CLI in pure Go. Use Git for history and approval; do not add a database, index, or model unless plain files stop being enough.
- Ship one ctm executable with embedded instructions and web assets. ctm installs no skills of its own.
- Keep Markdown files and explicit settings as the source of truth. Anything derived must be rebuildable, and losing ctm's bookkeeping under `.ctm/` must lose no memory.
- Keep all domain rules, validation, search query parsing, 3-way base-commit merge, and lifecycle transitions in `internal/core`. `internal/cli`, `internal/mcp`, and `internal/web` are thin adapters (import boundaries are enforced by `internal/lint`).
- Every command works directly on the home folder. `ctm web` is a thin HTTP/UI adapter over `internal/core`; no command depends on it running. Missing a subcommand is a usage error, and there is no stdin command loop.
- Home content has three OKF v0.3 layers decided by folder: `knowledge/` (knowledge bundle), `specs/` (in-progress change specs), and `tasks/` (execution tasks). All changes commit immediately to Git; trust tiers (`unverified`, `machine-confirmed`, `human-reviewed`) are computed from `verified[].at >= generated.at`.
- Use structured write contracts across CLI, MCP, and web (web has no raw source overwrite; the raw tab is read-only). Concurrent edit protection uses optional `base` commit 3-way merge. `done` transitions go only through rule-validated completion paths, while reopening from `done` is allowed across all interfaces.
- Do not distinguish people from agents by how a command is run. A person's control is seeing what was decided, verifying, and undoing it via Git history.
- The skill library keeps received sources unmodified and exposes only enabled skills. Only touch links that ctm created in an agent's skill folder.
- Record workspace selection in machine-local bindings (`ctm bind`), agent instructions, or command arguments. Do not add per-workspace configuration files inside project directories.
- Do not write comments in code (Go, JS, CSS, HTML). Only Go directives such as `//go:embed` are allowed. `go test ./...` fails on any other comment.
- `ctm web` supports runtime `--base-path` (e.g. `/ctm`). In `web/src/`, never hardcode root-relative `/...` URLs or concatenate a raw base string; always go through `api.ts`, `nav.ts`, or `appPath()` in `web/src/base.ts`.
- Run formatting, linting, and meaningful behavior tests for implementation changes.

## CTM

이 프로젝트의 핵심 문서와 맥락은 CTM(`context-manager`)에 있다.
- **세션 시작 필수**: 첫 요청이 무엇이든 응답하거나 조사하기 전에 `ctm start --scope context-manager`를 먼저 실행하고 출력된 안내를 따른다.
