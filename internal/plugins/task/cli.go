package task

import (
	"encoding/json"
	"fmt"
	"strings"

	"ctm/internal/cli"
	"ctm/internal/protocol"
	"github.com/spf13/cobra"
)

func (p *Plugin) RegisterCommands(root *cobra.Command, ctx cli.PluginContext) {
	taskCmd := &cobra.Command{
		Use:   "task",
		Short: "작업 문서 규약 및 프론티어 조회",
		Args:  cobra.NoArgs,
		Long: "작업 문서는 일반 마크다운 문서(type: task)로 ctm write로 작성하고 ctm read·ctm ls로 조회합니다.\n" +
			"이어갈 작업은 ctm task next로 확인합니다.\n\n" +
			"문서 속성:\n" +
			"  type: task\n" +
			"  x-id: <작업ID>\n" +
			"  x-spec: <스펙ID>\n" +
			"  x-covers: [R1, ...]\n" +
			"  x-depends-on: [<선행작업ID>, ...]\n" +
			"  x-priority: high | normal | low\n" +
			"  status: todo | doing | waiting | review | done | deprecated\n\n" +
			"자동 검사:\n" +
			"  신규 작업은 존재하는 스펙(x-spec)이 필수이며 스펙 연결을 해제할 수 없습니다.\n" +
			"  status: done 저장 시 미체크 완료 조건이나 순환 의존이 있으면 저장이 차단됩니다.\n\n" +
			"작성 기준과 예시는 ctm task guide로 확인합니다.",
		Example: "  ctm task guide\n" +
			"  ctm task next --scope <워크스페이스>\n" +
			"  ctm write --scope <워크스페이스> tasks/<슬러그>.md --type task --status todo --title \"<제목>\" --meta x-id=<작업ID> --meta x-spec=<스펙ID> --meta x-covers=R1 --file -\n" +
			"  ctm ls --scope <워크스페이스> --type task --meta x-spec=<스펙ID> -R",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("task next 또는 task guide를 지정하세요 (작성·조회는 ctm write·ctm ls 사용, 자세한 안내: ctm task -h)")
		},
	}
	next := &cobra.Command{
		Use:   "next",
		Short: "이어갈 작업 조회",
		Args:  cobra.NoArgs,
		Long:  "진행 중인 작업이 하나면 그 작업을, 없으면 선행 작업이 모두 완료되고 미선점인(프론티어) 작업 중 우선순위가 가장 높은 작업을 읽습니다.",
	}
	nextScope := next.Flags().String("scope", "", "워크스페이스 이름 (기본: CTM_SCOPE 또는 현재 폴더 바인딩)")
	nextOwner := next.Flags().String("owner", "", "내 이름")
	nextJSON := next.Flags().Bool("json", false, "JSON 결과 출력")
	_ = nextScope
	next.RunE = func(cmd *cobra.Command, _ []string) error {
		id, err := ctx.Workspace(cmd)
		if err != nil {
			return err
		}
		b, err := ctx.Client(cmd.Context())
		if err != nil {
			return err
		}
		query := map[string][]string{"space": {id}}
		if *nextOwner != "" {
			query["owner"] = []string{*nextOwner}
		}
		raw, err := b.PluginCall(cmd.Context(), protocol.PluginCallRequest{
			Plugin: "task",
			Method: "GET",
			Action: "next",
			Query:  query,
		})
		if err != nil {
			return ctx.WrapErr(err)
		}
		var resp struct {
			Choice  NextChoice `json:"choice"`
			Base    string     `json:"base"`
			Content string     `json:"content"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return ctx.WrapErr(err)
		}
		choice := resp.Choice
		content := resp.Content
		base := resp.Base
		return ctx.Print(*nextJSON, map[string]any{"choice": choice, "base": base, "content": content}, func() {
			fmt.Fprintln(ctx.Out, choice.Reason)
			for _, t := range choice.Candidates {
				fmt.Fprintf(ctx.Out, "- %s [%s·%s] %s (%s)\n", t.ID, t.Status, t.Priority, t.Title, t.Path)
			}
			if choice.Task != nil {
				fmt.Fprintf(ctx.Out, "%s\n\n%s", choice.Task.Path, content)
				if !strings.HasSuffix(content, "\n") {
					fmt.Fprintln(ctx.Out)
				}
				if base != "" {
					fmt.Fprintf(ctx.Out, "\n[task · %s · base: %s]\n", choice.Task.Status, base)
				}
			}
		})
	}
	taskCmd.AddCommand(next)
	root.AddCommand(taskCmd)
}
