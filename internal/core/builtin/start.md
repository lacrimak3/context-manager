사용법
- 지식 찾기: `ctm search --scope <WS> "검색어"`로 찾고 `ctm read <경로>`로 읽습니다. 폴더 목차는 `ctm read knowledge/workspaces/<WS>/index.md`, 연결된 문서는 `ctm neighbors <경로>`로 봅니다.
- 지식 쓰기: `ctm write --scope <WS> <경로> --type concept --description "<요약>" --source "<근거>" --body "<내용>"`으로 남깁니다. 확인된 문서를 수정하면 확인 상태가 풀리므로 필요하면 `ctm verify <경로> --by <확인자>`로 다시 기록합니다. 낡은 문서는 `ctm deprecate <경로> --superseded-by <새 경로>`로 대체하고, 형식·링크·만료 검사는 `ctm validate --drift`로 합니다.
- 스펙: 큰 변화는 먼저 `ctm spec guide`로 작성 기준을 확인한 뒤 `ctm spec add --scope <WS> <슬러그> "<제목>"`으로 작성하고 `ctm verify <슬러그> --by human`으로 승인한 뒤 작업으로 나눕니다. 끝나면 `ctm spec done <슬러그>`로 마무리합니다.
- 작업: 작업을 만들거나 나눌 때는 먼저 `ctm task guide`를 확인합니다. 이어갈 일은 `ctm task next --scope <WS>`로 읽고, 검증이 끝난 완료 조건은 `ctm task check <ID> <번호...>`, 멈추기 전에 `ctm task update <ID> --current "<지금 상황>" --next "<다음 행동>"`, 모두 체크한 뒤 `ctm task done <ID>`로 완료합니다.
- 자세한 옵션은 `ctm write -h`, `ctm spec -h`, `ctm task -h`에서 확인합니다.
