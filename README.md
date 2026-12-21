# ctm

ctm은 코딩 에이전트(Claude Code, Codex, Cursor 등)를 위해 **순수 마크다운 문서 저장소**, **OKF(Open Knowledge Format) v0.3 규약 계층**, **도메인 플러그인(Go·웹)**, **스킬 보관소**를 한 홈 폴더에서 관리하는 순수 Go 명령줄 도구입니다. 단일 실행 파일에 CLI, 인메모리 BM25 검색, 웹 뷰어가 모두 포함돼 있습니다.

## 구조

모든 문서는 `knowledge/` 단일 레이어 아래 일반 마크다운 문서로 저장됩니다. 스펙(`type: spec`)과 작업(`type: task`)은 전용 폴더나 CRUD 없이 기본 플러그인(`internal/plugins/spec`, `internal/plugins/task`)으로 해석·검증됩니다.

```text
<홈>/
  knowledge/                 단일 마크다운 문서 트리 (OKF v0.3 규약 적용)
    index.md                 루트 목차 (okf_version: "0.3")
    shared/                  공용 문서
    workspaces/<이름>/        워크스페이스별 문서 (지식·스펙·작업 자유 배치)
  skills/                    스킬 보관소
```

- **3단 코어 분리**:
  - `internal/store`: 순수 마크다운 파일 I/O, 알 수 없는 YAML 필드 무손실 보존, 링크 추출, 범용 프론트매터 필터링(`--meta`, `[key]`, `[key:val]`), Git 커밋·이력·3-way 병합
  - `internal/okf`: OKF v0.3 표준 필드, 신뢰 등급(`unverified` → `machine-confirmed` → `human-reviewed`, 자동 강등 `demoted`, 만료 `stale`), `index.md` 동기화, 기본 검증
  - `internal/core`: 문서·스킬·바인딩 파사드와 플러그인 레지스트리(`Plugin`, `WriteChecker`, `WebPlugin`)
- **도메인 플러그인 확장**: 플러그인이 문서 매칭(`Match`), 작성 가이드(`ctm <플러그인> guide`), 읽기 요약(`Inspect`), 규칙 검증(`Validate`), 저장 직전 검사(`CheckWrite`), 최소 CLI 확장(`ctm task next`), 웹 API/UI 슬롯(`web/src/plugins/`)을 제공합니다.
- **로컬 BM25 검색 + 웹 뷰어**: 외부 DB 없이 인메모리 BM25와 공통 필터(`--type`, `--status`, `--tag`, `--meta`)로 검색하고, `ctm web`으로 탐색·편집합니다.

## 설치

Go와 Git이 필요합니다.

```sh
git clone https://github.com/lacrimak3/context-manager.git
cd context-manager
go install ./cmd/ctm
```

## 시작하기

```sh
ctm setup global                                                        # 에이전트 전역 연동 안내
ctm bind set my-workspace                                               # 현재 폴더를 워크스페이스에 바인딩
ctm start                                                               # 워크스페이스 진입 문서와 필수 지침
ctm write --scope my-workspace staging.md --type runbook \
  --description "staging 초기화 시각" --source "docs/ops.md" \
  --body "staging DB는 매일 03:00에 초기화된다."
ctm ls --scope my-workspace --type task --meta x-spec=auth -R           # 공통 프론트매터 필터 목록
ctm search --scope my-workspace "[x-spec:auth] 초기화"                    # 인메모리 BM25 + 메타 검색
ctm read --scope my-workspace specs/auth/spec.md                        # 본문 + 플러그인 요약(Inspect)
ctm spec -h                                                             # 스펙 속성·사용법·검사 규칙
ctm spec guide                                                          # 스펙 작성 기준과 예시
ctm task guide                                                          # 작업 분할 및 작성 기준과 예시
ctm task next --scope my-workspace                                      # 프론티어 작업 조회
ctm validate --drift                                                    # OKF + 플러그인 규칙 검사
ctm web                                                                 # 웹 화면 (http://127.0.0.1:7420)
```

## 문서

- [사용법](docs/usage.md): 초기 설정, 문서·플러그인·스킬 사용 흐름, 웹 뷰어
- [개발 문서](docs/development.md): 빌드, 3단 아키텍처, 경계 규칙, 웹 API 규약
- [용어](GLOSSARY.md)

명령의 문법과 옵션은 `ctm -h`와 `ctm <명령어> -h`로 확인합니다.
