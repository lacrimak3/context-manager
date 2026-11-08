# ctm

워크스페이스 기억을 검색하고 읽으며 연결된 문서를 탐색합니다.

CTM을 실행한 뒤, 다른 터미널에서 작업 폴더의 기억을 연결합니다.

```sh
ctm web
```

기본 웹 주소는 `http://127.0.0.1:7420`입니다. 서버를 실행한 터미널은 열어 두세요. 다른 터미널에서 `ctm setup`을 실행하고 출력된 절차를 따릅니다. 명령 사용법은 `ctm -h`와 `ctm <명령어> -h`로 확인합니다.

워크스페이스 기억 폴더와 `context.md`를 만들 때는 `ctm create <워크스페이스 ID>`를 선택적으로 사용할 수 있습니다. 기존 문서는 덮어쓰지 않으며, 진입 지침 연결과 `context.md` 내용 작성은 `ctm setup` 절차를 따릅니다.

```sh
ctm setup
ctm info
ctm ls --scope my-workspace
ctm search --scope my-workspace,shared "찾을 내용" --content
ctm read --scope my-workspace "문서 이름"
ctm links --scope my-workspace "문서 이름"
ctm backlinks --scope my-workspace "문서 이름"
ctm task list --scope my-workspace
ctm task next --scope my-workspace --json
```

- [사용법](docs/usage.md)
- [개발 문서](docs/development.md)

## 개발

Go로 작성한 단일 `ctm` 실행 파일을 제공한다. 사용자가 ctm web으로 시작한 프로세스가 모델, DuckDB 조회 상태와 웹 서버를 함께 유지한다. 일반 CLI 명령은 이 프로세스의 공통 API를 사용하고 종료한다. Kiwi는 일반 공유 라이브러리로 설치한다. 빌드 결과를 직접 실행하거나 PATH에 있는 경로로 복사해서 사용한다. 모델 로딩과 관계·검색 색인은 시작 시 한 번 준비하며, 파일 변경과 주기적 갱신은 백그라운드 goroutine이 처리한다.

- `cmd/ctm`: 실행 진입점.
- `internal/cli`: argv 명령 해석과 터미널·JSON 출력.
- `internal/ctm`: 연결, 조회·검색, 갱신, 파일 작업과 HTTP 처리. 문서와 웹 자산도 함께 내장한다.

사용자에게 제공되는 문서는 바이너리에 포함된 help·guide·setup이다. 사용자에게 보이는 홈은 기억 루트이며, 내부 설치 영역은 조회 대상이 아니다.

빌드·검증·패키징은 [개발 문서](docs/development.md)를 따른다.
