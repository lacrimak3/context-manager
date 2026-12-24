package cli

import (
	"fmt"
	"strings"

	"ctm/internal/client"
	"github.com/spf13/cobra"
)

func (a *app) skillCommand() *cobra.Command {
	root := &cobra.Command{Use: "skill", Short: "스킬 보관소 관리 및 로컬 동기화", Args: cobra.NoArgs,
		Long: "스킬은 문서 번들과 별개로 출처별 묶음으로 보관하고, 켠 스킬만 sync로 이 기기에 복사 배치합니다. 받아 온 묶음은 고치지 않고, 고쳐 쓸 스킬은 fork로 내 스킬에 복사합니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("skill ls, add, remove, on, off, sync, update, diff, new, fork 중 하나를 지정하세요")
		}}
	ls := &cobra.Command{Use: "ls", Short: "보관된 스킬 목록", Args: cobra.NoArgs}
	lsJSON := ls.Flags().Bool("json", false, "JSON 결과 출력")
	ls.RunE = func(cmd *cobra.Command, _ []string) error {
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		sources, err := b.Skills(cmd.Context())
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
					title += "  (호스트에 없음: ctm skill update로 받기)"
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
	syncCmd := &cobra.Command{Use: "sync", Short: "활성 스킬을 이 기기 에이전트 폴더에 복사 동기화", Args: cobra.NoArgs}
	syncReplace := syncCmd.Flags().Bool("replace", false, "기존 항목이나 직접 수정된 파일을 백업 후 덮어쓰기")
	syncJSON := syncCmd.Flags().Bool("json", false, "JSON 결과 출력")
	syncCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		b, resolved, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		res, err := client.SyncSkills(cmd.Context(), resolved, b, *syncReplace)
		if err != nil {
			return run(err)
		}
		return a.print(*syncJSON, res, func() {
			if len(res.Added) > 0 {
				a.line("추가: %s", strings.Join(res.Added, ", "))
			}
			if len(res.Updated) > 0 {
				a.line("갱신: %s", strings.Join(res.Updated, ", "))
			}
			if len(res.Removed) > 0 {
				a.line("제거: %s", strings.Join(res.Removed, ", "))
			}
			if len(res.Conflicts) > 0 {
				a.line("충돌 (덮어쓰려면 --replace): %s", strings.Join(res.Conflicts, ", "))
			}
			if len(res.Added) == 0 && len(res.Updated) == 0 && len(res.Removed) == 0 && len(res.Conflicts) == 0 {
				a.line("변경 없음")
			}
		})
	}
	add := &cobra.Command{Use: "add URL", Short: "스킬 저장소 받아 오기", Args: cobra.ExactArgs(1),
		Long:    "Git 저장소를 보관소에 받습니다. owner/repo로 쓰면 GitHub 저장소를 받습니다.",
		Example: "  ctm skill add owner/repo\n  ctm skill on \"owner-repo/skill-name\""}
	name := add.Flags().String("name", "", "보관소에서 쓸 묶음 이름")
	add.RunE = func(cmd *cobra.Command, args []string) error {
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		source, err := b.SkillAdd(cmd.Context(), args[0], *name)
		if err != nil {
			return run(err)
		}
		a.line("%s: 스킬 %d개를 받았습니다. ctm skill ls로 확인하고 ctm skill on으로 켭니다.", source.Name, len(source.Skills))
		return nil
	}
	remove := &cobra.Command{Use: "remove SOURCE", Short: "받아 온 묶음 지우기", Args: cobra.ExactArgs(1)}
	remove.RunE = func(cmd *cobra.Command, args []string) error {
		b, resolved, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		if err := b.SkillRemove(cmd.Context(), args[0]); err != nil {
			return run(err)
		}
		_, _ = client.SyncSkills(cmd.Context(), resolved, b, false)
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
		cmd.RunE = func(c *cobra.Command, args []string) error {
			b, resolved, err := a.open(c.Context(), c)
			if err != nil {
				return err
			}
			skills, err := b.SkillSet(c.Context(), args, on, replace)
			if err != nil {
				return run(err)
			}
			syncRes, serr := client.SyncSkills(c.Context(), resolved, b, replace)
			if serr == nil && len(syncRes.Conflicts) > 0 && on && !replace {
				return run(fmt.Errorf("같은 이름의 항목이 이미 있습니다 (--replace로 덮어쓰기): %s", strings.Join(syncRes.Conflicts, ", ")))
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
	update.RunE = func(cmd *cobra.Command, args []string) error {
		action := ""
		for act, chosen := range map[string]bool{"apply": *apply, "dismiss": *skip, "restore": *restore} {
			if chosen && action != "" {
				return fmt.Errorf("--apply, --skip, --restore 중 하나만 지정하세요")
			} else if chosen {
				action = act
			}
		}
		if action != "" && len(args) == 0 {
			return fmt.Errorf("처리할 묶음을 지정하세요")
		}
		b, resolved, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		if action != "" {
			if err := b.SkillResolve(cmd.Context(), args[0], action); err != nil {
				return run(err)
			}
			if action == "apply" {
				_, _ = client.SyncSkills(cmd.Context(), resolved, b, false)
			}
			a.line("처리했습니다: %s", args[0])
			return nil
		}
		source := ""
		if len(args) == 1 {
			source = args[0]
		}
		updates, err := b.SkillFetch(cmd.Context(), source)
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
	diffCmd.RunE = func(cmd *cobra.Command, args []string) error {
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		diff, err := b.SkillDiff(cmd.Context(), args[0])
		if err != nil {
			return run(err)
		}
		fmt.Fprint(a.out, diff)
		return nil
	}
	create := &cobra.Command{Use: "new NAME", Short: "내 스킬 만들기", Args: cobra.ExactArgs(1)}
	description := create.Flags().String("description", "", "무엇을 하는 스킬이고 언제 쓰는지")
	create.RunE = func(cmd *cobra.Command, args []string) error {
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		file, err := b.SkillNew(cmd.Context(), args[0], *description)
		if err != nil {
			return run(err)
		}
		a.line("%s\n본문을 작성한 뒤 ctm skill on own/%s로 켭니다.", file, args[0])
		return nil
	}
	fork := &cobra.Command{Use: "fork SKILL", Short: "받아 온 스킬을 내 스킬로 복사", Args: cobra.ExactArgs(1)}
	fork.RunE = func(cmd *cobra.Command, args []string) error {
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		forked, err := b.SkillFork(cmd.Context(), args[0])
		if err != nil {
			return run(err)
		}
		a.line("%s", forked.Absolute)
		return nil
	}
	root.AddCommand(ls, syncCmd, add, remove, toggle("on", "스킬 켜기", true), toggle("off", "스킬 끄기", false), update, diffCmd, create, fork)
	return root
}

func (a *app) bindCommand() *cobra.Command {
	root := &cobra.Command{Use: "bind", Short: "로컬 폴더와 홈·워크스페이스 바인딩 관리", Args: cobra.NoArgs,
		Long: "이 기기의 작업 폴더를 홈(-S)과 워크스페이스에 연결합니다. 홈을 지정하지 않으면 기본 홈에 연결됩니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("bind set, ls, rm, prune 중 하나를 지정하세요")
		}}
	set := &cobra.Command{Use: "set WORKSPACE [PATH]", Short: "폴더를 워크스페이스에 바인딩", Args: cobra.RangeArgs(1, 2),
		Long: "지정 폴더(생략 시 현재 폴더)를 홈의 워크스페이스에 바인딩합니다. 같은 경로에 기존 바인딩이 있으면 갱신합니다."}
	set.RunE = func(cmd *cobra.Command, args []string) error {
		dir := ""
		if len(args) == 2 {
			dir = args[1]
		}
		b, err := client.BindingSet(a.explicitHost(cmd), args[0], dir)
		if err != nil {
			return run(err)
		}
		a.line("[%s] %s -> %s", b.Host, b.Path, b.Workspace)
		return nil
	}
	ls := &cobra.Command{Use: "ls", Short: "등록된 로컬 바인딩 목록", Args: cobra.NoArgs}
	lsJSON := ls.Flags().Bool("json", false, "JSON 결과 출력")
	ls.RunE = func(cmd *cobra.Command, _ []string) error {
		items, err := client.BindingList(a.explicitHost(cmd))
		if err != nil {
			return run(err)
		}
		return a.print(*lsJSON, items, func() {
			for _, item := range items {
				if item.Exists {
					a.line("[%s] %s -> %s", item.Host, item.Path, item.Workspace)
				} else {
					a.line("[%s] %s -> %s (경로 없음)", item.Host, item.Path, item.Workspace)
				}
			}
			if len(items) == 0 {
				a.line("바인딩 없음")
			}
		})
	}
	rm := &cobra.Command{Use: "rm [PATH]", Short: "폴더의 바인딩 해제", Args: cobra.MaximumNArgs(1),
		Long: "지정 폴더(생략 시 현재 폴더)의 바인딩을 해제합니다."}
	rm.RunE = func(cmd *cobra.Command, args []string) error {
		dir := ""
		if len(args) == 1 {
			dir = args[0]
		}
		b, err := client.BindingRemove(a.explicitHost(cmd), dir)
		if err != nil {
			return run(err)
		}
		a.line("해제했습니다: [%s] %s (%s)", b.Host, b.Path, b.Workspace)
		return nil
	}
	prune := &cobra.Command{Use: "prune", Short: "존재하지 않는 경로의 바인딩 정리", Args: cobra.NoArgs}
	dryRun := prune.Flags().Bool("dry-run", false, "실제로 지우지 않고 제거할 대상만 표시")
	prune.RunE = func(cmd *cobra.Command, _ []string) error {
		removed, err := client.BindingPrune(a.explicitHost(cmd), *dryRun)
		if err != nil {
			return run(err)
		}
		if len(removed) == 0 {
			a.line("정리할 바인딩 없음")
			return nil
		}
		for _, item := range removed {
			if *dryRun {
				a.line("[%s] %s -> %s (경로 없음)", item.Host, item.Path, item.Workspace)
			} else {
				a.line("제거했습니다: [%s] %s (%s)", item.Host, item.Path, item.Workspace)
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
