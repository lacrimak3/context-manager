package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"ctm/internal/core"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func (a *app) specCommand() *cobra.Command {
	root := &cobra.Command{Use: "spec", Short: "진행 중인 변화의 스펙 문서 관리", Args: cobra.NoArgs,
		Long: "스펙 문서는 진행 중인 변화의 의도, 요구사항, 설계 결정, 미정 사항, 검증 기준을 OKF v0.3 형식(type: spec)으로 담습니다. 장기 지식(knowledge/)과 별개로 specs/<워크스페이스>/<슬러그>/spec.md에 둡니다.\n\n" +
			"- 작성 전 기준: 스펙을 만들기 전에 ctm spec guide로 전체 작성 기준·체크리스트·완성 예시를 확인합니다.\n" +
			"- 쓰기 밀도: 요구사항(R/US)은 한 줄 요약이 아니라 정상·경계·오류 조건을 하위 불릿으로 적고, 설계 결정(D)에는 이유를, 의도에는 범위 밖을, 검증 기준에는 실행 명령과 참고 테스트 패턴을 적습니다. 긴 본문은 --file -로 표준 입력에서 넘깁니다.\n" +
			"- 문서 링크: 문서 간 링크는 `/`로 시작하는 절대 경로로 적습니다(예: `[제목](/workspaces/<ws>/doc.md)`, `[공용](/shared/rules.md)`, `[스펙](/specs/<ws>/<slug>/spec.md)` 또는 `search`/`read` 경로 앞에 `/`를 붙인 `/knowledge/...`). 코드 파일 경로는 마크다운 링크 대신 백틱이나 `--source`에 적습니다.\n" +
			"- 확인: 미정 사항을 spec resolve로 해소한 뒤 검토를 거쳐 ctm verify <슬러그> --by agent:<이름>으로 확인 기록을 남길 수 있습니다. 확인된 스펙을 수정하면 확인 상태가 풀립니다.\n" +
			"- 나누기: task add --spec <슬러그> --covers R1로 단독 검증 가능한 수직 슬라이스 작업을 만듭니다. 작업 목록과 커버리지는 tasks/에서 자동 집계됩니다.\n" +
			"- 끝내기: 미해결 Q와 미완료 작업이 없어야 spec done으로 완료할 수 있습니다. 출력되는 설계 결정(D) 중 남길 내용은 ctm write로 지식에 기록합니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("spec add, update, resolve, list, show, done, rm, guide 중 하나를 지정하세요")
		}}
	const scopeUsage = "워크스페이스 이름 (기본: CTM_SCOPE 또는 현재 폴더 바인딩)"
	specFields := func(cmd *cobra.Command, update bool) func() (core.SpecInput, error) {
		flags := cmd.Flags()
		flags.String("description", "", "한 줄 요약")
		flags.String("status", "", "draft, active, deprecated")
		flags.String("by", "", "작성자 식별자 (기본: agent:ctm)")
		flags.Bool("verify", false, "작성과 동시에 확인 기록 남기기")
		flags.String("intent", "", "변화의 의도와 배경 (범위 밖 포함)")
		flags.StringArray("req", nil, "요구사항·유저 스토리·범위 밖 (정상·경계·오류 포함, ID 생략 시 R1.. 자동, 여러 번 지정)")
		flags.StringArray("decision", nil, "설계 결정과 이유 (ID 생략 시 D1.. 자동, 여러 번 지정)")
		flags.StringArray("question", nil, "미정 사항 (ID 생략 시 Q1.. 자동, 여러 번 지정)")
		flags.String("verification", "", "검증 기준 (실행 명령·외부 행동·기존 테스트 패턴)")
		flags.StringArray("source", nil, "참고 지식·근거 경로 (여러 번 지정)")
		flags.String("body", "", "마크다운 본문 전체")
		flags.String("file", "", "본문을 읽어 올 파일 경로 ('-'이면 표준 입력)")
		if update {
			flags.String("title", "", "스펙 제목")
			flags.String("base", "", "동시 수정 보호용 기준 커밋 (spec show·read 출력의 base)")
		}
		return func() (core.SpecInput, error) {
			in := core.SpecInput{}
			bodySet := false
			fileSet := false
			flags.Visit(func(f *pflag.Flag) {
				switch f.Name {
				case "title":
					if update {
						v, _ := flags.GetString("title")
						in.Title = core.Some(v)
					}
				case "description":
					v, _ := flags.GetString("description")
					in.Description = core.Some(v)
				case "status":
					v, _ := flags.GetString("status")
					in.Status = core.Some(v)
				case "by":
					in.By, _ = flags.GetString("by")
				case "verify":
					in.Verify, _ = flags.GetBool("verify")
				case "base":
					if update {
						in.Base, _ = flags.GetString("base")
					}
				case "intent":
					v, _ := flags.GetString("intent")
					in.Intent = core.Some(v)
				case "verification":
					v, _ := flags.GetString("verification")
					in.Verification = core.Some(v)
				case "req":
					v, _ := flags.GetStringArray("req")
					in.Requirements = core.Some(v)
				case "decision":
					v, _ := flags.GetStringArray("decision")
					in.Decisions = core.Some(v)
				case "question":
					v, _ := flags.GetStringArray("question")
					in.Questions = core.Some(v)
				case "source":
					raw, _ := flags.GetStringArray("source")
					refs := make([]core.SourceRef, 0, len(raw))
					for _, s := range raw {
						if trimmed := strings.TrimSpace(s); trimmed != "" {
							refs = append(refs, core.SourceRef{Resource: trimmed})
						}
					}
					in.Sources = core.Some(refs)
				case "body":
					bodySet = true
					v, _ := flags.GetString("body")
					in.Body = core.Some(v)
				case "file":
					fileSet = true
				}
			})
			if bodySet && fileSet {
				return in, fmt.Errorf("--body와 --file은 함께 지정할 수 없습니다")
			}
			if fileSet {
				filePath, _ := flags.GetString("file")
				var raw []byte
				var err error
				if filePath == "-" {
					raw, err = io.ReadAll(cmd.InOrStdin())
				} else {
					raw, err = os.ReadFile(filePath)
				}
				if err != nil {
					return in, run(err)
				}
				in.Body = core.Some(string(raw))
			}
			return in, nil
		}
	}
	add := &cobra.Command{Use: "add SLUG TITLE", Short: "스펙 만들기", Args: cobra.ExactArgs(2),
		Long: "새 세션이 스펙만 보고 구현·검증할 수 있는 밀도로 작성합니다. 작성 전에 ctm spec guide를 확인하세요.\n\n" +
			"- 의도에 범위 밖을 명시하고, 요구사항(R)에는 정상·경계·오류 조건을 함께 적습니다.\n" +
			"- 설계 결정(D)에는 선택 이유를, 검증 기준에는 실행 명령과 참고할 기존 테스트 패턴을 적습니다.\n" +
			"- 본문이 길면 heredoc과 --file -로 표준 입력에서 마크다운 전체를 넘기면 이스케이프 부담을 줄일 수 있습니다.",
		Example: "  cat <<'EOF' | ctm spec add --scope my-workspace webhook-auth \"웹훅 서명 검증\" --description \"HMAC-SHA256 서명과 타임스탬프 검증 도입\" --file -\n" +
			"  # 웹훅 서명 검증\n\n" +
			"  ## 의도\n" +
			"  외부 웹훅 위조 요청을 차단한다.\n" +
			"  - **범위 밖**: 관리자 UI, 결제사 추가\n\n" +
			"  ## 요구사항\n" +
			"  - **R1**: 요청 본문 원문과 시크릿의 HMAC-SHA256 서명과 ±5분 타임스탬프를 검증한다\n" +
			"    - 정상: 유효한 서명과 시간 범위 내 요청만 핸들러로 전달한다\n" +
			"    - 오류: 서명 불일치·헤더 누락·만료 요청은 401을 반환한다\n\n" +
			"  ## 설계 결정\n" +
			"  - **D1**: 서명 검증을 HTTP 미들웨어로 분리한다 (이유: 핸들러별 중복 방지)\n\n" +
			"  ## 미정 사항\n" +
			"  (없음)\n\n" +
			"  ## 검증 기준\n" +
			"  - 단위·통합 테스트 통과 (기존 패턴 참고: tests/webhook/signature.test.ts)\n" +
			"  EOF"}
	addInput := specFields(add, false)
	add.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		in, err := addInput()
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		spec, err := h.SpecAdd(id, args[0], args[1], in)
		if err != nil {
			return run(err)
		}
		a.line("%s  %s", spec.ID, spec.Path)
		return nil
	}
	update := &cobra.Command{Use: "update SLUG", Short: "스펙 상태와 내용 바꾸기", Args: cobra.ExactArgs(1),
		Long: "지정한 항목만 바뀌고 나머지는 유지됩니다. 승인된 스펙을 수정하면 확인 상태가 풀립니다. 작성 밀도 기준은 ctm spec guide에서 확인하고, 긴 본문은 --file -로 넘깁니다."}
	updateInput := specFields(update, true)
	update.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		in, err := updateInput()
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		spec, err := h.SpecUpdate(id, args[0], in)
		if err != nil {
			return run(err)
		}
		a.line("%s  %s", spec.ID, spec.Path)
		return nil
	}
	resolve := &cobra.Command{Use: "resolve SLUG QID [ANSWER]", Short: "스펙의 미정 사항 해소", Args: cobra.RangeArgs(2, 3),
		Example: `  ctm spec resolve --scope my-workspace raw-ingest Q1 ".gitignore 제외 확정"`}
	resolveBy := resolve.Flags().String("by", "", "작성자 식별자 (기본: agent:ctm)")
	resolve.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		answer := ""
		if len(args) == 3 {
			answer = args[2]
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		spec, err := h.SpecResolveQuestion(id, args[0], args[1], answer, *resolveBy)
		if err != nil {
			return run(err)
		}
		a.line("해소: %s %s (남은 미정 %d건)", spec.ID, args[1], len(spec.OpenQuestions))
		return nil
	}
	list := &cobra.Command{Use: "list", Short: "스펙 목록", Args: cobra.NoArgs}
	listAll := list.Flags().Bool("all", false, "완료·폐기 스펙 포함")
	listJSON := list.Flags().Bool("json", false, "JSON 결과 출력")
	list.RunE = func(cmd *cobra.Command, _ []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		specs, err := h.Specs(id, *listAll)
		if err != nil {
			return run(err)
		}
		return a.print(*listJSON, specs, func() {
			for _, spec := range specs {
				a.specLine(spec)
			}
			if len(specs) == 0 {
				a.line("스펙 없음")
			}
		})
	}
	show := &cobra.Command{Use: "show SLUG", Short: "스펙 문서와 작업 커버리지 보기", Args: cobra.ExactArgs(1)}
	showJSON := show.Flags().Bool("json", false, "JSON 결과 출력")
	show.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		spec, doc, tasks, err := h.SpecShow(id, args[0])
		if err != nil {
			return run(err)
		}
		return a.print(*showJSON, map[string]any{"spec": spec, "base": doc.Base, "content": doc.Source, "tasks": tasks}, func() {
			fmt.Fprint(a.out, doc.Source)
			if !strings.HasSuffix(doc.Source, "\n") {
				a.line("")
			}
			if doc.Base != "" {
				a.line("\n[spec · %s · %s · base: %s]", spec.Status, core.TrustBadge(spec.Trust, spec.Demoted, spec.Stale), doc.Base)
			} else {
				a.line("\n[spec · %s · %s]", spec.Status, core.TrustBadge(spec.Trust, spec.Demoted, spec.Stale))
			}
			if len(spec.Items) > 0 {
				a.line("\n요구사항 커버리지")
				hasReq := false
				for _, item := range spec.Items {
					if item.Kind != "R" && item.Kind != "US" {
						continue
					}
					hasReq = true
					covered := spec.Coverage[item.ID]
					if len(covered) == 0 {
						a.line("- %s: 미배정", item.ID)
					} else {
						a.line("- %s: %s", item.ID, strings.Join(covered, ", "))
					}
				}
				if !hasReq {
					a.line("- 없음")
				}
			}
			if len(tasks) > 0 {
				a.line("\n연결된 작업 (%d/%d 완료)", spec.TasksDone, spec.TasksTotal)
				for _, task := range tasks {
					a.taskLine(task)
				}
			}
		})
	}
	done := &cobra.Command{Use: "done SLUG", Short: "끝난 스펙 완료 처리", Args: cobra.ExactArgs(1),
		Long: "미해결 미정 사항(Q)과 미완료 작업이 없을 때만 완료할 수 있습니다. 스펙 상태를 done으로 전환하고 이력에 남깁니다."}
	done.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		res, err := h.SpecDone(id, args[0])
		if err != nil {
			return run(err)
		}
		a.line("완료: %s (%s)", res.Spec.Title, res.Spec.ID)
		if len(res.CleanedTasks) > 0 {
			a.line("정리된 작업: %d건", len(res.CleanedTasks))
		}
		if len(res.Decisions) > 0 {
			a.line("\n지식(knowledge/)으로 승격할 설계 결정을 확인하세요:")
			for _, d := range res.Decisions {
				a.line("- %s: %s", d.ID, d.Text)
			}
		}
		return nil
	}
	rm := &cobra.Command{Use: "rm SLUG", Short: "스펙 삭제", Args: cobra.ExactArgs(1)}
	rmReason := rm.Flags().String("reason", "", "삭제 이유")
	rm.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		spec, err := h.SpecRemove(id, args[0], *rmReason)
		if err != nil {
			return run(err)
		}
		a.line("삭제: %s (%s)", spec.Title, spec.ID)
		return nil
	}
	guide := &cobra.Command{Use: "guide", Short: "스펙 작성 기준과 예시 보기", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			text := core.Guide("spec-guide", "")
			fmt.Fprint(a.out, text)
			if !strings.HasSuffix(text, "\n") {
				a.line("")
			}
			return nil
		}}
	for _, cmd := range []*cobra.Command{add, update, resolve, list, show, done, rm} {
		cmd.Flags().String("scope", "", scopeUsage)
		root.AddCommand(cmd)
	}
	root.AddCommand(guide)
	return root
}

