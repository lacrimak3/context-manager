# CTM 상세 사용법

이 문서는 CTM을 실행하기 전에도 읽을 수 있는 사용 설명서입니다. 명령 사용법은 `ctm -h` 또는 웹의 **도움말 → 명령어**에서 확인합니다. `ctm guide`는 설정과 문서 연결에 관한 참고 문서 목록을 보여줍니다.

ctm으로 에이전트가 함께 사용하는 기억을 검색하고 읽고, 연결된 문서를 찾아볼 수 있습니다.

## 위치와 워크스페이스

`ctm info`로 기억 홈과 공용 공간, 워크스페이스 기억 폴더의 실제 경로를 확인합니다.

- `shared/`: 여러 워크스페이스에서 함께 사용하는 기억.
- `workspaces/<workspace>/`: 해당 워크스페이스의 기억.

조회 범위는 `--scope`로 지정합니다. 워크스페이스 이름은 그 기억 폴더를, `shared`는 공용 공간을, `all`은 전체 기억을 선택합니다. `--scope 이름,shared`는 해당 워크스페이스와 공용 공간을 함께 조회합니다. `CTM_SCOPE`에 범위를 지정하면 여러 명령에서 같은 범위를 사용할 수 있습니다.

## 초기 설정

먼저 `ctm web`으로 실행합니다. 다른 터미널에서 아래 명령을 사용합니다.

현재 작업 폴더에서 `ctm setup`을 실행하고 출력된 절차에 따라 워크스페이스 기억 폴더와 에이전트 진입 지침을 작성합니다. 워크스페이스 기억 폴더와 시작 문서 `context.md`는 `ctm create <워크스페이스 ID>`로 생성할 수도 있습니다. 이미 존재하는 `context.md`는 변경하지 않습니다. 진입 지침 연결과 시작 문서 내용 작성은 setup 절차에 따라 수행합니다.

기억은 Markdown 파일입니다. `ctm info`에 나온 워크스페이스 기억 폴더와 공용 기억 폴더에서 파일을 직접 읽고 작성·수정할 수 있습니다.

## 기억을 사용하는 시점

이전 작업을 이어갈 때, 과거 결정의 이유를 확인할 때, 작업에 필요한 선호와 제약을 확인할 때 관련 기억을 조회합니다. 이후 작업에 재사용할 결정과 발견은 Markdown으로 기록합니다. 워크스페이스에 속하는 내용은 워크스페이스 공간에, 여러 워크스페이스에서 사용하는 내용은 공용 공간에 둡니다.

다른 문서와 관계가 있으면 그 관계를 설명하는 문장에 위키링크 또는 Markdown 링크를 남깁니다. 링크 대상은 `ctm resolve`로 확인할 수 있습니다. 자세한 문법은 `ctm guide links`로 읽습니다.

## 조회 명령

```sh
ctm search --scope my-workspace "한국어 English 검색어"
ctm search --scope my-workspace "검색어" --content --limit 5
ctm read --scope my-workspace "문서 이름"
ctm read "문서 이름#섹션" --from "workspaces/my-workspace/개요.md"
ctm links --scope my-workspace "문서 이름"
ctm backlinks --scope my-workspace "문서 이름"
ctm resolve --scope my-workspace "문서 이름"
ctm check --scope my-workspace
```

범위를 지정하지 않으면 공용 공간을 조회합니다. 다른 워크스페이스의 문서는 해당 이름을 `--scope`에 지정하거나 `workspaces/이름/문서.md`처럼 명시적인 경로로 읽을 수 있습니다.

`--json`은 구조화한 결과를 출력합니다. `ctm read "문서 이름" --json`은 본문과 문서 속성, 연결 정보를 함께 보여줍니다. 문서 조회의 `--from`은 상대경로와 문서 이름을 해석할 출발 문서를 지정합니다. 결과의 `path`는 홈 안의 경로이고 `absolute_path`는 실제 파일 경로입니다.

## 검색 결과 읽기

