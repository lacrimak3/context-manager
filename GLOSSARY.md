# Context Manager

OKF(Open Knowledge Format) v0.3 지식 번들과 별개의 작업·스킬을 한 홈 폴더에서 관리하는 도구다.

## Language

**Home / 홈**:
OKF 지식 번들(`knowledge/`), 작업(`tasks/`), 스킬(`skills/`)이 들어 있는 Git 저장소다.

**Knowledge bundle / 지식 번들**:
`<홈>/knowledge/` 아래에 모인 표준 OKF v0.3 디렉터리 트리다. `index.md`, `log.md`, 공용 지식, 워크스페이스별 지식을 포함한다.

**Workspace / 워크스페이스**:
에이전트가 하나의 작업 맥락으로 다루는 단위다. 여러 에이전트가 같은 워크스페이스를 함께 쓸 수 있다.
_Avoid_: Project, 프로젝트

**Shared / 공용**:
여러 워크스페이스에서 함께 쓰는 지식(`knowledge/shared/`)이다.

**Scope / 범위**:
명령이 다루는 워크스페이스와 공용의 집합이다. 조회 명령에 워크스페이스 하나를 주면 공용도 포함한다.

**Concept / 지식 문서**:
OKF v0.3 규격(`type` 필수)을 따르는 Markdown 지식 파일이다. 상대 링크로 다른 지식 문서와 연결된다.

**Trust tier / 신뢰 등급**:
OKF v0.3 규칙(`verified[].at >= generated.at`)으로 계산되는 문서 신뢰 상태다. `unverified`, `machine-confirmed`, `human-reviewed` 세 단계이며, 검증 이후 수정되면 자동 강등(`demoted`)된다.

**Task / 작업**:
지식 번들과 별개로 `<홈>/tasks/<워크스페이스>/`에 두는 진행 중 작업 상태 문서다. 끝나면 지운다.

**Skill library / 스킬 보관소**:
지식 번들과 별개로 `<홈>/skills/`에 출처별 묶음으로 보관하는 스킬 전체다. 켠 스킬만 에이전트에게 노출된다.
