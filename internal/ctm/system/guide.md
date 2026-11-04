# ctm 사용법

CTM은 워크스페이스별 Markdown 기억을 검색하고 연결한다.

## 기억 조회

`ctm info`로 기억 폴더를 확인한다. `shared/`는 공용 기억, `workspaces/<workspace>/`는 워크스페이스 기억이다.

`--scope 이름,shared`로 조회 범위를 지정한다. 생략하면 `shared`만 조회하며, `all`은 모든 기억을 조회한다. `CTM_SCOPE`로 기본 범위를 정할 수도 있다.

```sh
ctm search --scope my-workspace,shared "검색어" --content
ctm read --scope my-workspace,shared "문서 이름"
ctm read "문서 이름#섹션" --from "workspaces/my-workspace/문서.md"
ctm links --scope my-workspace,shared "문서 이름"
ctm backlinks --scope my-workspace,shared "문서 이름"
ctm resolve --scope my-workspace,shared "문서 이름"
ctm check --scope my-workspace,shared
```

검색 결과에서 관련 문서를 찾고 `ctm read`로 필요한 본문이나 섹션을 읽는다. `--content`는 검색 결과에 본문 일부를 포함한다.

## 기억 기록

이전 작업을 이어가거나 결정의 근거, 해결 방법, 선호와 제약이 필요하면 기존 기억부터 조회한다. 재사용할 결정과 발견은 해당 워크스페이스의 Markdown 문서에 기록하고, 여러 워크스페이스가 공유할 내용은 `shared/`에 기록한다.

관련 문서는 관계를 설명하는 문장과 링크로 연결한다. 링크 문법은 `ctm guide links`에서 확인한다.

## 할 일과 이어가기

```sh
ctm task add --scope my-workspace "작업 제목"
ctm task list --scope my-workspace
ctm task show --scope my-workspace task-ID
ctm task next --scope my-workspace --json
```

생성된 작업 문서에 목표, 완료 조건, 관련 기억과 다음 행동을 작성한다. 작업 속성과 본문은 Markdown에서 편집한다. 새 작업은 `execution: manual`이며, 자동으로 이어서 수행하도록 위임한 작업만 `execution: auto`로 바꾼다.

작업 상태는 `todo`, `doing`, `blocked`, `review`, `done`으로 기록한다. 우선순위는 `high`, `normal`, `low`다. `next`는 자동 이어가기 작업 중 진행 중인 일을 먼저, 다음은 우선순위와 ID 순서로 보여준다. 작업을 고르는 조회이므로 문서 상태를 변경하거나 실행을 시작하지 않는다. 작업은 워크스페이스 하나를 지정해 조회한다.

작업을 중단하기 전에는 진행과 다음 행동을 갱신하고, 완료 조건을 확인한 뒤 결과와 검증 근거를 남긴다. 파일을 직접 수정한 뒤에는 `ctm refresh`를 실행하고 다음 작업을 조회한다. 작업이 없거나 확인이 필요하면 현재 상태를 확인하고 멈춘다.

## 기타

파일 이름이나 정확한 문자열은 기억 폴더에서 `rg` 등으로 찾는다. 검색 결과가 최신 상태가 아니면 `ctm refresh`를 실행한다. 구조화된 결과는 `--json`, 명령별 옵션은 `ctm <명령어> -h`로 확인한다.
