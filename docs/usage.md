# CTM 사용법

명령의 문법과 옵션은 `ctm <명령어> -h` 또는 `ctm web`의 도움말에서 확인합니다.

## 홈 구조

`ctm info`가 홈의 위치를 보여줍니다. 기본 위치는 `~/.ctm/home`이고 `CTM_HOME` 또는 `--home`으로 바꿉니다.

```text
<홈>/
  knowledge/                       표준 OKF v0.3 지식 번들
    index.md                       번들 루트 목차 (okf_version: "0.3")
    log.md                         최신순 변경·검증 이력 (## YYYY-MM-DD)
    shared/                        공용 지식
    workspaces/<이름>/              워크스페이스별 지식 (자유 하위 폴더 + index.md)
  tasks/<이름>/                    진행 중인 작업 (지식과 별개)
  skills/own, skills/vendor        스킬 보관소 (지식과 별개)
```

홈은 Git 저장소이며, 지식·작업·스킬 설정 변경은 즉시 커밋됩니다.

## OKF v0.3 지식 관리

```sh
ctm start --scope my-workspace
ctm write --scope my-workspace arch/auth.md --type decision --title "세션 인증" \
  --description "JWT 대신 세션 쿠키를 쓰는 이유" --source "adr/001.md" --body "..."
ctm search --scope my-workspace "세션 쿠키" --trust human-reviewed
ctm read --scope my-workspace arch/auth.md
ctm neighbors --scope my-workspace arch/auth.md
ctm verify --scope my-workspace arch/auth.md --by human:reviewer --reason "ADR 대조 완료"
ctm deprecate --scope my-workspace old.md --superseded-by arch/auth.md
ctm validate --drift
ctm sync
ctm log
ctm history
ctm revert <ID>
```

- **신뢰 등급**:
  - `unverified`: 검증 기록 없음
  - `machine-confirmed`: `process:*` 또는 `agent:*` 검증이 최신 `generated.at` 이후에 있음
  - `human-reviewed`: `human:*` 검증이 최신 `generated.at` 이후에 있음
  - 검증된 문서를 다시 수정하면 `generated.at`이 갱신되어 자동으로 강등(`demoted`)됩니다.
- **기존 홈 전환**: 구버전 CTM 홈은 `ctm migrate`로 OKF v0.3 구조로 변환합니다.

## MCP 서버

```sh
ctm mcp
```

Claude Code, Codex, Cursor 등의 MCP 설정에 `ctm mcp`를 등록하면 `start`, `search`, `read`, `neighbors`, `write`, `verify`, `deprecate`, `validate`, `task_*` 도구와 `ctm:///` 리소스를 바로 쓸 수 있습니다.

## 작업 (지식과 별개)

```sh
ctm task add --scope my-workspace "제목" --goal "..." --done-when "..." --next "..."
ctm task next --scope my-workspace
ctm task update --scope my-workspace <ID> --status doing --current "..." --next "..."
ctm task done --scope my-workspace <ID>
```

## 스킬 (지식과 별개)

```sh
ctm skill add <owner>/<repo>
ctm skill ls
ctm skill on <묶음>/<스킬>
ctm skill off <스킬>
ctm skill update
ctm skill diff <묶음>
ctm skill update <묶음> --apply
ctm skill new deploy --description "..."
ctm skill fork <묶음>/<스킬>
```
