# ctm

ctm은 코딩 에이전트(Claude Code, Codex, Cursor 등)를 위해 **OKF(Open Knowledge Format) v0.3 지식 번들**, **진행 중인 스펙과 작업**, **스킬 보관소**를 한 홈 폴더에서 관리하는 순수 Go 명령줄 도구입니다. 단일 실행 파일에 CLI, 인메모리 BM25 검색, 내장 stdio MCP 서버, 웹 뷰어가 모두 포함돼 있습니다.

## 구조

지식(OKF 번들), 스펙, 작업, 스킬은 한 홈 폴더(Git 저장소) 안에 서로 분리되어 놓입니다. 지식·스펙·작업 문서는 모두 OKF v0.3 형식(`type` 필수)을 따릅니다.

```text
<홈>/
  knowledge/                 표준 OKF v0.3 지식 번들 (단일 통합 저장소)
    index.md                 번들 루트 목차 (okf_version: "0.3")
    log.md                   최신순 변경·검증 이력 (ISO 8601)
    shared/                  공용 지식 (하위 index.md + 개념 문서 + 에셋)
    workspaces/<이름>/        워크스페이스별 지식 (하위 index.md + 개념 문서 + 에셋)
  specs/<이름>/<슬러그>/      진행 중인 변화의 스펙 (spec.md + 보조 문서)
  tasks/<이름>/              의존성·체크리스트 기반 실행 작업 및 세션 핸드오프
  skills/                    스킬 보관소
```

- **OKF v0.3 네이티브 지식 번들**: 모든 지식은 YAML 1.2 프론트매터(`type` 필수, `title`, `description`, `tags`, `sources`, `generated`, `verified`, `status`, `stale_after`, `superseded_by`)를 가진 Markdown 파일이며, `/` 시작 절대경로(상대경로도 지원) 마크다운 링크로 지식 그래프를 이룹니다. 알 수 없는 키와 `x-*` 확장 필드는 그대로 보존됩니다.
- **신뢰 등급과 자동 강등**: `verified[].at >= generated.at` 규칙에 따라 `unverified` → `machine-confirmed` → `human-reviewed` 등급이 자동 계산됩니다. 검증된 지식이나 승인된 스펙을 에이전트가 수정하면 신뢰 등급이 자동으로 내려가므로, 확인된 내용이 조용히 덮이지 않습니다.
- **로컬 BM25 검색 + 내장 MCP 서버**: 외부 DB나 임베딩 API 없이 인메모리 BM25로 검색하며, `ctm mcp`로 에이전트에 바로 연결합니다.
- **규격·드리프트 검사**: `ctm validate --drift`가 YAML·`index.md`·`log.md` 규격, 깨진 문서 링크, `stale_after` 만료, 신뢰 등급 강등, 원본 근거 파일 변경, 스펙 ID·작업 의존성 순환과 깨진 참조를 한 번에 찾습니다.
- **스펙과 작업은 지식과 분리**: 진행 중 변화의 명세(`ctm spec`)와 실행 작업(`ctm task`)은 `knowledge/` 밖에서 OKF v0.3 형식으로 관리하고, 완료 시 참조가 끝나면 자동 정리됩니다. 스킬 보관소(`ctm skill`)도 독립적으로 관리됩니다.

## 설치

Go와 Git이 필요합니다.

```sh
git clone https://github.com/lacrimak3/context-manager.git
cd context-manager
go install ./cmd/ctm
```

## 시작하기

```sh
ctm setup global                                                        # 에이전트 전역 연동 안내 (훅 또는 전역 진입 문서)
ctm bind set my-workspace                                               # 현재 폴더를 워크스페이스에 바인딩 (또는 ctm setup workspace)
ctm start                                                               # 바인딩된 워크스페이스 진입 문서와 사용 안내
ctm write --scope my-workspace staging.md --type runbook \
  --description "staging 초기화 시각" --source "docs/ops.md" \
  --body "staging DB는 매일 03:00에 초기화된다."
ctm search --scope my-workspace "staging 초기화"                         # 인메모리 BM25 검색
ctm read --scope my-workspace staging.md                                # 본문과 신뢰 등급·링크 읽기
ctm verify --scope my-workspace staging.md --by human:reviewer --reason "확인" # human-reviewed 검증 기록
ctm validate --drift                                                    # OKF v0.3 규격 및 드리프트 검사
ctm mcp                                                                 # stdio MCP 서버 실행
ctm web                                                                 # 웹 화면 (http://127.0.0.1:7420)
```

## 문서

- [사용법](docs/usage.md): OKF 지식 번들, 신뢰 등급, MCP, 작업, 스킬 관리
- [개발 문서](docs/development.md): 빌드, 검사, 코드 구조
- [용어](GLOSSARY.md)

명령의 문법과 옵션은 `ctm -h`와 `ctm <명령어> -h`로 확인합니다.