`ctm search --scope 이름 "검색어"`는 관련 문서의 경로와 제목을 보여줍니다. 한국어와 영어를 함께 입력할 수 있습니다. `--limit 5`는 결과를 다섯 개까지 보여줍니다.

`--content`를 붙이면 결과의 해당 부분과 주변 문맥을 함께 읽을 수 있습니다. 문서 전체나 특정 섹션을 읽으려면 결과에 나온 경로를 `ctm read`에 전달합니다.

```sh
ctm search --scope my-workspace "인증 오류" --content --limit 5
ctm read "workspaces/my-workspace/인증.md"
ctm read "workspaces/my-workspace/인증.md#오류 처리"
```

파일 이름이나 정확한 문자열은 `ctm info`에 나온 실제 경로에서 `rg` 등으로 찾을 수 있습니다. `ctm check`는 잘못된 문서 속성과 연결할 수 없는 링크를 알려줍니다.

있어야 할 기억이 검색되지 않으면 `ctm refresh`를 한 번 실행한 뒤 다시 검색합니다.

각 명령의 옵션은 `ctm search -h`, `ctm read -h`처럼 확인합니다.

## 다른 에이전트에게 넘기기

하던 일을 중단하거나 다른 에이전트에게 넘길 때는 `ctm handoff -h`의 절차를 따릅니다. 작성할 항목과 그대로 실행할 수 있는 예시는 `ctm handoff save -h`에서 확인합니다. 여러 일은 각각의 문서로 남깁니다.

저장하면 내용을 Markdown 문서로 남기고 `context.md`에 문서 링크와 다음 행동을 연결합니다.

```sh
ctm handoff -h
ctm handoff save -h
```

처음 저장할 때는 `--data`에 여덟 항목을 채운 JSON을 전달합니다. 같은 기록을 고칠 때는 `ctm handoff save DOCUMENT`에 문서를 지정하고 여덟 항목을 모두 보냅니다. 더 이상 넘길 내용이 없으면 `ctm handoff close DOCUMENT --scope my-workspace`로 마칩니다. 문서는 보존하고 `context.md`에서 해당 링크를 제거합니다.

## 할 일 기록과 다음 작업

워크스페이스 안에서 이어갈 일을 작업 문서로 기록합니다.

```sh
ctm task add --scope my-workspace "검색 결과 문맥 확인"
ctm task list --scope my-workspace
ctm task show --scope my-workspace task-ID
ctm task next --scope my-workspace --json
```

`add`는 해당 워크스페이스의 `tasks/`에 Markdown 문서를 만들고 경로를 출력합니다. 반환된 문서에 목표, 완료 조건, 관련 기억, 진행과 다음 행동, 결과를 작성합니다. 제목이나 파일 이름을 바꿔도 `id`는 유지하세요. 작업 본문의 작은 단계는 체크리스트로 적을 수 있습니다.

작업의 속성 예시는 다음과 같습니다.

```yaml
kind: task
id: task-example
title: 검색 결과 문맥 확인
status: todo
priority: normal
execution: manual
```

| 속성 | 값과 의미 |
| --- | --- |
| `status` | `todo` 할 일, `doing` 진행 중, `blocked` 해결이나 입력 필요, `review` 검토 대기, `done` 완료 |
| `priority` | `high` 높음, `normal` 보통, `low` 낮음. 생략하면 `normal` |
| `execution` | `manual` 직접 지정, `auto` 자동 이어가기. 생략하면 `manual` |

자동으로 이어서 수행하도록 위임한 작업만 `execution: auto`로 바꿉니다. 현재 사용자의 지시를 우선하고, 완료 후 다음 위임 작업을 확인합니다. `next`는 자동 이어가기 작업 중 `doing`을 먼저 보여주고, 없으면 `todo`를 우선순위와 ID 순서로 선택합니다. 선택된 작업의 원문과 관련 문서 연결, 선택 이유를 함께 반환합니다. 작업 상태를 바꾸거나 에이전트를 실행하지는 않습니다.

