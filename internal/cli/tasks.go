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