func (a *app) taskCommand() *cobra.Command {
	root := &cobra.Command{Use: "task", Short: "여러 세션에 걸친 작업을 기록하고 이어가기", Args: cobra.NoArgs,
		Long: "작업 문서는 OKF v0.3 형식(type: task)으로 진행 중인 실행 단위의 계약과 세션 핸드오프를 담습니다. 이어받는 세션이 이 문서만 읽고 시작할 수 있어야 합니다.\n\n" +
			"- 작성 전 기준: 작업을 만들거나 나눌 때 먼저 ctm task guide로 분할 점검·작성 밀도·완성 예시를 확인합니다.\n" +
			"- 나누기: 신선한 세션 1~2회 안에서 단독 검증 가능한 수직 슬라이스마다 add로 만듭니다. 선행 작업이 필요하면 --depends-on으로, 스펙에 속하면 --spec과 --covers(예: R1)로 연결합니다.\n" +
			"- 쓰기 밀도: 목표에는 달성 결과·적용 결정(D)·범위 밖을 적고, 완료 조건은 정상·경계·오류 3축의 검증 가능한 항목으로 적습니다. 현재 상황과 다음 행동에만 바로 열 진입 파일 경로, 참고 테스트 패턴, 구체 검증 명령을 적습니다.\n" +
			"- 이어가기: 사용자의 지시가 우선입니다. 지시가 없거나 이어가라고 했을 때 next로 내 진행 중 작업이나 프론티어(선행 완료·미선점) 작업을 읽고, 맡은 작업은 update --status doing --owner <내 이름>으로 표시합니다. owner가 다른 작업은 건드리지 않습니다.\n" +
			"- 넘기기: 실제 검증을 통과한 완료 조건만 check로 표시합니다. 멈추기 전에 --current와 --next를 갱신하고, 사용자 입력을 기다리면 --status waiting, 확인을 기다리면 --status review로 둡니다.\n" +
			"- 끝내기: 모든 완료 조건이 체크돼야 done으로 완료할 수 있습니다(미체크 항목이 있으면 차단). 진행하지 않기로 한 작업은 update --status deprecated로 닫습니다. done·deprecated 작업은 기본 목록에서는 숨겨집니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("task add, update, check, uncheck, list, show, next, done, guide 중 하나를 지정하세요")
		}}
	const scopeUsage = "워크스페이스 이름 (기본: CTM_SCOPE 또는 현재 폴더 바인딩)"
	fields := func(cmd *cobra.Command, update bool) func() core.TaskInput {
		flags := cmd.Flags()
		flags.String("description", "", "한 줄 요약")
		if update {
			flags.String("spec", "", "연결할 스펙 ID")
		} else {
			flags.String("spec", "", "연결할 스펙 ID (필수)")
		}
		flags.StringSlice("covers", nil, "다루는 스펙 항목 ID (예: R1,R3)")
		flags.StringSlice("depends-on", nil, "선행 작업 ID (다른 스펙 포함, 예: raw-storage-cli)")
		flags.String("goal", "", "목표와 범위 밖")
		flags.StringArray("done-when", nil, "완료 조건 체크리스트 (여러 번 지정)")
		flags.String("current", "", "지금 사실인 상황")
		flags.String("next", "", "다음 행동 (구체 파일 경로·명령 포함)")
		flags.String("owner", "", "맡은 에이전트 이름")
		flags.String("priority", "", "high, normal, low")
		flags.String("status", "", "todo, doing, waiting, review, deprecated")
		flags.String("by", "", "작성자 식별자 (기본: agent:ctm)")
		if update {
			flags.String("title", "", "작업 제목")
			flags.String("base", "", "동시 수정 보호용 기준 커밋 (task show·task next·read 출력의 base)")
		} else {
			flags.String("id", "", "작업 슬러그 ID (생략 시 제목에서 자동 생성)")
		}
		return func() core.TaskInput {
			in := core.TaskInput{}
			flags.Visit(func(f *pflag.Flag) {
				switch f.Name {
				case "id":
					if !update {
						v, _ := flags.GetString("id")
						in.ID = core.Some(v)
					}
				case "title":
					if update {
						v, _ := flags.GetString("title")
						in.Title = core.Some(v)
					}
				case "description":
					v, _ := flags.GetString("description")
					in.Description = core.Some(v)
				case "spec":
					v, _ := flags.GetString("spec")
					in.Spec = core.Some(v)
				case "by":
					in.By, _ = flags.GetString("by")
				case "base":
					if update {
						in.Base, _ = flags.GetString("base")
					}
				case "goal":
					v, _ := flags.GetString("goal")
					in.Goal = core.Some(v)
				case "current":
					v, _ := flags.GetString("current")
					in.Current = core.Some(v)
				case "next":
					v, _ := flags.GetString("next")
					in.Next = core.Some(v)
				case "owner":
					v, _ := flags.GetString("owner")
					in.Owner = core.Some(v)
				case "priority":
					v, _ := flags.GetString("priority")
					in.Priority = core.Some(v)
				case "status":
					v, _ := flags.GetString("status")
					in.Status = core.Some(v)
				case "covers":
					v, _ := flags.GetStringSlice("covers")
					in.Covers = core.Some(v)
				case "depends-on":
					v, _ := flags.GetStringSlice("depends-on")
					in.DependsOn = core.Some(v)
				case "done-when":
					v, _ := flags.GetStringArray("done-when")
					in.DoneWhen = core.Some(v)
				}
			})
			return in
		}
	}
	add := &cobra.Command{Use: "add TITLE", Short: "작업 만들기", Args: cobra.ExactArgs(1),
		Long: "새 세션이 작업 문서만 읽고 바로 구현·검증할 수 있는 밀도로 작성합니다. 작성 전에 ctm task guide를 확인하세요.\n\n" +
			"- 목표에는 달성 결과, 적용 결정(D), 범위 밖을 적고 파일 경로 나열은 피합니다.\n" +
			"- 완료 조건(--done-when)은 정상·경계·오류 3축과 실행할 검증 명령으로 적습니다.\n" +
			"- 다음 행동(--next)에는 바로 열 진입 파일 경로, 참고 테스트 패턴, 구체 검증 명령을 적습니다.\n" +
			"- --goal, --current, --next에는 여러 줄 마크다운(불릿·표·코드 블록)을 그대로 넣을 수 있습니다.",
		Example: "  ctm task add --scope my-workspace \"웹훅 서명 검증 미들웨어 구현\" --id webhook-signature --spec webhook-auth --covers R1 \\\n" +
			"    --goal \"HMAC-SHA256 서명과 ±5분 타임스탬프를 검증해 위조 요청을 차단한다. 적용 결정: D1. 범위 밖: 멱등 키 저장소\" \\\n" +
			"    --done-when \"유효한 서명과 ±5분 이내 요청은 원본 바이트를 다음 핸들러로 전달함\" \\\n" +
			"    --done-when \"키 로테이션 시 구·신 시크릿 모두 정상 통과함\" \\\n" +
			"    --done-when \"서명 불일치·헤더 누락·만료 요청은 401을 반환함\" \\\n" +
			"    --done-when \"npm test -- tests/webhook/signature.test.ts 통과\" \\\n" +
			"    --next \"src/http/middleware/auth.ts와 tests/webhook/signature.test.ts 패턴 확인 후 미들웨어 구현\""}
	addInput := fields(add, false)
	add.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		task, err := h.TaskAdd(id, args[0], addInput())
		if err != nil {
			return run(err)
		}
		a.line("%s  %s", task.ID, task.Path)
		return nil
	}
	update := &cobra.Command{Use: "update ID", Short: "작업의 상태와 내용 바꾸기", Args: cobra.ExactArgs(1),
		Long:    "지정한 항목만 바뀌고 나머지는 유지됩니다. 본문 항목은 그 절 전체를 대체하며, --goal·--current·--next에는 여러 줄 마크다운(불릿·표·코드 블록)을 넣을 수 있습니다. 완료 조건 체크는 check/uncheck를 사용하고, 작성 기준은 ctm task guide에서 확인하세요.",
		Example: `  ctm task update --scope my-workspace webhook-signature --status doing --current "서명 검증 미들웨어 구현 완료, 키 로테이션 테스트 남음" --next "tests/webhook/signature.test.ts에 키 로테이션 케이스 추가 후 npm test 실행"`}
	updateInput := fields(update, true)
	update.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		task, err := h.TaskUpdate(id, args[0], updateInput())
		if err != nil {
			return run(err)
		}
		a.line("%s  %s", task.ID, task.Path)
		return nil
	}
	checkCmd := func(use, short string, checked bool) *cobra.Command {
		cmd := &cobra.Command{Use: use + " ID INDEX...", Short: short, Args: cobra.MinimumNArgs(2),
			Example: fmt.Sprintf("  ctm task %s --scope my-workspace search-sort-tie 1 2", use)}
		by := cmd.Flags().String("by", "", "작성자 식별자 (기본: agent:ctm)")
		texts := cmd.Flags().StringArray("text", nil, "대조할 완료 조건 항목 텍스트 (번호 순서대로 여러 번 지정)")
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			id, err := workspace(cmd)
			if err != nil {
				return err
			}
			indices := make([]int, 0, len(args)-1)
			for _, raw := range args[1:] {
				n, err := strconv.Atoi(raw)
				if err != nil {
					return fmt.Errorf("항목 번호는 숫자여야 합니다: %s", raw)
				}
				indices = append(indices, n)
			}
			if len(*texts) != 0 && len(*texts) != len(indices) {
				return fmt.Errorf("--text 개수는 항목 번호 개수와 같아야 합니다")
			}
			items := make([]core.CheckItem, len(indices))
			for i, idx := range indices {
				text := ""
				if i < len(*texts) {
					text = (*texts)[i]
				}
				items[i] = core.CheckItem{Index: idx, Text: text}
			}
			h, err := a.open()
			if err != nil {
				return err
			}
			task, err := h.TaskCheck(id, args[0], items, checked, *by)
			if err != nil {
				return run(err)
			}
			a.line("%s  완료 조건 %d/%d", task.ID, task.CheckDone, task.CheckTotal)
			return nil
		}
		return cmd
	}
	list := &cobra.Command{Use: "list", Short: "작업 목록", Args: cobra.NoArgs}
	listSpec := list.Flags().String("spec", "", "특정 스펙의 작업만 보기")
	listAll := list.Flags().Bool("all", false, "완료·폐기된 작업 포함")
	listJSON := list.Flags().Bool("json", false, "JSON 결과 출력")
	list.RunE = func(cmd *cobra.Command, _ []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		tasks, err := h.TasksFiltered(id, *listSpec, *listAll)
		if err != nil {
			return run(err)
		}
		return a.print(*listJSON, tasks, func() {
			for _, task := range tasks {
				a.taskLine(task)
			}
			if len(tasks) == 0 {
				a.line("작업 없음")
			}
		})
	}
	show := &cobra.Command{Use: "show ID", Short: "작업 문서 읽기", Args: cobra.ExactArgs(1)}
	showJSON := show.Flags().Bool("json", false, "JSON 결과 출력")
	show.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		task, doc, err := h.TaskShow(id, args[0])
		if err != nil {
			return run(err)
		}
		return a.print(*showJSON, map[string]any{"task": task, "base": doc.Base, "content": doc.Source}, func() {
			fmt.Fprint(a.out, doc.Source)
			if !strings.HasSuffix(doc.Source, "\n") {
				a.line("")
			}
			if doc.Base != "" {
				a.line("\n[task · %s · base: %s]", task.Status, doc.Base)
			}
		})
	}
	next := &cobra.Command{Use: "next", Short: "이어갈 작업 읽기", Args: cobra.NoArgs,
		Long: "진행 중인 작업이 하나면 그 작업을, 없으면 선행 작업이 모두 완료되고 미선점인(프론티어) 작업 중 우선순위가 가장 높은 작업을 읽습니다. --owner를 주면 다른 에이전트가 맡은 작업은 제외합니다."}
	nextJSON := next.Flags().Bool("json", false, "JSON 결과 출력")
	nextOwner := next.Flags().String("owner", "", "내 이름")
	next.RunE = func(cmd *cobra.Command, _ []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		choice, doc, err := h.TaskNext(id, *nextOwner)
		if err != nil {
			return run(err)
		}
		content := ""
		base := ""
		if doc != nil {
			content = doc.Source
			base = doc.Base
		}
		return a.print(*nextJSON, map[string]any{"choice": choice, "base": base, "content": content}, func() {
			a.line("%s", choice.Reason)
			for _, task := range choice.Candidates {
				a.taskLine(task)
			}
			if doc != nil {
				a.line("%s\n", doc.Path)
				fmt.Fprint(a.out, doc.Source)
				if !strings.HasSuffix(doc.Source, "\n") {
					a.line("")
				}
				if doc.Base != "" {
					a.line("\n[task · %s · base: %s]", choice.Task.Status, doc.Base)
				}
			}
		})
	}
	done := &cobra.Command{Use: "done ID", Short: "끝난 작업 완료 처리", Args: cobra.ExactArgs(1),
		Long: "완료 조건이 모두 체크된 작업만 완료할 수 있습니다. 작업 상태를 done으로 전환하며 기본 목록에서는 숨겨집니다(--all로 조회)."}
	doneSummary := done.Flags().String("summary", "", "후속 작업이 참고할 짧은 완료 결과 요약")
	doneBy := done.Flags().String("by", "", "작성자 식별자 (기본: agent:ctm)")
	done.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		res, err := h.TaskDone(id, args[0], *doneSummary, *doneBy)
		if err != nil {
			return run(err)
		}
		a.line("완료: %s", res.Task.Title)
		if res.SpecReady {
			a.line("스펙 '%s'의 작업이 모두 끝났습니다. ctm spec done --scope %s %s로 마무리하세요.", res.Task.Spec, id, res.Task.Spec)
		}
		return nil
	}
	guide := &cobra.Command{Use: "guide", Short: "작업 분할 및 작성 기준과 예시 보기", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			text := core.Guide("task-guide", "")
			fmt.Fprint(a.out, text)
			if !strings.HasSuffix(text, "\n") {
				a.line("")
			}
			return nil
		}}
	for _, cmd := range []*cobra.Command{
		add, update,
		checkCmd("check", "완료 조건 체크", true),
		checkCmd("uncheck", "완료 조건 체크 해제", false),
		list, show, next, done,
	} {
		cmd.Flags().String("scope", "", scopeUsage)
		root.AddCommand(cmd)
	}
	root.AddCommand(guide)
	return root
}

