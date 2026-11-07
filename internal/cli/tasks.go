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

const taskDataHelp = `--data에는 바꿀 항목만 적습니다. 나머지 내용은 유지됩니다.
본문 항목은 해당 절 전체를 교체합니다. ""나 []로 내용을 비울 수 있습니다.

본문 항목:
  request: 요청과 제약 (글).
  acceptance: 완료 조건 (목록).
  current: 진행 상황 (글).
  decisions: 결정과 이유 (목록).
  blockers: 막힌 점과 필요한 입력 (목록).
  remaining: 남은 일 (목록).
  next: 다음 행동 (글).
  references: 관련 자료의 Markdown 링크 (목록).
  result: 결과와 검증 근거 (글).

글은 "내용", 목록은 ["항목"]으로 작성합니다.
references의 상대 링크는 작업 문서가 있는 폴더를 기준으로 작성합니다.

작업 속성:
  status: todo(할 일), doing(진행 중), blocked(막힘), review(검토), done(완료).
  priority: high(높음), normal(보통), low(낮음).
  execution: manual(직접 지정), auto(자동 이어가기 위임).`

func taskCommand(out io.Writer) *cobra.Command {
	root := &cobra.Command{Use: "task", Short: "할 일을 기록하고 다음 작업 확인", Args: cobra.NoArgs, RunE: func(_ *cobra.Command, _ []string) error {
		return fmt.Errorf("task add, update, list, show, next 중 하나를 지정하세요")
	}}
	root.Long = "작업을 만들고 진행 상황과 다음 행동을 남깁니다. --scope 또는 CTM_SCOPE에 워크스페이스 하나를 지정합니다."
	root.Example = "  ctm task add --scope my-workspace \"작업 제목\"\n  ctm task update --scope my-workspace task-ID --data '{\"current\":\"수정 완료, 경계 조건 미확인\",\"next\":\"경계 조건을 확인한다\"}'\n  ctm task list --scope my-workspace\n  ctm task show --scope my-workspace task-ID\n  ctm task next --scope my-workspace --json"
	definitions := []struct{ usage, short, kind string }{
		{"add TITLE", "할 일 문서 생성", "TaskCreate"},
		{"update ID", "작업의 내용과 속성 갱신", "TaskUpdate"},
		{"list", "워크스페이스 작업 목록", "TaskList"},
		{"show ID", "작업의 내용과 이어갈 지점 읽기", "TaskShow"},
		{"next", "자동으로 이어갈 다음 작업 읽기", "TaskNext"},
	}
	for _, definition := range definitions {
		d := definition
		var scopeText, data string
		var structured bool
		cmd := &cobra.Command{Use: d.usage, Short: d.short, Args: cobra.NoArgs}
		if d.kind == "TaskCreate" {
			cmd.Long = "작업 문서를 만들고 경로를 출력합니다. 제목은 한 줄로 1~200자를 작성합니다. 기본 상태는 todo, 우선순위는 normal, 실행 방식은 manual입니다.\n\n" + taskDataHelp
			cmd.Example = `  ctm task add --scope my-workspace "검색 결과 정렬 수정" --data '{"request":"동점 순서를 수정한다","acceptance":["동점 순서가 일정하다"],"next":"정렬 함수를 확인한다"}'`
		}
		if d.kind == "TaskUpdate" {
			cmd.Long = "ID 또는 작업 문서 경로를 지정해 내용을 바꾸고 경로를 출력합니다. title을 넣으면 제목도 바뀝니다.\n\n" + taskDataHelp
			cmd.Example = `  ctm task update --scope my-workspace task-ID --data '{"status":"doing","current":"정렬 조건 반영 완료, 경계 조건 미확인","next":"동점 결과를 확인한다"}'`
		}
		if d.kind == "TaskCreate" || d.kind == "TaskUpdate" {
			cmd.Flags().StringVar(&data, "data", "", "작성할 본문·속성의 JSON 객체")
		}
		if d.kind == "TaskNext" {
			cmd.Long = "execution: auto인 작업에서 doing을 먼저 이어가고, 없으면 todo 중 우선순위가 높은 작업을 읽습니다. 우선순위가 같으면 ID 순서로 고릅니다.\n\n진행 작업이 여러 개이거나 속성에 오류가 있으면 표시된 작업 문서를 고친 뒤 다시 조회하세요. 문서를 직접 고친 내용이 반영되지 않으면 ctm refresh를 실행하세요."
		}
		if d.kind == "TaskShow" || d.kind == "TaskCreate" || d.kind == "TaskUpdate" {
			cmd.Args = cobra.ExactArgs(1)
		}
		cmd.Flags().StringVar(&scopeText, "scope", "", "워크스페이스 이름")
		cmd.Flags().BoolVar(&structured, "json", false, "JSON 결과 출력")
		cmd.RunE = func(c *cobra.Command, args []string) error {
			if len(args) > 0 && strings.TrimSpace(args[0]) == "" {
				return fmt.Errorf("작업 제목 또는 ID를 지정하세요")
			}
			if d.kind == "TaskUpdate" && !c.Flags().Changed("data") {
				return fmt.Errorf("--data에 갱신할 작업 항목을 지정하세요. 작성 방법은 ctm task update -h에서 확인합니다")
			}
			if c.Flags().Changed("data") && !json.Valid([]byte(data)) {
				return fmt.Errorf("--data에 올바른 JSON 객체 하나를 지정하세요")
			}
			raw := scopeText
			if !c.Flags().Changed("scope") {
				raw = os.Getenv("CTM_SCOPE")
			}
			scope, err := ctm.ParseScope(raw)
			if err != nil {
				return err
			}
			workspace, err := ctm.TaskWorkspace(scope)
			if err != nil {
				return err
			}
			request := ctm.AppRequest{Kind: "Query", Query: ctm.Query{Kind: d.kind}, Scope: scope}
			switch d.kind {
			case "TaskShow":
				request.Query.Target = args[0]
			case "TaskCreate":
				request = ctm.AppRequest{Kind: d.kind, Workspace: workspace, Title: args[0]}
			case "TaskUpdate":
				request = ctm.AppRequest{Kind: d.kind, Workspace: workspace, Target: args[0]}
			}
			if c.Flags().Changed("data") {
				request.Data = json.RawMessage(data)
			}
			value, err := ctm.Request(request)
			if err != nil {
				if structured {
					_ = jsonPrint(out, map[string]any{"error": err.Error()})
				}
				return runtimeError{err}
			}
			if err := Print(out, d.kind, value, structured); err != nil {
				return runtimeError{err}
			}
			return nil
		}
		root.AddCommand(cmd)
	}
	return root
}

