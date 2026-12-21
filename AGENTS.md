# Development instructions

This workspace develops the Go `ctm` CLI. Use `workspace` for the unit of working context and follow [GLOSSARY.md](GLOSSARY.md).

## User-facing documentation

사용자용 문서는 CTM 안에서 보는 명령 도움말(`-h`), `ctm setup` 출력, 명령이 출력하는 안내(`internal/core/builtin`), 플러그인 가이드(`ctm <플러그인> guide`), 웹 도움말과 그 안의 템플릿·예시다.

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
- Ship one ctm executable with embedded instructions, plugin guides, and web assets. ctm installs no skills of its own.
- Keep Markdown files and explicit settings as the source of truth. Anything derived must be rebuildable, and losing ctm's bookkeeping under `.ctm/` must lose no memory.
- Structure the backend in three tiers:
  - `internal/store`: pure Markdown file I/O, lossless YAML frontmatter parsing/serialization (`Doc.Meta`), markdown links, generic `List`/`Search` with arbitrary frontmatter filtering (`Meta`), Git history, and 3-way `base` merge.
  - `internal/okf`: OKF v0.3 standard fields, trust tier (`unverified`, `machine-confirmed`, `human-reviewed`, `demoted`, `stale`), `index.md` rendering, and base validation.
  - `internal/core`: `Home` facade, `Doc`, skill library, bindings, and plugin interfaces/registry (`Plugin`, `WriteChecker`, `WebPlugin`). `internal/core` must never import `internal/plugins`, `internal/cli`, or `internal/web`.
  - `internal/plugins/*`: domain plugins (default `spec`, `task`, wired via `internal/plugins/defaults`).
  - `internal/cli`, `internal/web`: thin adapters with no concrete plugin imports (boundaries enforced by `internal/lint/imports_test.go`).
- Every command works directly on the home folder. `ctm web` is a thin HTTP/UI adapter over `internal/core`; no command depends on it running. Missing a subcommand is a usage error, and there is no stdin command loop.
- All documents live under a single `knowledge/` layer (`knowledge/shared/` and `knowledge/workspaces/<ws>/`). Domain semantics (`spec`, `task`) are implemented solely by plugins via `Match`, `Guide`, `Inspect`, `Validate`, optional `CheckWrite` (blocking on `error` issues, warning on `warning` issues), optional `cli.CommandPlugin`, and optional `WebPlugin`.
- All changes commit immediately to Git. Concurrent edit protection uses optional `base` commit 3-way merge. `TransformRawDoc` provides atomic locked read-modify-write for plugin web actions.
- Do not distinguish people from agents by how a command is run. A person's control is seeing what was decided, verifying, and undoing it via Git history.
- The skill library keeps received sources unmodified and exposes only enabled skills. Only touch links that ctm created in an agent's skill folder.
- Record workspace selection in machine-local bindings (`ctm bind`), agent instructions, or command arguments. Do not add per-workspace configuration files inside project directories.
- Do not write comments in code (Go, JS, CSS, HTML, TS, TSX). Only Go directives such as `//go:embed` are allowed. `go test ./...` fails on any other comment.
- `ctm web` supports runtime `--base-path` (e.g. `/ctm`). In `web/src/`, never hardcode root-relative `/...` URLs or concatenate a raw base string; always go through `api.ts`, `nav.ts`, or `appPath()` in `web/src/base.ts`.
- Keep core frontend components (`App.tsx`, `Sidebar.tsx`, `DocView.tsx`, `Modals.tsx`, `OtherViews.tsx`) free of concrete domain plugin logic; register domain views, sidebar sections, tree decorators, document extensions, and creation templates in `web/src/plugins/`.
- Run formatting, linting, frontend build, and meaningful behavior tests for implementation changes.
