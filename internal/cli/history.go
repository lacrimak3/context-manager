package cli

import (
	"fmt"
	"io"

	"ctm/internal/ctm"
	"github.com/spf13/cobra"
)

func historyCommand(out io.Writer) *cobra.Command {
	var structured bool
	var limit, offset int
	history := &cobra.Command{Use: "history DOCUMENT", Short: "문서의 변경 이력 조회", Args: cobra.ExactArgs(1)}
	history.Flags().BoolVar(&structured, "json", false, "JSON 결과 출력")
	history.Flags().IntVar(&limit, "limit", 20, "최대 기록 수")
	history.Flags().IntVar(&offset, "offset", 0, "건너뛸 기록 수")
	run := func(kind string, request ctm.HistoryRequest, json bool) error {
		value, e := ctm.Request(ctm.AppRequest{Kind: "History", History: request})
		if e != nil {
			if json {
				_ = jsonPrint(out, map[string]any{"error": e.Error()})
			}
			return runtimeError{e}
		}
		if e = Print(out, kind, value, json); e != nil {
			return runtimeError{e}
		}
		return nil
	}
	history.RunE = func(_ *cobra.Command, args []string) error {
		if limit < 1 || limit > 1000 || offset < 0 || offset > 1000000 {
			return fmt.Errorf("기록 수는 1부터 1000까지 지정하세요")
		}
		return run("History", ctm.HistoryRequest{Operation: "list", Path: args[0], Limit: limit, Cursor: offset}, structured)
	}
	for _, d := range []struct {
		usage, description, operation, kind string
		count                               int
	}{
		{"restore DOCUMENT REVISION", "문서를 기록된 버전으로 복원", "restore", "HistoryRestore", 2},
		{"show DOCUMENT REVISION", "기록된 버전의 원문 읽기", "show", "HistoryShow", 2},
		{"diff DOCUMENT BEFORE AFTER", "문서의 두 버전 비교", "diff", "HistoryDiff", 3},
	} {
		var json bool
		cmd := &cobra.Command{Use: d.usage, Short: d.description, Args: cobra.ExactArgs(d.count)}
		cmd.Flags().BoolVar(&json, "json", false, "JSON 결과 출력")
		cmd.RunE = func(_ *cobra.Command, args []string) error {
			r := ctm.HistoryRequest{Operation: d.operation, Path: args[0]}
			if d.operation != "diff" {
				r.Revision = args[1]
			} else {
				r.Before, r.After = args[1], args[2]
			}
			return run(d.kind, r, json)
		}
		history.AddCommand(cmd)
	}
	return history
}
