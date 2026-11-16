// Package cli defines the ctm commands and renders their results.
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
	"strings"
	"time"

	"ctm/internal/ctm"
	"github.com/spf13/cobra"
)

// runtimeError marks failures of a valid command, which need no usage text.
type runtimeError struct{ error }

type app struct {
	out  io.Writer
	home string
}

func (a *app) open() (ctm.Home, error) {
	h, err := ctm.Discover(a.home)
	if err == nil {
		err = h.Open()
	}
	if err != nil {
		return h, runtimeError{err}
	}
	return h, nil
}

func (a *app) print(structured bool, value any, text func()) error {
	if structured {
		encoder := json.NewEncoder(a.out)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		return encoder.Encode(value)
	}
	text()
	return nil
}

func (a *app) line(format string, args ...any) { fmt.Fprintf(a.out, format+"\n", args...) }

func scopeText(cmd *cobra.Command) string {
	if value, _ := cmd.Flags().GetString("scope"); cmd.Flags().Changed("scope") {
		return value
	}
	return os.Getenv("CTM_SCOPE")
}

func space(cmd *cobra.Command) (string, error) { return ctm.ParseSpace(scopeText(cmd)) }

func workspace(cmd *cobra.Command) (string, error) {
	id, err := space(cmd)
	if err == nil && id == "" {
		err = fmt.Errorf("--scope에 워크스페이스를 지정하세요")
	}
	return id, err
}

func run(err error) error {
	var re runtimeError
	if err == nil || errors.As(err, &re) {
		return err
	}
	return runtimeError{err}
}

func when(unix int64) string {
	if unix == 0 {
		return "없음"
	}
	return time.Unix(unix, 0).Format("2006-01-02")
}

var layerLabel = map[string]string{ctm.LayerNotes: "노트", ctm.LayerMemos: "메모·미확인", ctm.LayerTasks: "작업"}
var kindLabel = map[string]string{"added": "추가", "modified": "수정", "deleted": "삭제"}

