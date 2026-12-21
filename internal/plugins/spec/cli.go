package spec

import (
	"fmt"

	"ctm/internal/cli"
	"github.com/spf13/cobra"
)

func (p *Plugin) RegisterCommands(root *cobra.Command, _ cli.PluginContext) {
	specCmd := &cobra.Command{
		Use:   "spec",
		Short: "스펙 문서 규약 및 사용법",
		Args:  cobra.NoArgs,
		Long: "스펙 문서는 일반 마크다운 문서(type: spec)로 ctm write로 작성하고 ctm read·ctm ls로 조회합니다.\n\n" +
			"문서 속성:\n" +
			"  type: spec\n" +
			"  x-id: <슬러그>\n" +
			"  status: draft | active | done | deprecated\n\n" +
			"자동 검사:\n" +
			"  status: done 저장 시 미해결 Q, 미완료 연결 작업, 항목 ID 중복이 있으면 저장이 차단됩니다.\n\n" +
			"작성 기준과 예시는 ctm spec guide로 확인합니다.",
		Example: "  ctm spec guide\n" +
			"  ctm write --scope <워크스페이스> specs/<슬러그>/spec.md --type spec --status draft --title \"<제목>\" --meta x-id=<슬러그> --file -\n" +
			"  ctm read --scope <워크스페이스> specs/<슬러그>/spec.md\n" +
			"  ctm ls --scope <워크스페이스> --type spec -R",
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("spec guide를 지정하세요 (작성·조회는 ctm write·ctm read·ctm ls 사용, 자세한 안내: ctm spec -h)")
		},
	}
	root.AddCommand(specCmd)
}
