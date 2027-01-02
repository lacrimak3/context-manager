package cli

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"ctm/internal/api"
	"ctm/internal/client"
	"github.com/spf13/cobra"
)

func (a *app) skillCommand() *cobra.Command {
	root := &cobra.Command{Use: "skill", Short: "스킬 보관소 관리 및 로컬 동기화", Args: cobra.NoArgs,
		Long: "스킬은 문서 번들과 별개로 출처별 묶음으로 보관하고, 켠 스킬만 sync로 이 기기에 복사 배치합니다. 받아 온 묶음은 고치지 않고, 고쳐 쓸 스킬은 fork로 내 스킬에 복사합니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("skill ls, add, remove, on, off, sync, push, update, diff, new, fork 중 하나를 지정하세요")
		}}
	ls := &cobra.Command{Use: "ls", Short: "보관된 스킬과 현재 기기 선택 상태 목록", Args: cobra.NoArgs}
	lsJSON := ls.Flags().Bool("json", false, "JSON 결과 출력")
	ls.RunE = func(cmd *cobra.Command, _ []string) error {
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		sources, err := c.Skills(cmd.Context(), "")
		if err != nil {
			return run(err)
		}
		var devCfg api.DeviceSkillsConfig
		deviceID := api.HostDeviceID
		var syncMap map[string]bool
		if devInfo, derr := c.DeviceSkills(cmd.Context(), ""); derr == nil && devInfo != nil {
			deviceID = devInfo.ID
			devCfg = devInfo.Skills
			manifest, _ := c.SkillManifest(cmd.Context())
			syncMap, _ = client.SkillSyncStatus(devCfg, manifest)
		}

		overrideNotes := func(skillID string) []string {
			inc := []string{}
			exc := []string{}
			for tk, ov := range devCfg.Targets {
				for _, id := range ov.Include {
					if id == skillID {
						inc = append(inc, tk)
					}
				}
				for _, id := range ov.Exclude {
					if id == skillID {
						exc = append(exc, tk)
					}
				}
			}
			sort.Strings(inc)
			sort.Strings(exc)
			notes := []string{}
			if len(inc) > 0 {
				notes = append(notes, "포함: "+strings.Join(inc, ", "))
			}
			if len(exc) > 0 {
				notes = append(notes, "제외: "+strings.Join(exc, ", "))
			}
			return notes
		}

		if *lsJSON {
			return a.print(true, map[string]any{
				"device":  deviceID,
				"skills":  devCfg,
				"synced":  syncMap,
				"sources": sources,
			}, nil)
		}
		return a.print(false, sources, func() {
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
					notes := overrideNotes(skill.ID)
					if len(syncMap) > 0 {
						if inSync, ok := syncMap[skill.ID]; ok && !inSync {
							notes = append(notes, "미동기화")
						}
					}
					suffix := ""
					if len(notes) > 0 {
						suffix = " (" + strings.Join(notes, " · ") + ")"
					}
					a.line("  [%s] %s%s  %s", mark, skill.ID, suffix, brief(skill.Description, 100))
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
	syncCmd := &cobra.Command{Use: "sync", Short: "현재 기기 설정에 맞춰 에이전트 폴더에 복사 동기화", Args: cobra.NoArgs}
	syncReplace := syncCmd.Flags().Bool("replace", false, "기존 항목이나 직접 수정된 파일을 백업 후 덮어쓰기")
	syncJSON := syncCmd.Flags().Bool("json", false, "JSON 결과 출력")
	syncCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		res, err := client.SyncSkills(cmd.Context(), c, *syncReplace)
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
			if len(res.SkippedTargets) > 0 {
				a.line("건너뛴 위치: %s", strings.Join(res.SkippedTargets, ", "))
			}
			if len(res.Conflicts) > 0 {
				a.line("충돌 (덮어쓰려면 --replace): %s", strings.Join(res.Conflicts, ", "))
			}
			if len(res.Added) == 0 && len(res.Updated) == 0 && len(res.Removed) == 0 && len(res.Conflicts) == 0 && len(res.SkippedTargets) == 0 {
				a.line("변경 없음")
			}
		})
	}
	pushCmd := &cobra.Command{Use: "push [DIR]", Short: "로컬 스킬 폴더를 내 스킬 보관소로 업로드", Args: cobra.MaximumNArgs(1),
		Long: "SKILL.md가 있는 로컬 폴더(생략 시 현재 폴더)를 skills/own/<이름>에 업로드합니다."}
	pushName := pushCmd.Flags().String("name", "", "저장할 스킬 이름 (기본: 폴더 이름)")
	pushReplace := pushCmd.Flags().Bool("replace", false, "같은 이름의 기존 스킬 덮어쓰기")
	pushJSON := pushCmd.Flags().Bool("json", false, "JSON 결과 출력")
	pushCmd.RunE = func(cmd *cobra.Command, args []string) error {
		dir := ""
		if len(args) == 1 {
			dir = args[0]
		}
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		sk, err := client.PushSkill(cmd.Context(), c, dir, *pushName, *pushReplace)
		if err != nil {
			return run(err)
		}
		return a.print(*pushJSON, sk, func() {
			a.line("업로드했습니다: %s", sk.ID)
		})
	}
	add := &cobra.Command{Use: "add URL", Short: "스킬 저장소 받아 오기", Args: cobra.ExactArgs(1),
		Long:    "Git 저장소를 보관소에 받습니다. owner/repo로 쓰면 GitHub 저장소를 받습니다.",
		Example: "  ctm skill add owner/repo\n  ctm skill on \"owner-repo/skill-name\""}
	name := add.Flags().String("name", "", "보관소에서 쓸 묶음 이름")
	add.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		source, err := c.SkillAdd(cmd.Context(), args[0], *name)
		if err != nil {
			return run(err)
		}
		a.line("%s: 스킬 %d개를 받았습니다. ctm skill ls로 확인하고 ctm skill on으로 켭니다.", source.Name, len(source.Skills))
		return nil
	}
	remove := &cobra.Command{Use: "remove SOURCE", Short: "받아 온 묶음 지우기", Args: cobra.ExactArgs(1)}
	remove.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		if err := c.SkillRemove(cmd.Context(), args[0]); err != nil {
			return run(err)
		}
		_, _ = client.SyncSkills(cmd.Context(), c, false)
		a.line("지웠습니다: %s", args[0])
		return nil
	}
	toggle := func(use, short string, on bool) *cobra.Command {
		cmd := &cobra.Command{Use: use + " SKILL...", Short: short, Args: cobra.MinimumNArgs(1),
			Long: "현재 기기의 스킬 선택을 변경하고 동기화합니다. 스킬은 묶음/이름으로 지정하며, --target으로 특정 설치 위치(agents, claude, gemini 또는 경로)만 포함·제외할 수 있습니다."}
		replace := false
		targetFlag := ""
		cmd.Flags().StringVar(&targetFlag, "target", "", "특정 설치 위치만 포함·제외 (예: agents, claude, gemini 또는 경로)")
		cmd.Flags().BoolVar(&replace, "replace", false, "기존 항목이나 직접 수정된 파일을 옮겨 두고 반영")
		cmd.RunE = func(cCmd *cobra.Command, args []string) error {
			for _, arg := range args {
				if strings.TrimSpace(arg) == "" {
					return fmt.Errorf("비어 있는 스킬 ID는 지정할 수 없습니다")
				}
			}
			if cCmd.Flags().Changed("target") && strings.TrimSpace(targetFlag) == "" {
				return fmt.Errorf("설치 위치를 지정하세요 (예: agents, claude, gemini 또는 경로)")
			}
			targetKey, err := client.ResolveTargetKey(targetFlag)
			if err != nil {
				return err
			}
			c, err := a.open(cCmd.Context())
			if err != nil {
				return err
			}
			prevDev, err := c.DeviceSkills(cCmd.Context(), "")
			if err != nil {
				return run(err)
			}
			res, err := c.ToggleDeviceSkills(cCmd.Context(), api.DeviceSkillToggleRequest{
				DeviceID: prevDev.ID,
				Patterns: args,
				Target:   targetKey,
				On:       on,
			})
			if err != nil {
				return run(err)
			}
			manifest, err := c.SkillManifest(cCmd.Context())
			if err != nil {
				_, _ = c.ApplyDeviceSkills(cCmd.Context(), prevDev.ID, prevDev.Skills)
				return run(err)
			}
			if _, syncErr := client.SyncSkillsWithConfig(cCmd.Context(), c, res.Device.ID, res.Device.Skills, manifest, replace, true); syncErr != nil {
				_, _ = c.ApplyDeviceSkills(cCmd.Context(), prevDev.ID, prevDev.Skills)
				var ae *api.Error
				if errors.As(syncErr, &ae) && len(ae.Conflicts) > 0 {
					return run(fmt.Errorf("%s (--replace로 덮어쓰기): %s", ae.Message, strings.Join(ae.Conflicts, ", ")))
				}
				return run(syncErr)
			}
			prefix := map[bool]string{true: "켜짐", false: "꺼짐"}[on]
			targetSuffix := ""
			if targetKey != "" {
				targetSuffix = " [" + targetKey + "]"
			}
			for _, skill := range res.Skills {
				a.line("%s%s: %s", prefix, targetSuffix, skill.ID)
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
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		if action != "" {
			if err := c.SkillResolve(cmd.Context(), args[0], action); err != nil {
				return run(err)
			}
			if action == "apply" {
				_, _ = client.SyncSkills(cmd.Context(), c, false)
			}
			a.line("처리했습니다: %s", args[0])
			return nil
		}
		source := ""
		if len(args) == 1 {
			source = args[0]
		}
		updates, err := c.SkillFetch(cmd.Context(), source)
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
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		diff, err := c.SkillDiff(cmd.Context(), args[0])
		if err != nil {
			return run(err)
		}
		fmt.Fprint(a.out, diff)
		return nil
	}
	create := &cobra.Command{Use: "new NAME", Short: "내 스킬 만들기", Args: cobra.ExactArgs(1)}
	description := create.Flags().String("description", "", "무엇을 하는 스킬이고 언제 쓰는지")
	create.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		res, err := c.SkillNew(cmd.Context(), args[0], *description)
		if err != nil {
			return run(err)
		}
		outPath := res.Absolute
		if outPath == "" {
			outPath = res.Path
		}
		a.line("%s\n본문을 작성한 뒤 ctm skill on own/%s로 켭니다.", outPath, args[0])
		return nil
	}
	fork := &cobra.Command{Use: "fork SKILL", Short: "받아 온 스킬을 내 스킬로 복사", Args: cobra.ExactArgs(1)}
	fork.RunE = func(cmd *cobra.Command, args []string) error {
		c, err := a.open(cmd.Context())
		if err != nil {
			return err
		}
		forked, err := c.SkillFork(cmd.Context(), args[0], "")
		if err != nil {
			return run(err)
		}
		a.line("%s", forked.Absolute)
		return nil
	}
	root.AddCommand(ls, syncCmd, pushCmd, add, remove, toggle("on", "스킬 켜기", true), toggle("off", "스킬 끄기", false), update, diffCmd, create, fork)
	return root
}