자동 이어가기의 진행 작업이 여러 개이거나 작업 속성·ID에 문제가 있으면 선택을 멈추고 확인할 내용을 반환합니다. `blocked`, `review`, `done`과 수동 작업은 자동 선택하지 않습니다. 막혔을 때는 이유와 필요한 입력을, 중단하기 전에는 다음 행동을 남기고, 완료 조건을 확인한 뒤 결과와 검증 근거를 기록합니다.

작업 명령의 `--scope`에는 워크스페이스 하나를 지정합니다. `CTM_SCOPE`로도 지정할 수 있으며, 공용 공간이나 전체 범위·여러 워크스페이스는 선택할 수 없습니다. 문서를 직접 편집한 뒤 결과가 갱신되지 않으면 `ctm refresh`를 실행합니다. 일반 문서의 체크박스는 작업 목록에 포함하지 않습니다.

웹에서는 워크스페이스 폴더의 **더보기 → 작업판**에서 상태별 작업과 다음 작업을 확인합니다. **새 작업**으로 문서를 만들고 목표와 완료 조건을 작성하세요. 작업을 열면 기존 문서 읽기·원문 편집·이력·연결 기능을 사용할 수 있습니다.

## 문서 이력

실행을 시작할 때와 실행 중 5분마다 변경된 문서를 자동으로 기록합니다. 기록 사이의 중간 편집은 남지 않으며, 프로그램이 꺼져 있는 동안에는 기록하지 않습니다.

기억 홈 기준 파일 경로로 이력을 조회합니다. 삭제된 파일도 원래 경로로 조회할 수 있습니다.

```sh
ctm history workspaces/my-workspace/설계.md
ctm history workspaces/my-workspace/설계.md --limit 50 --json
ctm history workspaces/my-workspace/설계.md --limit 20 --offset 20
ctm history show workspaces/my-workspace/설계.md <버전ID>
ctm history diff workspaces/my-workspace/설계.md <이전버전ID> <이후버전ID>
ctm history restore workspaces/my-workspace/설계.md <버전ID>
```

목록에는 기록 시각, 버전 ID와 추가·수정·삭제 여부가 표시됩니다. `show`는 해당 버전의 원문을, `diff`는 두 버전 사이의 변경 내용을 출력합니다. 모든 이력 명령은 `--json`을 지원합니다.

`restore`는 선택한 파일만 해당 버전으로 복원합니다. 복원 전 현재 내용을 먼저 기록하므로 이력에서 다시 확인하고 복원할 수 있습니다. 삭제된 파일도 내용이 있는 기록을 선택하면 같은 경로에 다시 만듭니다.

웹에서는 문서의 **이력** 탭에서 기록을 선택하고 변경 내용과 기록 원문을 확인합니다. **이 버전으로 복원**을 누르면 대상 파일과 시각을 확인한 뒤 복원할 수 있습니다. 폴더 화면 오른쪽 위 **더보기 → 삭제된 문서 보기**로 삭제된 문서의 기록을 찾습니다. 확인 중 파일이 바뀌었어도 선택한 버전을 적용하며, 복원 직전 내용은 이력에 남깁니다.

## 웹

```sh
ctm web
ctm web --home /path/to/memory
ctm web --host 0.0.0.0
ctm web --port 7420
```

기본 주소: `http://127.0.0.1:7420`

`--home`은 웹을 시작할 때 한 번 지정합니다. 이후 명령은 선택한 기억 홈을 사용합니다.

문서 편집: 원문 → 편집 → 저장

폴더 화면의 **더보기**에서 **새 문서**와 **새 폴더**를 만들 수 있습니다. 현재 폴더 안에 만들 이름을 입력합니다. 워크스페이스 목록에서는 폴더를 먼저 만든 뒤 그 안에 문서를 만듭니다.

문서 화면의 **더보기 → 문서 삭제**, 폴더 화면의 **더보기 → 이 폴더 삭제**로 삭제합니다. 폴더를 삭제하면 안의 모든 항목을 함께 삭제하며, 문서는 삭제 전 내용을 이력에 남깁니다.

`shared`와 `workspaces`가 보이는 최상위 화면에서는 생성·삭제할 수 없으며 두 기본 폴더 자체도 삭제할 수 없습니다.
