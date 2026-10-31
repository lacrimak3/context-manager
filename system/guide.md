# ctm 사용법

ctm으로 에이전트가 함께 사용하는 기억을 검색하고 읽고, 연결된 문서를 찾아볼 수 있습니다.

## 위치와 워크스페이스

`ctm info`로 기억 홈과 공용 공간, 워크스페이스 기억 폴더의 실제 경로를 확인합니다.

- `shared/`: 여러 워크스페이스에서 함께 사용하는 기억.
- `workspaces/<workspace>/`: 해당 워크스페이스의 기억.

조회 범위는 `--scope`로 지정합니다. 워크스페이스 이름은 그 기억 폴더를, `shared`는 공용 공간을, `all`은 전체 기억을 선택합니다. `--scope 이름,shared`는 해당 워크스페이스와 공용 공간을 함께 조회합니다. `CTM_SCOPE`에 범위를 지정하면 여러 명령에서 같은 범위를 사용할 수 있습니다.

## 초기 설정

먼저 `ctm web`으로 실행합니다. 다른 터미널에서 아래 명령을 사용합니다.

현재 작업 폴더에서 `ctm setup`을 실행하고 출력된 절차에 따라 워크스페이스 기억 폴더와 에이전트 진입 지침을 작성합니다.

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
