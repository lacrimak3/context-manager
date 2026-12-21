package cli

import (
	"fmt"
	"strings"

	"ctm/internal/core"
	"github.com/spf13/cobra"
)

func (a *app) skillCommand() *cobra.Command {
	root := &cobra.Command{Use: "skill", Short: "스킬 보관소 관리", Args: cobra.NoArgs,
		Long: "스킬은 문서 번들과 별개로 출처별 묶음으로 보관하고, 켠 스킬만 에이전트에게 보입니다. 받아 온 묶음은 고치지 않고, 고쳐 쓸 스킬은 fork로 내 스킬에 복사합니다. 받기, 켜기·끄기, 새 버전 반영은 사용자가 요청했을 때만 합니다.",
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
