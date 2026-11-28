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
  specs/<이름>/<슬러그>/            진행 중인 변화의 스펙 (spec.md + 보조 문서)
  tasks/<이름>/                    실행 작업 (OKF type: task, 체크리스트·의존성)
  skills/own, skills/vendor        스킬 보관소 (지식과 별개)
```

홈은 Git 저장소이며, 지식·스펙·작업·스킬 설정 변경은 즉시 커밋됩니다.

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

- **상태와 신뢰 등급**:
  - 지식 상태는 `draft`, `active`, `deprecated`입니다. `draft` 문서는 `ctm start`와 기본 검색에는 포함되지만 확인(attention) 목록·배지에서는 제외됩니다. 상태만 바꿀 때는 작성 시각(`generated.at`)과 확인 상태가 유지됩니다.
  - 신뢰 등급:
    - `unverified`: 검증 기록 없음
    - `machine-confirmed`: `process:*` 또는 `agent:*` 검증이 최신 `generated.at` 이후에 있음
    - `human-reviewed`: `human:*` 검증이 최신 `generated.at` 이후에 있음
  - 검증된 문서를 다시 수정하면 `generated.at`이 갱신되어 자동으로 강등(`demoted`)됩니다. 수정과 동시에 확인을 남기려면 `--verify`를 함께 지정합니다.
- **동시 수정 보호(`--base`)**: `ctm read` 출력에 포함된 기준 커밋(`base`)을 `ctm write`, `ctm spec update`, `ctm task update`의 `--base`에 넘기면, 서로 다른 속성·섹션·본문 구간 수정은 자동 병합되고 같은 항목이 겹칠 때만 충돌로 차단됩니다.
- **검색**: `ctm search`는 기본적으로 `knowledge/`의 비폐기 문서만 최대 20건(`--limit`) 검색하며 전체 매칭 건수를 함께 알립니다. 인라인 문법(`scope:`, `type:`, `trust:`, `status:`, `tag:`/`#tag`, `include:specs`, `include:tasks`, `include:deprecated`, `match:all`, 따옴표 이스케이프)을 지원하며 키워드 없이 필터만으로도 검색할 수 있습니다(`type:spec`·`type:task`는 해당 레이어 자동 포함, `status:blocked` 지원).
- **기존 홈 전환**: 구버전 CTM 홈은 `ctm migrate`로 OKF v0.3 구조로 변환합니다.

## MCP 서버와 웹 뷰어

```sh
ctm mcp
ctm web
```

- Claude Code, Codex, Cursor 등의 MCP 설정에 `ctm mcp`를 등록하면 `start`, `search`, `read`, `neighbors`, `write`, `verify`, `deprecate`, `validate`, `spec_*`, `task_*` 도구와 `ctm:///` 리소스를 바로 쓸 수 있습니다.
- `ctm web`은 CLI·MCP와 같은 검색(필터 팝업 포함), 구조화 편집(원문 탭은 읽기 전용), 확인, 완료/재오픈, 작업 체크리스트 규칙을 공유합니다.

## 스펙 (진행 중인 변화의 명세)

```sh
ctm spec add --scope my-workspace raw-ingest "raw 원본 보관" \
  --description "외부 원문을 보관하고 근거 대조 후 지식으로 정리" \
  --req "원본 보관·조회·삭제" --decision "raw/는 .gitignore 제외" --question "업로드 크기 제한"
ctm spec resolve --scope my-workspace raw-ingest Q1 "8MB 유지"
ctm verify --scope my-workspace raw-ingest --by human
ctm spec show --scope my-workspace raw-ingest
ctm spec done --scope my-workspace raw-ingest
```

- 스펙 문서는 OKF v0.3 형식(`type: spec`)으로 `specs/<워크스페이스>/<슬러그>/spec.md`에 저장합니다. 필요하면 같은 폴더에 보조 문서를 추가합니다.
- 요구사항(`US`/`R`), 설계 결정(`D`), 미정 사항(`Q`)에는 문서별 불변 ID를 붙이며 재번호하지 않습니다.
- `done` 전환은 규칙 검증을 거치는 `ctm spec done`(또는 웹 완료 실행)으로만 허용되며, 미해결 `Q`나 미완료 하위 작업이 있으면 차단됩니다. 완료 시 설계 결정(`D`) 목록이 출력되므로 남길 결정만 `ctm write`로 지식에 승격합니다. 완료된 스펙을 `spec update --status active`(또는 `draft`)로 재오픈할 수 있으며, `done` 스펙에 새 열린 작업을 추가·연결하려면 먼저 재오픈해야 합니다.

## 작업 (실행 단위 및 세션 핸드오프)

```sh
ctm task add --scope my-workspace "원본 보관 CLI 동작" --id raw-storage-cli --spec raw-ingest --covers R1 \
  --goal "CLI로 원본 보관·조회·삭제. 범위 밖: 웹 UI" \
  --done-when "ctm raw add|ls|read|rm 동작 테스트 통과" \
  --next "internal/core/raw.go 구현 시작"
ctm task next --scope my-workspace
ctm task update --scope my-workspace raw-storage-cli --status doing --owner claude --current "..." --next "..."
ctm task check --scope my-workspace raw-storage-cli 1
ctm task done --scope my-workspace raw-storage-cli
```

- 작업 문서는 OKF v0.3 형식(`type: task`)과 `x-id`, `x-spec`, `x-covers`, `x-depends-on`, `x-priority`, `x-owner` 확장 필드를 사용합니다. `--id`를 생략하면 제목에서 읽기 쉬운 슬러그 ID가 자동 생성됩니다.
- `ctm task next`는 내 진행 중 작업이 없으면 `x-depends-on`이 모두 완료되고 미선점인(프론티어) 작업 중 우선순위가 가장 높은 작업을 선택합니다.
- `done` 전환은 `ctm task done`(또는 웹 완료 실행)으로만 허용되며, 완료 조건 체크리스트에 미체크 항목이 있으면 차단됩니다. `done` 작업은 체크리스트를 변경할 수 없으며, `task update --status`로 재오픈할 수 있습니다. 완료된 스펙의 하위 작업을 재오픈하면 상위 스펙도 확인 상태를 유지한 채 자동으로 `active`로 재오픈됩니다. 완료된 작업은 기본 목록과 `ctm start`에서는 숨겨집니다(`--all`로 조회).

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
