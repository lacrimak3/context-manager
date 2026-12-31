# ctm

ctm은 코딩 에이전트를 위해 마크다운 문서 저장소, OKF v0.3 규약 계층, 도메인 플러그인, 스킬 보관소를 단일 Go 실행 파일로 관리하는 크로스플랫폼 도구입니다. Linux와 Windows에서 실행되며 로컬·원격 홈(`tailcat` 페어링, SSH)을 CLI와 웹 화면(`ctm web`)으로 다룹니다.

## 구조

모든 문서는 `knowledge/` 아래 일반 마크다운 문서로 저장됩니다. 스펙(`type: spec`)과 작업(`type: task`)은 기본 플러그인(`internal/plugins/spec`, `internal/plugins/task`)으로 해석·검증됩니다.

```text
<홈>/
  knowledge/                 마크다운 문서 트리 (OKF v0.3)
    index.md                 루트 목차 (okf_version: "0.3")
    shared/                  공용 문서
    workspaces/<이름>/        워크스페이스별 문서
  skills/                    스킬 보관소
```

- 기기마다 하나의 상주 서버(`ctm server`)가 로컬 홈, 웹 화면, 원격 홈 연결 풀, 외부 공유(`tailcat`)를 함께 관리합니다.
- 모든 `ctm` CLI 명령과 SSH 원격 연결은 `ctm server`를 통해 동작하며, 서버가 꺼져 있으면 자동으로 기동합니다.
- 문서 이력과 3-way 병합은 `.ctm/` 내장 리비전 저장소가 담당하며, `.ctm/`이 유실돼도 `knowledge/` 마크다운 원본은 유지됩니다.
- 호스트는 활성 스킬 원본을 보관하고, 클라이언트는 `ctm skill sync` 또는 웹 화면으로 필요한 스킬만 에이전트 폴더에 복사합니다.

## 설치

Go가 필요합니다.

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
ctm write --scope my-workspace staging.md --by agent:codex --type runbook \
  --description "staging 초기화 시각" --source "docs/ops.md" \
  --body "staging DB는 매일 03:00에 초기화된다."
ctm ls --scope my-workspace --type task --meta x-spec=auth -R           # 공통 프론트매터 필터 목록
ctm search --scope my-workspace "[x-spec:auth] 초기화"                    # 검색 + 메타 필터
ctm search --scope my-workspace --expand-hops 1 "초기화"                 # 1-hop 관계 그래프 확장 검색
ctm read --scope my-workspace specs/auth/spec.md                        # 본문 + 플러그인 요약(Inspect)
ctm task next --scope my-workspace                                      # 프론티어 작업 조회
ctm validate --drift --mentions                                         # OKF + 드리프트·미링크 언급 검사
ctm correct --stale "구 API v1" --replacement "신 API v2" --target api.md # 사실 일괄 정정 미리보기 (--apply --by 반영)
ctm dedup shared/auth.md workspaces/my-workspace/auth.md                # 중복 문서 병합·역링크 재작성 (--apply --by 반영)
ctm distill                                                             # 세션 작업 내용 정리 절차 가이드
ctm curate                                                              # 주기적 지식 성찰·정비 절차 가이드
ctm skill sync                                                          # 활성 스킬을 이 기기에 복사 동기화
ctm server                                                              # 상주 서버 실행 (CLI 실행 시 자동 기동)
ctm server status                                                       # 서버·웹·공유 상태 확인
ctm pair                                                                # 1회용 페어링 키 발급 (--temp 임시)
ctm web                                                                 # 서버 웹 화면 주소 출력 (http://127.0.0.1:7420)
```

## 문서

- [사용법](docs/usage.md): 초기 설정, 서버·원격 홈 연결, 문서·플러그인·스킬 사용 흐름, 웹 뷰어
- [개발 문서](docs/development.md): 빌드, 아키텍처, 경계 규칙, 웹 API 규약
- [용어](GLOSSARY.md)

명령의 문법과 옵션은 `ctm -h`와 `ctm <명령어> -h`로 확인합니다.
