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

## 기타

파일 이름이나 정확한 문자열은 기억 폴더에서 `rg` 등으로 찾는다. 검색 결과가 최신 상태가 아니면 `ctm refresh`를 실행한다. 구조화된 결과는 `--json`, 명령별 옵션은 `ctm <명령어> -h`로 확인한다.
