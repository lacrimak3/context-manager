# CTM 사용법

명령의 문법과 옵션은 `ctm <명령어> -h` 또는 웹의 도움말에서 확인합니다. 이 문서는 무엇이 어디에 놓이고 누가 바꾸는지를 설명합니다.

## 기억 홈

`ctm info`가 기억 홈의 위치를 보여줍니다. 기본 위치는 `~/.ctm/home`이고 `CTM_HOME` 또는 `--home`으로 바꿉니다. Git이 설치돼 있어야 합니다.

```
<홈>/
  shared/notes, shared/memos          여러 워크스페이스가 함께 쓰는 기억
  workspaces/<이름>/notes             노트: 승인된 지식
  workspaces/<이름>/memos             메모: 확인되지 않은 기록
  workspaces/<이름>/tasks             작업: 진행 중인 일의 현재 상태
  skills/own                          내 스킬
  skills/vendor/<묶음>                받아 온 스킬
```

홈은 Git 저장소입니다. 커밋된 내용이 승인된 내용이고, `git log`로 이력을 봅니다. 원격 저장소를 연결해 백업하거나 다른 컴퓨터로 옮길 수 있습니다. 받아 온 스킬은 홈 저장소에 포함되지 않고 주소만 기록되며, 다른 컴퓨터에서는 `ctm skill update`가 다시 받습니다.

## 세 종류의 문서

| 종류 | 누가 바꾸나 | 언제 읽히나 |
| --- | --- | --- |
| 작업 | 맡은 에이전트가 `ctm task`로 자유롭게 | 세션을 시작할 때 |
| 메모 | 에이전트가 `ctm memo`로 추가만 | 검색했을 때 |
| 노트 | 정리 결과가 검토에서 승인됐을 때만 | `ctm start`의 색인에 한 줄씩, 본문은 필요할 때 |

노트, 메모, 내 스킬의 파일이 승인된 내용과 달라지면 그 변경은 검토 대기가 됩니다. 승인 전에는 `ctm start`, `ctm search`, `ctm read`가 승인된 내용만 보여줍니다.

## 에이전트의 하루

에이전트는 세션마다 `ctm start`를 실행합니다. 출력 끝에 기억 사용법이 함께 나오므로 별도의 스킬이나 긴 지침이 필요 없습니다.

```sh
ctm start --scope my-workspace                      # 작업, 노트 색인, 정리·검토 필요 여부, 사용법
ctm task next --scope my-workspace                  # 이어갈 작업 읽기
ctm search --scope my-workspace "staging 초기화"     # 낱말로 찾기 (공용 포함)
ctm read workspaces/my-workspace/notes/staging.md   # 읽기. 읽은 사실이 기록됩니다
ctm memo --scope my-workspace --source "근거" "사실"  # 남기기
ctm task update --scope my-workspace t3f9a2 --current "지금 상황" --next "다음 행동"
ctm task done --scope my-workspace t3f9a2           # 끝난 작업 지우기
```

`--scope`는 `CTM_SCOPE`로 대신할 수 있습니다. 조회 명령에 워크스페이스 하나를 주면 공용 기억도 함께 봅니다. 검색은 띄어 쓴 낱말이 들어 있는지로 찾으므로 조사와 어미를 뺀 낱말이 잘 맞습니다.

## 정리와 검토

메모가 10개 이상 쌓이거나, 다시 읽힌 메모가 3개 이상이거나, 2주 넘은 메모가 있으면 `ctm start`가 정리를 안내합니다. 에이전트는 하던 일을 마친 뒤 서브에이전트에게 맡깁니다.

