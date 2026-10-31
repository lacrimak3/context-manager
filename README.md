# ctm

워크스페이스 기억을 검색하고 읽으며 연결된 문서를 탐색합니다.

현재 작업 폴더에서 `ctm setup`을 실행하고 출력된 절차를 따르세요. `ctm guide`로 기본 사용법을 읽을 수 있습니다.

```sh
ctm setup
ctm info
ctm --scope my-workspace,shared search "찾을 내용" --content
ctm --scope my-workspace read "문서 이름"
ctm --scope my-workspace links "문서 이름"
ctm --scope my-workspace backlinks "문서 이름"
```

- [사용법](system/guide.md)
- [문서 연결](system/links.md)
- [개발 문서](docs/development.md)

## 개발

하나의 전경 실행 세션이 모델과 DuckDB 조회 상태를 유지한다. 명령은 같은 프로세스의 표준 입력에서 받고 결과를 표준 출력으로 내보낸다. 모델 로딩과 관계·검색 색인은 시작 시 한 번 준비하며, 파일 변경과 주기적 갱신은 백그라운드 스레드가 처리한다.

- `cli`: 명령 해석과 터미널·JSON 출력.
- `query`: 명령 문법과 독립적인 조회 요청 및 기존 검색·탐색 로직 연결.
- `service`: 실행 수명, 모델 재사용, 갱신과 스냅샷 교체.
- `index`: 원본에서 재구축 가능한 관계 및 검색 조회 상태.

사용자에게 제공되는 문서는 바이너리에 포함된 help·guide·setup이다. 사용자에게 보이는 홈은 기억 루트이며, 내부 설치 영역은 조회 대상이 아니다.

빌드·검증·패키징은 [개발 문서](docs/development.md)를 따른다.