func (a *app) bindCommand() *cobra.Command {
	root := &cobra.Command{Use: "bind", Short: "로컬 폴더와 워크스페이스 바인딩 관리", Args: cobra.NoArgs,
		Long: "이 기기의 작업 폴더를 워크스페이스에 연결합니다.",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("bind set, ls, rm, prune 중 하나를 지정하세요")
		}}
	set := &cobra.Command{Use: "set WORKSPACE [PATH]", Short: "폴더를 워크스페이스에 바인딩", Args: cobra.RangeArgs(1, 2),
		Long: "지정 폴더(생략 시 현재 폴더)를 워크스페이스에 바인딩합니다. 같은 경로에 기존 바인딩이 있으면 갱신합니다."}
	set.RunE = func(cmd *cobra.Command, args []string) error {
		dir := ""
		if len(args) == 2 {
			dir = args[1]
		}
		b, err := client.BindingSet(args[0], dir)
		if err != nil {
			return run(err)
		}
		a.line("%s -> %s", b.Path, b.Workspace)
		return nil
	}
	ls := &cobra.Command{Use: "ls", Short: "등록된 로컬 바인딩 목록", Args: cobra.NoArgs}
	lsJSON := ls.Flags().Bool("json", false, "JSON 결과 출력")
	ls.RunE = func(cmd *cobra.Command, _ []string) error {
		items, err := client.BindingList()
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
	rm.RunE = func(cmd *cobra.Command, args []string) error {
		dir := ""
		if len(args) == 1 {
			dir = args[0]
		}
		b, err := client.BindingRemove(dir)
		if err != nil {
			return run(err)
		}
		a.line("해제했습니다: %s (%s)", b.Path, b.Workspace)
		return nil
	}
	prune := &cobra.Command{Use: "prune", Short: "존재하지 않는 경로의 바인딩 정리", Args: cobra.NoArgs}
	dryRun := prune.Flags().Bool("dry-run", false, "실제로 지우지 않고 제거할 대상만 표시")
	prune.RunE = func(cmd *cobra.Command, _ []string) error {
		removed, err := client.BindingPrune(*dryRun)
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
