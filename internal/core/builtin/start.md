필수 지침
- 작업·응답 전에 관련 지식이 있는지 먼저 확인한다. `ctm read index.md`(공용은 `--scope shared`)로 목차를 보거나 `ctm ls`·`ctm search`로 찾고 `ctm read`로 읽어 따른다.
- 스펙·작업은 진행 중인 변경 명세나 이어갈 작업이 필요할 때만 다룬다(`ctm spec -h`, `ctm task -h`).
- 연관·대체 문서 확인은 `ctm search --expand-hops 1`, 사실 일괄 정정은 `ctm correct -h`(`ctm correct guide`), 중복 병합은 `ctm dedup -h`, 세션 마무리 지식 정리는 `ctm distill`을 사용한다.
- 세부 명령과 옵션은 `ctm -h`, `ctm <명령> -h`로 확인한다.