func NewCommand(out, stderr io.Writer) *cobra.Command {
	a := &app{out: out}
	root := &cobra.Command{Use: "ctm", Short: "에이전트의 기억, 작업, 스킬을 한 곳에서 관리합니다", Version: ctm.Version, SilenceUsage: true, SilenceErrors: true,
		RunE: func(*cobra.Command, []string) error { return fmt.Errorf("실행할 명령을 지정하세요") }}
	root.SetOut(out)
	root.SetErr(stderr)
	root.SetVersionTemplate("ctm {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&a.home, "home", "", "기억 홈 (기본: CTM_HOME 또는 ~/.ctm/home)")
	root.Flags().BoolP("version", "V", false, "버전 출력")
	withScope := func(cmd *cobra.Command, usage string) *cobra.Command {
		cmd.Flags().String("scope", "", usage)
		return cmd
	}
	withJSON := func(cmd *cobra.Command) *bool {
		return cmd.Flags().Bool("json", false, "JSON 결과 출력")
	}
	const one = "워크스페이스 이름 (기본: CTM_SCOPE)"
	const oneOrShared = "워크스페이스 이름 또는 shared (기본: CTM_SCOPE)"

	start := withScope(&cobra.Command{Use: "start", Short: "세션을 시작할 때 읽을 작업과 기억 색인", Args: cobra.NoArgs,
		Long: "이어갈 작업, 승인된 노트의 한 줄 설명, 정리나 검토가 필요한지, 기억 사용법을 보여줍니다. 노트 본문은 설명을 보고 필요한 것만 ctm read로 읽습니다."}, one)
	startJSON := withJSON(start)
	start.RunE = func(cmd *cobra.Command, _ []string) error {
		id, err := workspace(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		summary, err := h.Start(id)
		if err != nil {
			return run(err)
		}
		guide := ctm.Guide("start", id)
		return a.print(*startJSON, struct {
			*ctm.Summary
			Guide string `json:"guide"`
		}{summary, guide}, func() {
			a.start(summary)
			a.line("\n%s", strings.TrimSpace(guide))
		})
	}

	memo := withScope(&cobra.Command{Use: "memo TEXT", Short: "다시 찾을 사실이나 결정을 메모로 남기기", Args: cobra.ExactArgs(1),
		Long: "코드나 git 기록에서 보이지 않는 사실, 결정과 그 이유를 짧게 남깁니다. 내용에는 사실, 그것을 어떻게 아는지, 함정을 적습니다. 메모는 추가만 되고, 정리할 때 노트로 올라가거나 지워집니다.\n\n" +
			"진행 중인 일의 상태는 메모가 아니라 ctm task에 남깁니다. 반복되는 절차나 항상 지킬 규칙은 메모로 남기지 말고 스킬, 자동 검사, AGENTS.md 변경을 사용자에게 제안합니다. 여러 워크스페이스에 해당하는 내용은 --scope shared로 남깁니다.",
		Example: `  ctm memo --scope my-workspace --source "사용자 발언" "staging DB는 매일 03:00에 초기화된다. 03:00 전후의 통합 테스트는 실패한다."`}, oneOrShared)
	source := memo.Flags().String("source", "", "근거: 파일 경로, 커밋, URL, 사용자 발언 등")
	memo.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := space(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		doc, err := h.Memo(id, args[0], *source)
		if err != nil {
			return run(err)
		}
		a.line("%s", doc.Path)
		return nil
	}

	search := withScope(&cobra.Command{Use: "search QUERY", Short: "노트, 메모, 작업에서 찾기", Args: cobra.ExactArgs(1),
		Long:    "띄어 쓴 단어마다 포함 여부로 찾고, 많이 맞는 문서를 먼저 보여줍니다. 조사나 어미를 뺀 낱말로 찾으면 잘 맞습니다. 결과의 경로를 ctm read로 읽습니다.",
		Example: "  ctm search --scope my-workspace \"staging 초기화\""}, "워크스페이스 이름(공용 포함), shared, all 또는 쉼표로 연결한 범위 (기본: CTM_SCOPE, 없으면 all)")
	searchJSON := withJSON(search)
	layers := search.Flags().StringSlice("layer", nil, "찾을 종류: notes, memos, tasks")
	limit := search.Flags().Int("limit", 10, "최대 결과 수")
	allTerms := search.Flags().Bool("all-terms", false, "모든 단어를 포함한 문서만")
	search.RunE = func(cmd *cobra.Command, args []string) error {
		scope, err := queryScope(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		hits, err := h.Search(args[0], scope, *layers, *limit, *allTerms)
		if err != nil {
			return run(err)
		}
		return a.print(*searchJSON, hits, func() {
			for _, hit := range hits {
				a.line("%s  [%s] %s", hit.Path, layerLabel[hit.Layer], hit.Title)
				if hit.Snippet != "" && hit.Snippet != hit.Title {
					a.line("  %d: %s", hit.Line, hit.Snippet)
				}
			}
			if len(hits) == 0 {
				a.line("찾은 문서 없음")
			}
		})
	}

	read := withScope(&cobra.Command{Use: "read PATH", Short: "문서 읽기", Args: cobra.ExactArgs(1),
		Long: "ctm start나 ctm search가 보여준 경로의 문서를 읽습니다. 노트와 메모는 승인된 내용이 나오고, 읽은 사실이 기록됩니다."}, "경로를 해석할 워크스페이스 (기본: CTM_SCOPE)")
	readJSON := withJSON(read)
	read.RunE = func(cmd *cobra.Command, args []string) error {
		id, _ := ctm.ParseSpace(scopeText(cmd))
		h, err := a.open()
		if err != nil {
			return err
		}
		doc, err := h.ReadTracked(args[0], id)
		if err != nil {
			return run(err)
		}
		return a.print(*readJSON, map[string]any{"path": doc.Path, "layer": doc.Layer, "title": doc.Title, "meta": doc.Meta, "pending": doc.Pending, "content": doc.Source}, func() {
			fmt.Fprint(a.out, doc.Source)
			if !strings.HasSuffix(doc.Source, "\n") {
				a.line("")
			}
			if doc.Pending != "" {
				a.line("\n[검토를 기다리는 변경이 있어 승인된 내용을 표시했습니다]")
			}
		})
	}

	ls := withScope(&cobra.Command{Use: "ls", Short: "문서 목록", Args: cobra.NoArgs}, "워크스페이스 이름(공용 포함), shared, all (기본: CTM_SCOPE, 없으면 all)")
	lsJSON := withJSON(ls)
	lsLayers := ls.Flags().StringSlice("layer", nil, "보일 종류: notes, memos, tasks")
	ls.RunE = func(cmd *cobra.Command, _ []string) error {
		scope, err := queryScope(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		view, err := h.Load(scope)
		if err != nil {
			return run(err)
		}
		docs := []*ctm.Doc{}
		for _, doc := range view.Docs {
			if len(*lsLayers) == 0 || contains(*lsLayers, doc.Layer) {
				docs = append(docs, doc)
			}
		}
		return a.print(*lsJSON, docs, func() {
			for _, doc := range docs {
				a.line("%s  %s", doc.Path, doc.Title)
			}
			if len(docs) == 0 {
				a.line("문서 없음")
			}
		})
	}

	info := &cobra.Command{Use: "info", Short: "기억 홈의 위치", Args: cobra.NoArgs}
	infoJSON := withJSON(info)
	info.RunE = func(*cobra.Command, []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		value := h.Info()
		return a.print(*infoJSON, value, func() {
			a.line("홈: %s\n공용: %s\n워크스페이스: %s\n스킬: %s", value["home"], value["shared"], value["workspaces"], value["skills"])
		})
	}

	check := withScope(&cobra.Command{Use: "check", Short: "형식에 맞지 않는 노트와 작업 찾기", Args: cobra.NoArgs}, "워크스페이스 이름(공용 포함), shared, all (기본: CTM_SCOPE, 없으면 all)")
	checkJSON := withJSON(check)
	check.RunE = func(cmd *cobra.Command, _ []string) error {
		scope, err := queryScope(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		problems, err := h.Check(scope)
		if err != nil {
			return run(err)
		}
		return a.print(*checkJSON, problems, func() {
			for _, problem := range problems {
				a.line("%s: %s", problem.Path, problem.Message)
			}
			if len(problems) == 0 {
				a.line("문제 없음")
			}
		})
	}

	setup := &cobra.Command{Use: "setup", Short: "작업 폴더에서 ctm을 쓰기 위한 설정 안내", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			h, err := a.open()
			if err != nil {
				return err
			}
			_ = h
			fmt.Fprint(a.out, ctm.Setup())
			return nil
		}}

	var host string
	var port int
	web := &cobra.Command{Use: "web", Short: "기억과 검토 결과를 보는 웹 화면 실행", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if net.ParseIP(host) == nil || port < 0 || port > 65535 {
				return fmt.Errorf("수신 주소와 포트를 확인하세요")
			}
			h, err := ctm.Discover(a.home)
			if err != nil {
				return runtimeError{err}
			}
			return run(ctm.Serve(cmd.Context(), h, host, port, HelpPages(), func(address string) { a.line("%s", address) }))
		}}
	web.Flags().StringVar(&host, "host", "127.0.0.1", "수신 주소")
	web.Flags().IntVar(&port, "port", 7420, "포트")

	root.AddCommand(start, memo, search, read, ls, a.taskCommand(), a.tidyCommand(), a.reviewCommand(), a.skillCommand(), setup, info, check, web)
	root.InitDefaultHelpCmd()
	return root
}

func queryScope(cmd *cobra.Command) (ctm.Scope, error) {
	text := scopeText(cmd)
	if text == "" {
		return ctm.Scope{All: true}, nil
	}
	return ctm.ParseScope(text)
}

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

func (a *app) start(s *ctm.Summary) {
	a.line("워크스페이스: %s", s.Workspace)
	a.line("\n작업")
	for _, task := range s.Tasks {
		a.taskLine(task)
	}
	if len(s.Tasks) == 0 {
		a.line("- 없음")
	}
	index := func(title string, notes []ctm.NoteLine, more int) {
		if len(notes) == 0 {
			return
		}
		a.line("\n%s", title)
		for _, note := range notes {
			a.line("- %s — %s", note.Path, note.Description)
		}
		if more > 0 {
			a.line("- 외 %d개는 ctm search로 찾습니다", more)
		}
	}
	index("노트 (경로 — 언제 필요한지). 필요한 것만 ctm read로 읽습니다.", s.Notes, s.NotesMore)
	index("공용 노트", s.Shared, s.SharedMore)
	if len(s.Notes) == 0 && len(s.Shared) == 0 {
		a.line("\n노트 없음")
	}
	if s.Memos > 0 {
		a.line("\n메모 %d개 (다시 읽힌 것 %d개). ctm search로 찾습니다.", s.Memos, s.ReusedMemos)
	}
	switch s.Tidy {
	case "due":
		a.line("정리 필요: %s. 요청받은 일을 마친 뒤 서브에이전트에게 ctm tidy start --scope %s로 정리하게 하세요.", s.TidyReason, s.Workspace)
	case "in_progress":
		a.line("정리: %s. ctm tidy start --scope %s로 이어서 하거나 ctm tidy cancel로 그만둡니다.", s.TidyReason, s.Workspace)
	}
	if s.PendingReview > 0 {
		a.line("검토 대기 %d건. 이 변경을 만든 세션이 아니면 서브에이전트에게 ctm review start --scope %s로 검토하게 하세요.", s.PendingReview, s.Workspace)
	}
}

func (a *app) taskLine(task ctm.Task) {
	owner := ""
	if task.Owner != "" {
		owner = " @" + task.Owner
	}
	a.line("- %s [%s·%s]%s %s", task.ID, task.Status, task.Priority, owner, task.Title)
	if task.Next != "" {
		a.line("  다음: %s", task.Next)
	}
	if task.Problem != "" {
		a.line("  문제: %s (%s)", task.Problem, task.Path)
	}
}

// HelpPages renders every public command's help for the viewer.
func HelpPages() []ctm.HelpPage {
	root := NewCommand(io.Discard, io.Discard)
	pages := []ctm.HelpPage{}
	var collect func(*cobra.Command)
	collect = func(cmd *cobra.Command) {
		if !cmd.Hidden && cmd.Name() != "help" {
			cmd.InitDefaultHelpFlag()
			var text bytes.Buffer
			cmd.SetOut(&text)
			_ = cmd.Help()
			pages = append(pages, ctm.HelpPage{Command: cmd.CommandPath(), Content: text.String()})
		}
		for _, child := range cmd.Commands() {
			collect(child)
		}
	}
	collect(root)
	return pages
}

// Run executes one command line and returns the process exit code.
func Run(ctx context.Context, args []string, out, stderr io.Writer) int {
	root := NewCommand(out, stderr)
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, err)
	var re runtimeError
	if errors.As(err, &re) {
		return 1
	}
	fmt.Fprintln(stderr, "사용법은 -h로 확인합니다.")
	return 2
}
