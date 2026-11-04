package cli

import (
	"fmt"
	"io"
	"os"

	"ctm/internal/ctm"
	"github.com/spf13/cobra"
)

func taskCommand(out io.Writer) *cobra.Command {
	root := &cobra.Command{Use: "task", Short: "할 일을 기록하고 다음 작업 확인", Args: cobra.NoArgs, RunE: func(_ *cobra.Command, _ []string) error {
		return fmt.Errorf("task add, list, show, next 중 하나를 지정하세요")
	}}
	root.Long = "워크스페이스의 Markdown 작업 문서를 만들고 읽습니다. --scope 또는 CTM_SCOPE에는 워크스페이스 하나를 지정합니다.\n\n작업 속성:\n  kind: task, 고유한 id, title을 작성합니다.\n  status: todo(할 일), doing(진행 중), blocked(막힘), review(검토), done(완료).\n  priority: high, normal, low. 생략하면 normal입니다.\n  execution: manual(기본값) 또는 auto(자동 이어가기를 위임한 작업).\n\n본문에는 목표, 완료 조건, 관련 기억, 진행과 다음 행동, 결과를 남깁니다. 일반 문서의 체크박스는 작업으로 분류하지 않습니다."
	root.Example = "  ctm task add --scope my-workspace \"작업 제목\"\n  ctm task list --scope my-workspace\n  ctm task show --scope my-workspace task-ID\n  ctm task next --scope my-workspace --json"
	definitions := []struct{ usage, short, kind string }{
		{"add TITLE", "할 일 문서 생성", "TaskCreate"},
		{"list", "워크스페이스 작업 목록", "TaskList"},
		{"show ID", "작업의 내용과 이어갈 지점 읽기", "TaskShow"},
		{"next", "자동으로 이어갈 다음 작업 읽기", "TaskNext"},
	}
	for _, definition := range definitions {
		d := definition
		var scopeText string
		var structured bool
		cmd := &cobra.Command{Use: d.usage, Short: d.short, Args: cobra.NoArgs}
		if d.kind == "TaskCreate" {
			cmd.Long = "워크스페이스의 tasks 폴더에 작업 문서를 만들고 경로를 출력합니다. 제목은 줄바꿈 없이 1자부터 200자까지 작성합니다. 새 작업은 todo / normal / manual입니다. 반환된 문서의 목표와 완료 조건을 채우고, 작업 속성과 본문은 Markdown에서 편집합니다. 속성 값은 ctm task -h로 확인합니다."
		}
		if d.kind == "TaskNext" {
			cmd.Long = "execution: auto인 작업 중 진행 중인 일을 우선하고, 없으면 할 일을 우선순위와 ID 순서로 선택합니다. 원문과 문서 연결, 선택 이유를 반환하며 상태를 바꾸거나 에이전트를 실행하지 않습니다.\n\n진행 작업이 여러 개이거나 속성·ID에 문제가 있으면 선택을 멈춥니다. blocked, review, done과 manual 작업은 선택하지 않습니다. 파일을 직접 수정한 뒤에는 ctm refresh를 실행하세요."
		}
		if d.kind == "TaskShow" || d.kind == "TaskCreate" {
			cmd.Args = cobra.ExactArgs(1)
		}
		cmd.Flags().StringVar(&scopeText, "scope", "", "워크스페이스 이름")
		cmd.Flags().BoolVar(&structured, "json", false, "JSON 결과 출력")
		cmd.RunE = func(c *cobra.Command, args []string) error {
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
			if d.kind == "TaskShow" {
				request.Query.Target = args[0]
			}
			if d.kind == "TaskCreate" {
				request = ctm.AppRequest{Kind: d.kind, Workspace: workspace, Title: args[0]}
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
	if kind == "TaskCreate" {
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
