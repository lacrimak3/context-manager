# Context Manager

순수 마크다운 문서 저장소, OKF(Open Knowledge Format) v0.3 규약 계층, 도메인 플러그인(Go·웹), 스킬 보관소를 한 홈 폴더에서 관리하는 도구다.

## Language

**Home / 홈**:
문서 번들(`knowledge/`)과 스킬(`skills/`)이 들어 있는 Git 저장소다.

**Knowledge bundle / 문서 번들**:
`<홈>/knowledge/` 아래에 모인 단일 마크다운 문서 트리다. `index.md`, 공용 문서, 워크스페이스별 문서를 포함한다.

**Workspace / 워크스페이스**:
에이전트가 하나의 작업 맥락으로 다루는 단위다. 여러 에이전트가 같은 워크스페이스를 함께 쓸 수 있다.
_Avoid_: Project, 프로젝트

**Shared / 공용**:
여러 워크스페이스에서 함께 쓰는 문서(`knowledge/shared/`)이다.

**Scope / 범위**:
명령이 다루는 워크스페이스와 공용의 집합이다. 조회 명령에 워크스페이스 하나를 주면 공용도 포함한다.

**Document / 문서**:
`knowledge/` 아래의 Markdown 파일이다. 프론트매터의 알 수 없는 필드를 손실 없이 보존하며, `/` 시작 절대경로(상대경로도 지원) 마크다운 링크로 다른 문서와 연결된다.

**OKF layer / OKF 규약 계층**:
표준 필드(`type`, `description`, `tags`, `status`, `generated`, `verified`, `sources`, `stale_after`, `superseded_by`), 신뢰 등급, `index.md` 동기화, 기본 검증을 담당하는 규약 계층(`internal/okf`)이다.

**Trust tier / 신뢰 등급**:
OKF v0.3 규칙(`verified[].at >= generated.at`)으로 계산되는 문서 신뢰 상태다. `unverified`, `machine-confirmed`, `human-reviewed` 세 단계이며, 검증 이후 수정되면 자동 강등(`demoted`)된다.

**Plugin / 플러그인**:
코어가 특정 도메인 타입에 의존하지 않도록 문서 해석(`Inspect`), 작성 가이드(`Guide`), 검증(`Validate`), 쓰기 직전 검사(`CheckWrite`), 최소 CLI 확장, 웹 API/UI 확장을 제공하는 모듈이다.

**Spec / 스펙**:
`spec` 플러그인이 해석하는 `type: spec` 일반 마크다운 문서다. 의도, ID가 붙은 요구사항(`US`/`R`)·설계 결정(`D`)·미정 사항(`Q`), 검증 기준을 담으며 연결된 `task` 문서에서 커버리지와 작업 현황을 집계한다.

**Task / 작업**:
`task` 플러그인이 해석하는 `type: task` 일반 마크다운 문서다. `x-spec`, `x-covers`, `x-depends-on`, `## 완료 조건` 체크리스트, 세션 핸드오프를 담는다.

**Frontier / 프론티어**:
선행 작업(`x-depends-on`)이 모두 `done`이고 아무도 선점하지 않은(`x-owner` 없음) `todo` 작업 집합이다.

**Skill library / 스킬 보관소**:
문서 번들과 별개로 `<홈>/skills/`에 출처별 묶음으로 보관하는 스킬 전체다. 켠 스킬만 에이전트에게 노출된다.
