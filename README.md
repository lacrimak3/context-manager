# ctm

워크스페이스 기억을 검색하고 읽으며 연결된 문서를 탐색합니다.

현재 작업 폴더에서 `ctm setup`을 실행하고 출력된 절차를 따르세요. `ctm guide`로 기본 사용법을 읽을 수 있습니다.

```sh
ctm setup
ctm info
ctm search --scope my-workspace,shared "찾을 내용" --content
ctm read --scope my-workspace "문서 이름"
ctm links --scope my-workspace "문서 이름"
ctm backlinks --scope my-workspace "문서 이름"
```

- [사용법](system/guide.md)
- [문서 연결](system/links.md)
- [개발 문서](docs/development.md)

## 개발

사용자가 ctm web으로 시작한 프로세스가 모델, DuckDB 조회 상태와 웹 서버를 함께 유지한다. 일반 CLI 명령은 이 프로세스의 공통 API를 사용하고 종료한다. 설치는 바이너리만 복사한다. 모델 로딩과 관계·검색 색인은 시작 시 한 번 준비하며, 파일 변경과 주기적 갱신은 백그라운드 스레드가 처리한다.

- `cli`: argv 명령 해석과 터미널·JSON 출력.
- `connection`: 실행 중인 프로그램의 연결 정보와 공통 요청 전달.
- `query`: 명령 문법과 독립적인 조회 요청 및 기존 검색·탐색 로직 연결.
- `service`: 실행 수명, 모델 재사용, 갱신과 스냅샷 교체.
- `index`: 원본에서 재구축 가능한 관계 및 검색 조회 상태.

사용자에게 제공되는 문서는 바이너리에 포함된 help·guide·setup이다. 사용자에게 보이는 홈은 기억 루트이며, 내부 설치 영역은 조회 대상이 아니다.

빌드·검증·패키징은 [개발 문서](docs/development.md)를 따른다.
