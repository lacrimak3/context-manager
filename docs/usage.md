# CTM 사용법

## 처음 설정

`go install ./cmd/ctm`으로 설치한 뒤, 사용 중인 코딩 에이전트에게 아래 두 가지를 시킵니다.

1. 처음 한 번: "`ctm setup global` 실행해서 설정해 줘"
2. 사용할 프로젝트 폴더에서: "`ctm setup workspace` 실행해서 이 프로젝트 연결해 줘"

연결이 끝난 뒤 프로젝트 폴더에서 `ctm start`를 실행해 해당 프로젝트 안내가 나오면 준비된 것입니다. 연결된 폴더 목록을 보거나 해제할 때는 `ctm bind ls`, `ctm bind rm`을 씁니다.

## 서버 실행과 웹 화면

`ctm`은 기기마다 하나의 상주 서버(`ctm server`)로 로컬 홈, 웹 화면, 원격 홈 연결, 외부 공유를 함께 관리합니다.

- **자동 기동**: `ctm start`, `ctm read`, `ctm web`, `ctm pair` 등 어떤 명령을 실행하든 서버가 꺼져 있으면 자동으로 백그라운드에서 실행됩니다.
- **직접 실행·관리**: 포그라운드 실행은 `ctm server`, 백그라운드 시작은 `ctm server start`, 상태 확인은 `ctm server status`, 종료는 `ctm server stop`을 사용합니다.
- **웹 화면 열기**: `ctm web`을 실행하면 서버가 제공하는 웹 주소(기본 `http://127.0.0.1:7420`)를 출력합니다.

## 원격 홈 연결 및 전환

로컬 홈 외에 원격 기기의 홈을 함께 쓸 수 있습니다.

- **페어링 연결**: 원격 기기에서 `ctm pair`(임시 권한은 `--temp`)로 1회용 페어링 키를 발급한 뒤, 로컬 `ctm web` 주소의 사이드바 상단 홈 전환기 → **홈 연결** → **페어링** 탭에 키를 입력합니다.
- **SSH 연결**: SSH 접속이 가능한 원격 기기에 `ctm`을 설치한 뒤, **홈 연결** → **SSH** 탭에서 호스트를 선택하거나 직접 입력합니다.
- **홈·기기 관리**: 기본 홈 지정, 연결된 영구·임시 기기 확인 및 즉시 끊기, 새 페어링 키 발급은 **홈·기기 관리** 화면에서 처리합니다.
- **CLI 지정**: 특정 홈을 지정할 때는 `-S <홈>`(또는 `CTM_HOST`)을 붙입니다. 명시하지 않으면 기본 홈 바인딩 → 다른 홈의 유일한 바인딩 → 기본 홈 순으로 자동 해석됩니다.

## 문서 관리

모든 문서는 `knowledge/` 아래 일반 마크다운 문서로 저장됩니다. `ctm write`, `ctm read`, `ctm ls`, `ctm search`, `ctm verify`, `ctm deprecate`, `ctm rm`으로 모든 종류의 문서를 똑같이 다룹니다.

- **시작 문서 만들기**: 프로젝트에서 매번 먼저 볼 핵심 규칙과 문서 링크를 `start.md`에 정리해 두면 `ctm start`가 함께 출력합니다.
- **공용 문서 나누기**: 여러 프로젝트에서 공통으로 쓰는 규칙은 `shared`에 둡니다.
- **공통 필터와 검색**: `ctm ls`와 `ctm search`는 `--type`, `--status`, `--tag`, `--meta key=value` 필터를 지원합니다. 검색창에서는 `type:`, `status:`, `#tag`, `trust:`, `[key]`, `[key:value]` 인라인 문법을 함께 쓸 수 있습니다.
- **확인 상태 관리**: 에이전트가 쓰거나 고친 문서는 미확인 상태로 남습니다. 검토 후 `ctm verify --by human`으로 확인 기록을 남기면 확인됨으로 바뀌고, 나중에 수정되면 자동으로 강등(`demoted`)됩니다.
- **원문 저장**: `--raw --file`로 프론트매터가 포함된 마크다운 전체를 그대로 저장할 수 있습니다. 알 수 없는 YAML 필드는 보존됩니다.

## 스펙과 작업 (플러그인)

스펙(`type: spec`)과 작업(`type: task`)도 `knowledge/` 아래 일반 마크다운 문서로 작성하며, 기본 플러그인이 작성 가이드, 읽기 요약, 쓰기 직전 검사, 전체 검증을 제공합니다.

1. `ctm spec -h`, `ctm task -h`, `ctm spec guide`, `ctm task guide`로 규약과 작성 기준을 확인합니다.
2. `ctm write --type spec` 또는 `ctm write --type task --meta x-spec=<슬러그> --meta x-covers=R1`으로 작성합니다.
3. `ctm read`로 커버리지·미해결 `Q`·체크리스트·의존 현황을 확인하고, `ctm task next`로 다음 착수할 프론티어 작업을 찾습니다.
4. `status: done` 저장 시 미완료 항목이 있으면 플러그인 쓰기 검사가 저장을 차단합니다.
5. `ctm validate --drift`로 깨진 링크, 만료·강등, 목차 불일치, 스펙/작업 참조 오류, 순환 의존을 점검합니다.

## 스킬 관리 및 동기화

- `ctm skill add <owner>/<repo>`로 외부 스킬 저장소를 받아 둡니다.
- `ctm skill on` / `ctm skill off`로 활성 상태를 변경하고, `ctm skill sync`(또는 웹 **이 기기에 동기화**)로 이 기기의 에이전트 폴더에 복사 배치합니다.
- `ctm skill update`로 변경 사항을 확인하고, `ctm skill new`로 내 스킬을 만들거나 `ctm skill fork`로 복사해 고쳐 쓸 수 있습니다.

현재 로컬 홈 경로는 `ctm info`로 확인할 수 있으며, 다른 로컬 홈 폴더를 쓰려면 `CTM_HOME` 환경 변수나 `--home` 옵션을 지정합니다.