func (a *app) skillCommand() *cobra.Command {
	root := &cobra.Command{Use: "skill", Short: "스킬 보관소 관리", Args: cobra.NoArgs,
		Long: "스킬은 지식 번들과 별개로 출처별 묶음으로 보관하고, 켠 스킬만 에이전트에게 보입니다. 받아 온 묶음은 고치지 않고, 고쳐 쓸 스킬은 fork로 내 스킬에 복사합니다. 받기, 켜기·끄기, 새 버전 반영은 사용자가 요청했을 때만 합니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("skill ls, add, remove, on, off, update, diff, new, fork 중 하나를 지정하세요")
		}}
	ls := &cobra.Command{Use: "ls", Short: "보관된 스킬 목록", Args: cobra.NoArgs}
	lsJSON := ls.Flags().Bool("json", false, "JSON 결과 출력")
	ls.RunE = func(*cobra.Command, []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		sources, err := h.Skills()
		if err != nil {
			return run(err)
		}
		return a.print(*lsJSON, sources, func() {
			label := map[string]string{"own": "내 스킬"}
			for _, source := range sources {
				title := label[source.Kind]
				if title == "" {
					title = source.Name + "  " + source.URL
				}
				if source.Missing {
					title += "  (이 컴퓨터에 없음: ctm skill update로 받기)"
				}
				a.line("%s", title)
				for _, skill := range source.Skills {
					mark := "꺼짐"
					if skill.Enabled {
						mark = "켜짐"
					}
					a.line("  [%s] %s  %s", mark, skill.ID, brief(skill.Description, 100))
					if skill.Problem != "" {
						a.line("         문제: %s", skill.Problem)
					}
				}
				if len(source.Skills) == 0 {
					a.line("  스킬 없음")
				}
			}
		})
	}
	add := &cobra.Command{Use: "add URL", Short: "스킬 저장소 받아 오기", Args: cobra.ExactArgs(1),
		Long:    "Git 저장소를 보관소에 받습니다. owner/repo로 쓰면 GitHub 저장소를 받습니다. 받은 스킬은 on으로 켜기 전까지 에이전트에게 보이지 않습니다.",
		Example: "  ctm skill add owner/repo\n  ctm skill on \"owner-repo/skill-name\""}
	name := add.Flags().String("name", "", "보관소에서 쓸 묶음 이름")
	add.RunE = func(_ *cobra.Command, args []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		source, err := h.SkillAdd(args[0], *name)
		if err != nil {
			return run(err)
		}
		a.line("%s: 스킬 %d개를 받았습니다. ctm skill ls로 확인하고 ctm skill on으로 켭니다.", source.Name, len(source.Skills))
		return nil
	}
	remove := &cobra.Command{Use: "remove SOURCE", Short: "받아 온 묶음 지우기", Args: cobra.ExactArgs(1)}
	remove.RunE = func(_ *cobra.Command, args []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		if err := h.SkillRemove(args[0]); err != nil {
			return run(err)
		}
		a.line("지웠습니다: %s", args[0])
		return nil
	}
	toggle := func(use, short string, on bool) *cobra.Command {
		cmd := &cobra.Command{Use: use + " SKILL...", Short: short, Args: cobra.MinimumNArgs(1),
			Long: "스킬은 묶음/이름으로 지정합니다. 이름이 하나뿐이면 이름만 써도 되고, \"묶음/*\"로 묶음 전체를 지정할 수 있습니다."}
		replace := false
		if on {
			cmd.Flags().BoolVar(&replace, "replace", false, "같은 이름으로 이미 있는 항목을 옮겨 두고 켜기")
		}
		cmd.RunE = func(_ *cobra.Command, args []string) error {
			h, err := a.open()
			if err != nil {
				return err
			}
			skills, err := h.SkillSet(args, on, replace)
			if err != nil {
				return run(err)
			}
			for _, skill := range skills {
				a.line("%s: %s", map[bool]string{true: "켜짐", false: "꺼짐"}[on], skill.ID)
			}
			return nil
		}
		return cmd
	}
	update := &cobra.Command{Use: "update [SOURCE]", Short: "받아 온 묶음의 새 버전 확인과 반영", Args: cobra.MaximumNArgs(1),
		Long: "동작 없이 실행하면 새 버전이 있는지 확인합니다. 바뀐 내용은 ctm skill diff SOURCE로 보고, --apply로 반영하거나 --skip으로 이번 버전을 건너뜁니다. 직접 수정된 묶음은 --restore로 되돌립니다."}
	apply := update.Flags().Bool("apply", false, "새 버전 반영")
	skip := update.Flags().Bool("skip", false, "이번 버전 건너뛰기")
	restore := update.Flags().Bool("restore", false, "직접 수정된 파일 되돌리기")
	update.RunE = func(_ *cobra.Command, args []string) error {
		action := ""
		for name, chosen := range map[string]bool{"apply": *apply, "dismiss": *skip, "restore": *restore} {
			if chosen && action != "" {
				return fmt.Errorf("--apply, --skip, --restore 중 하나만 지정하세요")
			} else if chosen {
				action = name
			}
		}
		if action != "" && len(args) == 0 {
			return fmt.Errorf("처리할 묶음을 지정하세요")
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		if action != "" {
			if err := h.SkillResolve(args[0], action); err != nil {
				return run(err)
			}
			a.line("처리했습니다: %s", args[0])
			return nil
		}
		source := ""
		if len(args) == 1 {
			source = args[0]
		}
		updates, err := h.SkillFetch(source)
		if err != nil {
			return run(err)
		}
		for _, item := range updates {
			if item.Kind == "modified" {
				a.line("%s: 받아 온 파일이 직접 수정돼 있습니다", item.Source)
			} else {
				a.line("%s: 새 변경 %d개\n  %s", item.Source, item.Behind, strings.ReplaceAll(item.Log, "\n", "\n  "))
			}
		}
		if len(updates) == 0 {
			a.line("새 버전 없음")
		}
		return nil
	}
	diffCmd := &cobra.Command{Use: "diff SOURCE", Short: "받아 온 묶음의 새 버전 변경 내용 보기", Args: cobra.ExactArgs(1)}
	diffCmd.RunE = func(_ *cobra.Command, args []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		diff, err := h.SkillDiff(args[0])
		if err != nil {
			return run(err)
		}
		fmt.Fprint(a.out, diff)
		return nil
	}
	create := &cobra.Command{Use: "new NAME", Short: "내 스킬 만들기", Args: cobra.ExactArgs(1)}
	description := create.Flags().String("description", "", "무엇을 하는 스킬이고 언제 쓰는지")
	create.RunE = func(_ *cobra.Command, args []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		file, err := h.SkillNew(args[0], *description)
		if err != nil {
			return run(err)
		}
		a.line("%s\n본문을 작성한 뒤 ctm skill on own/%s로 켭니다.", file, args[0])
		return nil
	}
	fork := &cobra.Command{Use: "fork SKILL", Short: "받아 온 스킬을 내 스킬로 복사", Args: cobra.ExactArgs(1)}
	fork.RunE = func(_ *cobra.Command, args []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		forked, err := h.SkillFork(args[0])
		if err != nil {
			return run(err)
		}
		a.line("%s", forked.Absolute)
		return nil
	}
	root.AddCommand(ls, add, remove, toggle("on", "스킬 켜기", true), toggle("off", "스킬 끄기", false), update, diffCmd, create, fork)
	return root
}

