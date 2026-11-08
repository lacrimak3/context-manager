package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"ctm/internal/ctm"
	"github.com/spf13/cobra"
)

type runtimeError struct{ error }

func jsonPrint(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	e.SetEscapeHTML(false)
	return e.Encode(v)
}
func object(v any) map[string]any { x, _ := v.(map[string]any); return x }
func text(v any) string           { s, _ := v.(string); return s }
func Print(w io.Writer, kind string, v any, structured bool) error {
	if structured {
		return jsonPrint(w, v)
	}
	switch kind {
	case "TaskCreate", "TaskUpdate", "TaskList", "TaskShow", "TaskNext":
		return printTasks(w, kind, v)
	case "Guide":
		if content, ok := object(v)["content"].(string); ok {
			_, e := fmt.Fprintln(w, content)
			return e
		}
		for _, topic := range object(v)["topics"].([]ctm.GuideTopic) {
			if _, e := fmt.Fprintf(w, "ctm guide %s  %s\n", topic.Topic, topic.Title); e != nil {
				return e
			}
		}
		return nil
	case "Setup":
		_, e := fmt.Fprintln(w, object(v)["instructions"])
		return e
	case "Create":
		x := object(v)
		if _, e := fmt.Fprintf(w, "워크스페이스 기억: %s\n시작 문서: %s\n", text(x["path"]), text(x["context_path"])); e != nil {
			return e
		}
		if warning := text(x["warning"]); warning != "" {
			_, e := fmt.Fprintln(w, warning)
			return e
		}
		return nil
	case "History":
		for _, item := range object(v)["items"].([]any) {
			x := object(item)
			revision := text(x["revision"])
			if len(revision) > 10 {
				revision = revision[:10]
			}
			at, _ := strconv.ParseInt(fmt.Sprint(x["recorded_at"]), 10, 64)
			if _, e := fmt.Fprintf(w, "%s  %s  %s\n", revision, time.Unix(at, 0).Local().Format("2006-01-02 15:04:05"), text(x["change"])); e != nil {
				return e
			}
		}
		if len(object(v)["items"].([]any)) == 0 {
			if _, e := fmt.Fprintln(w, "기록된 이력 없음"); e != nil {
				return e
			}
		}
		if next := object(v)["next_cursor"]; next != nil {
			if _, e := fmt.Fprintf(w, "다음 기록: --offset %v\n", next); e != nil {
				return e
			}
		}
		if object(v)["pending"] == true {
			_, e := fmt.Fprintln(w, "아직 기록되지 않은 변경 있음")
			return e
		}
		return nil
	case "HistoryRestore":
		label := "복원했습니다"
		if object(v)["changed"] == false {
			label = "이미 같은 내용입니다"
		}
		if _, e := fmt.Fprintf(w, "%s: %s\n", label, text(object(v)["path"])); e != nil {
			return e
		}
		if warning := text(object(v)["warning"]); warning != "" {
			_, e := fmt.Fprintln(w, warning)
			return e
		}
		return nil
	case "HistoryShow":
		if object(v)["exists"] == false {
			_, e := fmt.Fprintln(w, "이 시점에는 문서가 없습니다")
			return e
		}
		_, e := fmt.Fprint(w, text(object(v)["content"]))
		return e
	case "HistoryDiff":
		_, e := fmt.Fprint(w, text(object(v)["diff"]))
		return e
	case "Read":
		_, e := fmt.Fprint(w, text(object(v)["content"]))
		return e
	case "Search", "Ls":
		for _, item := range v.([]any) {
			x := object(item)
			if _, e := fmt.Fprintf(w, "%s  %s\n", text(x["path"]), text(x["title"])); e != nil {
				return e
			}
			if content, ok := x["content"].(string); ok {
				if _, e := fmt.Fprintf(w, "%s:%v\n%s\n\n", text(x["path"]), x["line"], content); e != nil {
					return e
				}
			}
		}
		return nil
	case "Links", "Backlinks":
		for _, item := range v.([]any) {
			x := object(item)
			r := object(x["resolution"])
			target := text(r["path"])
			if target == "" {
				target = text(x["target"])
			}
			if _, e := fmt.Fprintf(w, "%s:%v → %s [%s]\n%s\n\n", text(x["source"]), x["line"], target, text(r["status"]), text(x["context"])); e != nil {
				return e
			}
		}
		return nil
	}
	return jsonPrint(w, v)
}
func NewCommand(out, stderr io.Writer) *cobra.Command {
	root := &cobra.Command{Use: "ctm", Short: "워크스페이스 기억을 검색하고 연결된 문서를 읽습니다", Version: ctm.Version, SilenceUsage: true, SilenceErrors: true, RunE: func(_ *cobra.Command, _ []string) error { return fmt.Errorf("실행할 명령을 지정하세요") }}
	root.SetOut(out)
	root.SetErr(stderr)
	root.SetVersionTemplate("ctm {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.InitDefaultHelpFlag()
	root.Flags().BoolP("version", "V", false, "버전 출력")
	root.InitDefaultVersionFlag()
	var home, host string
	var port int
	web := &cobra.Command{Use: "web", Short: "웹 실행", Args: cobra.NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		if net.ParseIP(host) == nil || port < 0 || port > 65535 {
			return fmt.Errorf("수신 주소와 포트를 확인하세요")
		}
		l, e := ctm.Discover(home)
		if e == nil {
			e = ctm.Serve(c.Context(), l, host, port, HelpPages(), func(s string) { fmt.Fprintln(out, s) })
		}
		if e != nil {
			return runtimeError{e}
		}
		return nil
	}}
	web.Flags().StringVar(&home, "home", "", "기억 홈")
	web.Flags().StringVar(&host, "host", "127.0.0.1", "수신 주소")
	web.Flags().IntVar(&port, "port", 7420, "포트")
	root.AddCommand(web)
	commands := []struct {
		name, usage, description, kind string
		query, document                bool
	}{
		{"setup", "setup", "워크스페이스 기억 설정 안내", "Setup", false, false}, {"info", "info", "기억 홈과 폴더 위치 확인", "Info", false, false}, {"guide", "guide [TOPIC]", "안내 문서 목록 또는 선택한 문서 읽기", "Guide", false, false},
		{"create", "create WORKSPACE_ID", "워크스페이스 기억과 context.md 생성", "Create", false, false},
		{"read", "read DOCUMENT", "문서 또는 섹션 읽기", "Read", true, true}, {"links", "links DOCUMENT", "문서가 연결한 대상과 문맥 조회", "Links", true, true}, {"backlinks", "backlinks DOCUMENT", "문서를 연결한 다른 문서와 문맥 조회", "Backlinks", true, true}, {"resolve", "resolve DOCUMENT", "문서 이름이 가리키는 실제 대상 확인", "Resolve", true, true},
		{"search", "search [QUERY]", "관련 문서 검색", "Search", true, false}, {"check", "check", "문서 속성과 연결 문제 확인", "Check", true, false}, {"ls", "ls", "선택한 범위의 문서 목록 조회", "Ls", true, false}, {"status", "status", "실행 상태 확인", "Status", false, false}, {"refresh", "refresh", "현재 기억 파일을 다시 읽기", "Refresh", false, false}, {"tokens", "tokens TEXT", "검색어 확인", "Tokens", false, false},
	}
	for _, definition := range commands {
		d := definition
		var structured, content, allTerms bool
		var scopeText, from string
		var filter string
		limit := 10
		cmd := &cobra.Command{Use: d.usage, Short: d.description, Hidden: d.name == "status" || d.name == "tokens", Args: cobra.NoArgs}
		if d.document || d.name == "tokens" || d.name == "create" {
			cmd.Args = cobra.ExactArgs(1)
		}
		if d.name == "guide" {
			cmd.Args = cobra.MaximumNArgs(1)
			cmd.Long = "인자 없이 실행하면 참고 문서 목록을 보여줍니다. 문서를 선택하면 그 내용을 읽습니다."
			cmd.Example = "  ctm guide links"
		}
		cmd.Flags().BoolVar(&structured, "json", false, "JSON 결과 출력")
		if d.query {
			cmd.Flags().StringVar(&scopeText, "scope", "", "조회 범위: 워크스페이스 이름, shared, all 또는 쉼표로 연결한 범위")
		}
		if d.document {
			cmd.Flags().StringVar(&from, "from", "", "경로와 이름을 해석할 기준 문서")
		}
		if d.name == "search" {
			cmd.Flags().BoolVar(&content, "content", false, "검색 결과의 본문과 주변 문맥 포함")
			cmd.Flags().IntVar(&limit, "limit", 10, "최대 결과 수")
			cmd.Flags().BoolVar(&allTerms, "all-terms", false, "입력한 모든 검색어를 포함하는 결과")
			cmd.Args = cobra.MaximumNArgs(1)
			cmd.Flags().StringVar(&filter, "filter", "", "속성 조건식 (조건을 & 또는 |로 연결)")
			cmd.Long = d.description + ". 검색어 또는 --filter 조건을 지정하세요.\n\n" +
				"필터 문법: --filter '키=값 & 키=값'\n" +
				"&는 모든 조건, |는 하나 이상 일치입니다. 한 식에서 두 기호를 섞지 않습니다.\n" +
				"배열은 순서와 무관하게 지정한 값을 모두 포함해야 합니다.\n" +
				"값은 문자열 또는 JSON이며, 값 안의 기호는 \"A & B\"처럼 감쌉니다.\n\n" +
				"문서 속성 → 필터 조건 예:\n" +
				"  owner: {name: agent} → /owner/name=agent\n" +
				"  tags: [go, ctm] → tags=[\"go\",\"ctm\"]"
			cmd.Example = "  ctm search --scope my-workspace 인증 --filter status=todo --limit 5\n" +
				"  ctm search --scope my-workspace --filter 'status=todo | status=doing'"
		}
		cmd.RunE = func(c *cobra.Command, args []string) error {
			var value any
			var err error
			if d.kind == "Guide" {
				if len(args) == 0 {
					value = map[string]any{"topics": ctm.GuideTopics()}
				} else {
					topic := args[0]
					s, e := ctm.Guide(topic)
					err = e
					value = map[string]any{"content": s}
				}
			} else {
				req := ctm.AppRequest{Kind: d.kind}
				if d.kind == "Create" {
					req.Workspace = args[0]
				}
				if d.query || d.kind == "Tokens" {
					scope := ctm.DefaultScope()
					if d.query {
						raw, selected := scopeText, c.Flags().Changed("scope")
						if !selected {
							raw, selected = os.LookupEnv("CTM_SCOPE")
						}
						if selected {
							scope, err = ctm.ParseScope(raw)
							if err != nil {
								return err
							}
						}
					}
					if c.Flags().Changed("filter") && strings.TrimSpace(filter) == "" {
						return fmt.Errorf("--filter에 조건을 입력하세요")
					}
					if err := ctm.ValidateAttributeFilter(filter); err != nil {
						return err
					}
					q := ctm.Query{Kind: d.kind, Limit: limit, Content: content, AllTerms: allTerms, Filter: filter}
					if d.document {
						q.Target = args[0]
						if c.Flags().Changed("from") {
							q.From = &from
						}
					}
					if (d.kind == "Search" || d.kind == "Tokens") && len(args) > 0 {
						q.Text = args[0]
					}
					if d.kind == "Search" && strings.TrimSpace(q.Text) == "" && strings.TrimSpace(filter) == "" {
						return fmt.Errorf("검색어 또는 --filter 조건을 입력하세요")
					}
					if d.kind == "Search" && (limit < 1 || limit > 1000) {
						return fmt.Errorf("결과 수는 1부터 1000까지 지정하세요")
					}
					req = ctm.AppRequest{Kind: "Query", Query: q, Scope: scope}
				}
				value, err = ctm.Request(req)
			}
			if err != nil {
				if structured {
					_ = jsonPrint(out, map[string]any{"error": err.Error()})
				}
				return runtimeError{err}
			}
			if err = Print(out, d.kind, value, structured); err != nil {
				return runtimeError{err}
			}
			return nil
		}
		root.AddCommand(cmd)
	}
	root.AddCommand(historyCommand(out))
	root.AddCommand(taskCommand(out))
	root.InitDefaultHelpCmd()
	return root
}
func HelpPages() []ctm.HelpPage {
	r := NewCommand(io.Discard, io.Discard)
	pages := []ctm.HelpPage{}
	all := []*cobra.Command{}
	var collect func(*cobra.Command)
	collect = func(c *cobra.Command) {
		all = append(all, c)
		for _, child := range c.Commands() {
			collect(child)
		}
	}
	collect(r)
	for _, c := range all {
		if c.Hidden || c.Name() == "help" {
			continue
		}
		c.InitDefaultHelpFlag()
		var b bytes.Buffer
		c.SetOut(&b)
		_ = c.Help()
		pages = append(pages, ctm.HelpPage{Command: c.CommandPath(), Content: b.String()})
	}
	return pages
}
func Run(ctx context.Context, args []string, out, stderr io.Writer) int {
	r := NewCommand(out, stderr)
	if len(args) > 0 && strings.HasPrefix(args[0], "-") {
		name, _, _ := strings.Cut(args[0], "=")
		if name != "-h" && name != "--help" && name != "-V" && name != "--version" {
			fmt.Fprintf(stderr, "알 수 없는 옵션: %s\nUsage:\n%s", args[0], r.UsageString())
			return 2
		}
	}
	r.SetArgs(args)
	e := r.ExecuteContext(ctx)
	if e == nil {
		return 0
	}
	var re runtimeError
	if errors.As(e, &re) {
		fmt.Fprintln(stderr, e)
		return 1
	}
	fmt.Fprintln(stderr, e)
	fmt.Fprintln(stderr, "Usage:")
	fmt.Fprint(stderr, strings.TrimRight(r.UsageString(), "\n")+"\n")
	return 2
}
