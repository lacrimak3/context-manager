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