func (a *app) bindCommand() *cobra.Command {
	root := &cobra.Command{Use: "bind", Short: "로컬 폴더와 워크스페이스 바인딩 관리", Args: cobra.NoArgs,
		Long: "이 기기의 작업 폴더를 워크스페이스에 연결합니다. 같은 워크스페이스를 여러 폴더에 연결할 수 있습니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("bind set, ls, rm, prune 중 하나를 지정하세요")
		}}
	set := &cobra.Command{Use: "set WORKSPACE [PATH]", Short: "폴더를 워크스페이스에 바인딩", Args: cobra.RangeArgs(1, 2),
		Long: "지정 폴더(생략 시 현재 폴더)를 워크스페이스에 바인딩합니다. 같은 경로에 기존 바인딩이 있으면 갱신합니다."}
	set.RunE = func(_ *cobra.Command, args []string) error {
		dir := ""
		if len(args) == 2 {
			dir = args[1]
		}
		b, err := core.BindingSet(args[0], dir)
		if err != nil {
			return run(err)
		}
		a.line("%s -> %s", b.Path, b.Workspace)
		return nil
	}
	ls := &cobra.Command{Use: "ls", Short: "등록된 로컬 바인딩 목록", Args: cobra.NoArgs}
	lsJSON := ls.Flags().Bool("json", false, "JSON 결과 출력")
	ls.RunE = func(*cobra.Command, []string) error {
		items, err := core.BindingList()
		if err != nil {
			return run(err)
		}
		return a.print(*lsJSON, items, func() {
			for _, item := range items {
				if item.Exists {
					a.line("%s -> %s", item.Path, item.Workspace)
				} else {
					a.line("%s -> %s (경로 없음)", item.Path, item.Workspace)
				}
			}
			if len(items) == 0 {
				a.line("바인딩 없음")
			}
		})
	}
	rm := &cobra.Command{Use: "rm [PATH]", Short: "폴더의 바인딩 해제", Args: cobra.MaximumNArgs(1),
		Long: "지정 폴더(생략 시 현재 폴더)의 바인딩을 해제합니다."}
	rm.RunE = func(_ *cobra.Command, args []string) error {
		dir := ""
		if len(args) == 1 {
			dir = args[0]
		}
		b, err := core.BindingRemove(dir)
		if err != nil {
			return run(err)
		}
		a.line("해제했습니다: %s (%s)", b.Path, b.Workspace)
		return nil
	}
	prune := &cobra.Command{Use: "prune", Short: "존재하지 않는 경로의 바인딩 정리", Args: cobra.NoArgs}
	dryRun := prune.Flags().Bool("dry-run", false, "실제로 지우지 않고 제거할 대상만 표시")
	prune.RunE = func(*cobra.Command, []string) error {
		removed, err := core.BindingPrune(*dryRun)
		if err != nil {
			return run(err)
		}
		if len(removed) == 0 {
			a.line("정리할 바인딩 없음")
			return nil
		}
		for _, item := range removed {
			if *dryRun {
				a.line("%s -> %s (경로 없음)", item.Path, item.Workspace)
			} else {
				a.line("제거했습니다: %s (%s)", item.Path, item.Workspace)
			}
		}
		return nil
	}
	root.AddCommand(set, ls, rm, prune)
	return root
}

func brief(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}