func printTasks(w io.Writer, kind string, value any) error {
	result := object(value)
	if kind == "TaskCreate" || kind == "TaskUpdate" {
		_, err := fmt.Fprintln(w, text(result["path"]))
		return err
	}
	if kind == "TaskShow" {
		return Print(w, "Read", result["document"], false)
	}
	if kind == "TaskNext" {
		if _, err := fmt.Fprintln(w, text(result["reason"])); err != nil {
			return err
		}
		if result["document"] != nil {
			if _, err := fmt.Fprintln(w, text(object(result["task"])["path"])); err != nil {
				return err
			}
			return Print(w, "Read", result["document"], false)
		}
	}
	items, _ := result["items"].([]any)
	for _, item := range items {
		task := object(item)
		if _, err := fmt.Fprintf(w, "%s  %s  %s  %s  %s\n  %s\n", text(task["id"]), text(task["status"]), text(task["priority"]), text(task["execution"]), text(task["title"]), text(task["path"])); err != nil {
			return err
		}
	}
	if len(items) == 0 && kind == "TaskList" {
		if _, err := fmt.Fprintln(w, "기록된 작업 없음"); err != nil {
			return err
		}
	}
	diagnostics, _ := result["diagnostics"].([]any)
	for _, item := range diagnostics {
		d := object(item)
		if _, err := fmt.Fprintf(w, "%s: %s\n", text(d["path"]), text(d["message"])); err != nil {
			return err
		}
	}
	return nil
}
