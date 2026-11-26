package cli

import (
	"fmt"
	"strings"

	"ctm/internal/ctm"
	"github.com/spf13/cobra"
)

func (a *app) taskCommand() *cobra.Command {
	root := &cobra.Command{Use: "task", Short: "여러 세션에 걸친 작업을 기록하고 이어가기", Args: cobra.NoArgs,
		Long: "작업 문서는 지식 번들과 별개로 진행 중인 일의 현재 상태를 담습니다. 이어받는 세션이 이 문서만 읽고 시작할 수 있어야 합니다. 각 항목은 이전 내용을 대체하고, 끝난 작업은 done으로 지웁니다.\n\n" +
			"- 이어가기: 사용자의 지시가 우선입니다. 지시가 없거나 이어가라고 했을 때 next로 작업을 읽고, 맡은 작업은 update --status doing --owner <내 이름>으로 표시합니다. owner가 다른 작업은 건드리지 않습니다.\n" +
			"- 넘기기: 멈추기 전에 update --current와 --next를 갱신합니다. 다른 문서에 있는 내용은 복사하지 않고 경로로 가리킵니다. 사용자의 입력이 필요하면 --status blocked, 확인을 기다리면 --status review로 둡니다.\n" +
			"- 끝내기: 완료 조건을 모두 확인한 뒤 done으로 지웁니다. 끝난 뒤에도 남길 지식은 ctm write로 기록합니다.\n" +
			"- 나누기: 독립적으로 진행할 수 있는 단위마다 add로 작업을 만듭니다. 한 작업은 한 에이전트만 맡습니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("task add, update, list, show, next, done 중 하나를 지정하세요")
		}}
	const scopeUsage = "워크스페이스 이름 (기본: CTM_SCOPE)"
	fields := func(cmd *cobra.Command, update bool) func() ctm.TaskInput {
		flags := cmd.Flags()
		flags.String("goal", "", "목표와 제약")
		flags.StringArray("done-when", nil, "완료 조건 (여러 번 지정)")
		flags.String("current", "", "지금 사실인 상황")
		flags.String("next", "", "다음 행동")
		flags.String("owner", "", "맡은 에이전트 이름")
		flags.String("priority", "", "high, normal, low")
		flags.String("status", "", "todo, doing, blocked, review")
		if update {
			flags.String("title", "", "작업 제목")
		}
		return func() ctm.TaskInput {
			in := ctm.TaskInput{}
			text := func(name string) *string {
				if !flags.Changed(name) {
					return nil
				}
				value, _ := flags.GetString(name)
				return &value
			}
			in.Goal, in.Current, in.Next = text("goal"), text("current"), text("next")
			in.Owner, in.Priority, in.Status = text("owner"), text("priority"), text("status")
			if update {
				in.Title = text("title")
			}
			if flags.Changed("done-when") {
				items, _ := flags.GetStringArray("done-when")
				in.DoneWhen = &items
			}
			return in
		}
	}
	add := &cobra.Command{Use: "add TITLE", Short: "작업 만들기", Args: cobra.ExactArgs(1),
		Example: `  ctm task add --scope my-workspace "검색 결과 정렬 수정" --goal "동점일 때 순서가 일정해야 한다" --done-when "동점 순서 테스트 통과" --next "정렬 함수를 확인한다"`}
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
		Long:    "지정한 항목만 바뀌고 나머지는 유지됩니다. 본문 항목은 그 절 전체를 대체합니다.",
		Example: `  ctm task update --scope my-workspace t3f9a2 --status doing --current "정렬 조건 반영, 경계 조건 미확인" --next "동점 결과를 확인한다"`}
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
	list := &cobra.Command{Use: "list", Short: "작업 목록", Args: cobra.NoArgs}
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
		tasks, err := h.Tasks(id)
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
		return a.print(*showJSON, map[string]any{"task": task, "content": doc.Source}, func() { fmt.Fprint(a.out, doc.Source) })
	}
	next := &cobra.Command{Use: "next", Short: "이어갈 작업 읽기", Args: cobra.NoArgs,
		Long: "진행 중인 작업이 하나면 그 작업을, 없으면 할 일 중 우선순위가 가장 높은 작업을 읽습니다. --owner를 주면 다른 에이전트가 맡은 작업은 제외합니다."}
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
		if doc != nil {
			content = doc.Source
		}
		return a.print(*nextJSON, map[string]any{"choice": choice, "content": content}, func() {
			a.line("%s", choice.Reason)
			for _, task := range choice.Candidates {
				a.taskLine(task)
			}
			if doc != nil {
				a.line("%s\n", doc.Path)
				fmt.Fprint(a.out, doc.Source)
			}
		})
	}
	done := &cobra.Command{Use: "done ID", Short: "끝난 작업 지우기", Args: cobra.ExactArgs(1),
		Long: "작업 문서를 지웁니다. 마지막 상태는 이력에 남습니다."}
	done.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		task, err := h.TaskDone(id, args[0])
		if err != nil {
			return run(err)
		}
		a.line("완료: %s", task.Title)
		return nil
	}
	for _, cmd := range []*cobra.Command{add, update, list, show, next, done} {
		cmd.Flags().String("scope", "", scopeUsage)
		root.AddCommand(cmd)
	}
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
		dir, err := h.SkillFork(args[0])
		if err != nil {
			return run(err)
		}
		a.line("%s", dir)
		return nil
	}
	root.AddCommand(ls, add, remove, toggle("on", "스킬 켜기", true), toggle("off", "스킬 끄기", false), update, diffCmd, create, fork)
	return root
}

func brief(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}
