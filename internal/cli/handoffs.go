package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"ctm/internal/ctm"
	"github.com/spf13/cobra"
)

const handoffSaveExample = `  ctm handoff save --scope my-workspace --data '{
    "title": "검색 결과 정렬 수정",
    "request": "검색 결과를 정해진 정렬 기준에 맞춰 수정한다.",
    "current": "정렬 함수의 위치를 확인하고 수정할 조건을 정리했다.",
    "decisions": ["기존 호출부를 유지하도록 공개 API를 그대로 사용한다."],
    "blockers": [],
    "remaining": ["정렬 조건을 반영하고 결과를 확인한다."],
    "next": "정렬 함수에 정리한 조건을 반영한다.",
    "references": []
  }'`

func handoffCommand(out io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:   "handoff",
		Short: "하던 일을 기록하고 다음 에이전트에게 전달",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return fmt.Errorf("ctm handoff save 또는 ctm handoff close를 실행하세요")
		},
	}
	root.Long = `하던 일을 문서로 남겨 다음 에이전트에게 전달합니다.
저장하면 context.md에 문서 링크와 다음 행동을 연결합니다.

사용 순서:
  1. 사용자 요청, 현재 상황, 결정과 이유, 막힌 점, 남은 일, 다음 행동, 관련 자료를 정리합니다.
  2. ctm handoff save -h의 형식에 맞춰 저장합니다.
  3. 같은 기록을 수정할 때는 ctm handoff save DOCUMENT에 여덟 항목을 모두 보냅니다.
  4. 더 이상 넘길 내용이 없으면 ctm handoff close DOCUMENT로 인계를 마칩니다.
     문서는 보존하고 context.md에서 해당 링크를 제거합니다.`

	definitions := []struct{ usage, short, kind string }{
		{"save [DOCUMENT]", "새 기록 저장·기존 기록 수정", "HandoffSave"},
		{"close DOCUMENT", "인계를 마치고 context.md에서 해당 링크 제거", "HandoffClose"},
	}
	for _, definition := range definitions {
		d := definition
		var scopeText, from, data string
		var structured bool
		cmd := &cobra.Command{Use: d.usage, Short: d.short, Args: cobra.NoArgs}
		cmd.Flags().StringVar(&scopeText, "scope", "", "기록할 워크스페이스 (생략하면 CTM_SCOPE 사용)")
		cmd.Flags().BoolVar(&structured, "json", false, "JSON 결과 출력")
		cmd.Flags().StringVar(&from, "from", "", "경로와 이름을 해석할 기준 문서")
		if d.kind == "HandoffSave" {
			cmd.Args = cobra.MaximumNArgs(1)
			cmd.Long = `새로 남길 때는 --data에 아래 여덟 항목을 채운 JSON을 전달합니다.
같은 기록을 고칠 때는 DOCUMENT에 문서를 지정하고 여덟 항목을 모두 보냅니다.

  title: 1~200자로 작성한 한 줄 제목.
  request: 사용자가 요청한 일과 승인한 범위.
  current: 작업물의 위치와 현재 진행 상황.
  decisions: 결정한 내용과 이유의 문자열 배열.
  blockers: 진행을 막는 문제나 필요한 사용자 판단의 문자열 배열.
  remaining: 아직 해야 할 일의 문자열 배열.
  next: 이어받은 에이전트가 먼저 할 구체적인 행동.
  references: 관련 자료의 Markdown 링크나 위치의 문자열 배열.

문자열에는 내용을 적고, 목록에 적을 내용이 없으면 []를 사용합니다.
references의 상대 링크는 저장된 문서가 있는 폴더를 기준으로 작성합니다.`
			cmd.Example = handoffSaveExample
			cmd.Flags().StringVar(&data, "data", "", "필수 항목을 모두 채운 JSON")
		} else {
			cmd.Args = cobra.ExactArgs(1)
			cmd.Long = `더 이상 넘길 내용이 없을 때 인계를 마칩니다.
문서에 종료 표시를 남겨 보존하고 context.md에서 해당 링크를 제거합니다.`
			cmd.Example = "  ctm handoff close DOCUMENT --scope my-workspace"
		}
		cmd.RunE = func(c *cobra.Command, args []string) error {
			target := ""
			if len(args) > 0 {
				target = args[0]
				if strings.TrimSpace(target) == "" {
					return fmt.Errorf("DOCUMENT에 수정하거나 마칠 문서를 지정하세요")
				}
			}
			if d.kind == "HandoffSave" {
				if len(args) == 0 && c.Flags().Changed("from") {
					return fmt.Errorf("--from과 함께 수정할 DOCUMENT를 지정하세요")
				}
				if !c.Flags().Changed("data") {
					return fmt.Errorf("--data에 필수 항목을 모두 채운 JSON을 지정하세요. 작성 방법은 ctm handoff save -h에서 확인합니다")
				}
				if !json.Valid([]byte(data)) {
					return fmt.Errorf("--data에는 올바른 JSON 값 하나를 지정하세요")
				}
			}
			request, err := handoffRequest(c, scopeText, target, from, data)
			if err != nil {
				return err
			}
			value, err := ctm.Request(ctm.AppRequest{Kind: d.kind, Handoff: request})
			if err != nil {
				if structured {
					_ = jsonPrint(out, map[string]any{"error": err.Error()})
				}
				return runtimeError{err}
			}
			if structured {
				err = jsonPrint(out, value)
			} else {
				result := object(value)
				_, err = fmt.Fprintf(out, "경로: %s\n상태: %s\n다음 행동: %s\n", text(result["path"]), text(result["status"]), text(result["next"]))
			}
			if err != nil {
				return runtimeError{err}
			}
			return nil
		}
		root.AddCommand(cmd)
	}
	return root
}

func handoffRequest(c *cobra.Command, scopeText, target, from, data string) (ctm.HandoffRequest, error) {
	raw := scopeText
	if !c.Flags().Changed("scope") {
		raw = os.Getenv("CTM_SCOPE")
	}
	if strings.Contains(raw, ",") {
		return ctm.HandoffRequest{}, fmt.Errorf("--scope에 워크스페이스 하나를 지정하세요")
	}
	scope, err := ctm.ParseScope(raw)
	if err != nil {
		return ctm.HandoffRequest{}, err
	}
	if scope.All || scope.Shared || len(scope.Workspaces) != 1 {
		return ctm.HandoffRequest{}, fmt.Errorf("--scope에 워크스페이스 하나를 지정하세요")
	}
	request := ctm.HandoffRequest{Workspace: scope.Workspaces[0], Target: target}
	if c.Flags().Changed("from") {
		request.From = &from
	}
	if data != "" {
		request.Data = json.RawMessage(data)
	}
	return request, nil
}