1. 정리하는 에이전트가 `ctm tidy start`로 메모와 노트 목록, 정리 방법을 받습니다. 다시 읽힌 메모가 앞에 나오고, 지난 검토에서 되돌려진 변경과 그 이유도 함께 나옵니다.
2. 메모마다 노트로 올리거나(`promoted`), 버리거나(`dropped`), 그대로 둡니다(`kept`). 올릴 때는 노트 파일을 직접 고치거나 새로 만듭니다.
3. `ctm tidy finish`가 결과를 검사합니다. 노트에는 `description`, `source`, `verified` 속성이 있어야 하고 100줄을 넘을 수 없습니다. 노트와 메모를 합친 본문 줄 수가 정리 전보다 늘면 통과하지 못합니다.
4. 정리에 참여하지 않은 에이전트가 `ctm review start`로 변경 내용과 검토 방법을 받고, 근거와 대조해 승인하거나 이유를 적어 되돌립니다. 노트 변경을 되돌리면 그 노트로 올린 메모도 함께 돌아옵니다.

```sh
ctm review                                    # 기다리는 변경 목록
ctm review start --scope my-workspace         # 변경 내용과 검토 방법
ctm review approve <경로>... --reason "확인한 것"
ctm review reject <경로>... --reason "문제"
ctm review log                                # 지난 결정과 이유
ctm review show --decision <ID>               # 그 결정이 바꾼 내용
ctm review undo <ID>                          # 결정 번복
```

정리한 세션과 검토하는 세션이 다른지는 ctm이 확인하지 못합니다. 명령 출력이 서브에이전트에게 맡기라고 안내할 뿐입니다. 대신 모든 결정이 이유와 함께 기억 홈의 Git 이력에 남습니다. `ctm web`의 검토 화면에 최근 결정이 보이고, 승인을 번복하면 그 변경이 다시 빠지며 되돌림을 번복하면 되돌렸던 변경이 반영됩니다. 웹 화면에서 문서를 직접 고치거나 지운 것은 검토 없이 바로 반영됩니다.

## 작업

작업 문서는 목표, 완료 조건, 현재 상황, 다음 행동으로 이루어집니다. 각 항목은 갱신할 때 이전 내용을 대체합니다. 상태는 `todo`, `doing`, `blocked`, `review`이고 끝난 작업은 `ctm task done`으로 지웁니다. 여러 에이전트가 일을 나눌 때는 작업마다 `--owner`를 정하고, `ctm task next --owner <이름>`으로 자기 작업만 고릅니다.

## 스킬

스킬은 출처별 묶음으로 보관하고, 켠 스킬만 에이전트의 스킬 폴더(`~/.agents/skills`, `~/.claude/skills`, `~/.gemini/config/skills`)에 링크로 노출합니다.

```sh
ctm skill add <owner>/<repo>               # GitHub 저장소를 묶음으로 받기. Git 주소도 됩니다
ctm skill ls                               # 묶음별 스킬과 켜짐 여부
ctm skill on <묶음>/<스킬>                  # 켜기. "묶음/*"로 묶음 전체
ctm skill off <스킬>
ctm skill update                           # 새 버전 확인
ctm review show --skill <묶음>              # 새 버전의 변경 내용
ctm skill update <묶음> --apply             # 반영 (--skip 건너뛰기, --restore 직접 수정 되돌리기)
ctm skill new deploy --description "..."    # 내 스킬 만들기
ctm skill fork <묶음>/<스킬>                # 받아 온 스킬을 내 스킬로 복사해 고쳐 쓰기
```

스킬 폴더에 같은 이름의 폴더가 이미 있으면 켜지지 않습니다. `ctm skill on --replace`는 그 폴더를 홈의 보관 위치로 옮기고 켭니다. 받아 온 묶음의 이름은 `<owner>-<repo>`이고 `--name`으로 바꿉니다.

`ctm web`의 스킬 화면에서는 묶음과 폴더를 눌러 들어가 스킬 파일을 읽고, 스킬마다 켜고 끕니다. 내 스킬은 폴더를 만들어 나누고 옮길 수 있으며, 옮긴 스킬은 이름과 켜짐 상태가 그대로입니다. 받아 온 묶음은 받은 그대로 두므로 옮기지 않고, 고쳐 쓰거나 다른 곳에 두려면 내 스킬로 복사합니다.

스킬을 받거나 켜면 에이전트가 쓰는 스킬이 바뀌므로, 에이전트는 사용자가 요청했을 때만 합니다. 에이전트가 내 스킬의 파일을 고치면 그 변경도 검토 대기가 됩니다.
