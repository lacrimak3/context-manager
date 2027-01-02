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
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ctm/internal/api"
	"ctm/internal/client"
	"ctm/internal/protocol"
	"ctm/internal/web"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type runtimeError struct{ error }

type app struct {
	out      io.Writer
	home     string
	hostFlag string
	cfg      Config
	mu       sync.Mutex
	conns    []protocol.Backend
}

func (a *app) track(b protocol.Backend) {
	a.mu.Lock()
	a.conns = append(a.conns, b)
	a.mu.Unlock()
}

func (a *app) closeAll() {
	a.mu.Lock()
	list := a.conns
	a.conns = nil
	a.mu.Unlock()
	for _, b := range list {
		_ = b.Close()
	}
}

func resolveLocalHomeDir(explicit string) (string, error) {
	dir := strings.TrimSpace(explicit)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("CTM_HOME"))
	}
	if dir == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(user, ".ctm", "home")
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(user, strings.TrimPrefix(dir, "~"))
	}
	return filepath.Abs(dir)
}

func (a *app) explicitHost(cmd *cobra.Command) string {
	if cmd != nil && cmd.Flags().Changed("host") {
		return strings.TrimSpace(a.hostFlag)
	}
	if strings.TrimSpace(a.hostFlag) != "" {
		return strings.TrimSpace(a.hostFlag)
	}
	return strings.TrimSpace(os.Getenv("CTM_HOST"))
}

func (a *app) resolveHostAndScope(cmd *cobra.Command) (hostID, scope string, bound bool, err error) {
	expHost := a.explicitHost(cmd)
	if cmd != nil && cmd.Flags().Changed("scope") {
		val, _ := cmd.Flags().GetString("scope")
		if expHost != "" {
			return expHost, val, false, nil
		}
		hID, _, _, err := client.ResolveHostAndBinding("", "")
		if err != nil {
			return "", "", false, err
		}
		return hID, val, false, nil
	}
	if val := strings.TrimSpace(os.Getenv("CTM_SCOPE")); val != "" {
		if expHost != "" {
			return expHost, val, false, nil
		}
		hID, _, _, err := client.ResolveHostAndBinding("", "")
		if err != nil {
			return "", "", false, err
		}
		return hID, val, false, nil
	}
	hID, b, ok, err := client.ResolveHostAndBinding(expHost, "")
	if err != nil {
		return "", "", false, err
	}
	if ok && protocol.ValidateWorkspace(b.Workspace) == nil {
		return hID, b.Workspace, true, nil
	}
	return hID, "", false, nil
}

func (a *app) openHost(ctx context.Context, hostID string) (protocol.Backend, string, error) {
	homeDir, err := resolveLocalHomeDir(a.home)
	if err != nil {
		return nil, "", runtimeError{err}
	}
	if strings.TrimSpace(hostID) == "" {
		hf, err := client.LoadHosts()
		if err != nil {
			return nil, "", runtimeError{err}
		}
		hostID = hf.Default
	}
	b, err := client.DialServerRPC(ctx, homeDir, hostID, a.cfg.StartServer)
	if err != nil {
		return nil, "", runtimeError{err}
	}
	a.track(b)
	return b, hostID, nil
}

func (a *app) open(ctx context.Context, cmd *cobra.Command) (protocol.Backend, string, error) {
	hostID, _, _, err := a.resolveHostAndScope(cmd)
	if err != nil {
		return nil, "", runtimeError{err}
	}
	if a.home != "" && a.explicitHost(cmd) == "" {
		hostID = client.LocalHostID
	}
	return a.openHost(ctx, hostID)
}

func (a *app) openLocal(ctx context.Context) (protocol.Backend, error) {
	b, _, err := a.openHost(ctx, client.LocalHostID)
	return b, err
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

func (a *app) explicitScopeText(cmd *cobra.Command) string {
	if value, _ := cmd.Flags().GetString("scope"); cmd.Flags().Changed("scope") {
		return value
	}
	return os.Getenv("CTM_SCOPE")
}

func (a *app) space(cmd *cobra.Command) (string, error) {
	_, sc, _, err := a.resolveHostAndScope(cmd)
	if err != nil {
		return "", runtimeError{err}
	}
	return protocol.ParseSpace(sc)
}

func (a *app) workspace(cmd *cobra.Command) (string, error) {
	_, sc, _, err := a.resolveHostAndScope(cmd)
	if err != nil {
		return "", runtimeError{err}
	}
	if strings.TrimSpace(sc) == "" {
		return "", fmt.Errorf("--scope에 워크스페이스를 지정하세요")
	}
	id, err := protocol.ParseSpace(sc)
	if err == nil && id == "" {
		err = fmt.Errorf("--scope에 워크스페이스를 지정하세요")
	}
	return id, err
}

func (a *app) optionalSpace(cmd *cobra.Command) (string, error) {
	_, sc, _, err := a.resolveHostAndScope(cmd)
	if err != nil {
		return "", runtimeError{err}
	}
	text := strings.TrimSpace(sc)
	if text == "" {
		return "", nil
	}
	return protocol.ParseSpace(text)
}

func run(err error) error {
	var re runtimeError
	if err == nil || errors.As(err, &re) {
		return err
	}
	return runtimeError{err}
}

func parseMetaFlags(items []string) (map[string][]string, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := map[string][]string{}
	for _, raw := range items {
		key, val, ok := strings.Cut(raw, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("--meta는 key=value 형식으로 지정하세요: %s", raw)
		}
		out[key] = append(out[key], strings.TrimSpace(val))
	}
	return out, nil
}

func parseWriteMetaFlags(items []string) (map[string]any, []string, error) {
	if len(items) == 0 {
		return nil, nil, nil
	}
	vals := map[string][]string{}
	unset := []string{}
	for _, raw := range items {
		key, val, ok := strings.Cut(raw, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, nil, fmt.Errorf("--meta는 key=value 형식으로 지정하세요: %s", raw)
		}
		val = strings.TrimSpace(val)
		if val == "" {
			unset = append(unset, key)
			delete(vals, key)
			continue
		}
		vals[key] = append(vals[key], val)
	}
	set := map[string]any{}
	for key, list := range vals {
		if len(list) == 1 {
			set[key] = list[0]
		} else {
			set[key] = list
		}
	}
	if len(set) == 0 {
		set = nil
	}
	return set, unset, nil
}

func bridgeStdio(ctx context.Context, homeDir string, starter client.StartServerFunc) error {
	conn, err := client.DialServerRaw(ctx, homeDir, client.LocalHostID, starter)
	if err != nil {
		return err
	}
	defer conn.Close()
	errCh := make(chan error, 2)
	go func() {
		_, cpErr := io.Copy(conn, os.Stdin)
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		errCh <- cpErr
	}()
	go func() {
		_, cpErr := io.Copy(os.Stdout, conn)
		errCh <- cpErr
	}()
	select {
	case <-ctx.Done():
		return nil
	case err := <-errCh:
		return err
	}
}

func newCommand(out, stderr io.Writer, cfg Config) (*cobra.Command, *app) {
	a := &app{out: out, cfg: cfg}
	root := &cobra.Command{
		Use:           "ctm",
		Short:         "마크다운 문서, OKF 규약, 플러그인, 스킬을 한 곳에서 관리합니다",
		Version:       protocol.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          func(*cobra.Command, []string) error { return fmt.Errorf("실행할 명령을 지정하세요") },
	}
	root.SetOut(out)
	root.SetErr(stderr)
	root.SetVersionTemplate("ctm {{.Version}}\n")
	root.SetUsageTemplate(strings.Replace(root.UsageTemplate(), "{{if .HasAvailableInheritedFlags}}\n\nGlobal Flags:\n{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}", "", 1))
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&a.home, "home", "", "사용할 로컬 홈 폴더 지정")
	root.PersistentFlags().StringVarP(&a.hostFlag, "host", "S", "", "사용할 홈(호스트) 이름 지정 (기본: CTM_HOST 또는 자동 해석)")
	root.Flags().BoolP("version", "V", false, "버전 출력")
	withScope := func(cmd *cobra.Command, usage string) *cobra.Command {
		cmd.Flags().String("scope", "", usage)
		return cmd
	}
	withJSON := func(cmd *cobra.Command) *bool {
		return cmd.Flags().Bool("json", false, "JSON 결과 출력")
	}
	const oneOrShared = "워크스페이스 이름 또는 shared (기본: CTM_SCOPE 또는 현재 폴더 바인딩)"
	const queryUsage = "워크스페이스 이름(공용 포함), shared, all 또는 쉼표로 연결한 범위 (기본: CTM_SCOPE 또는 현재 폴더 바인딩, 없으면 all; 바인딩된 폴더에서 전체 검색은 --scope all)"
	const listUsage = "워크스페이스 이름, shared, all 또는 쉼표로 연결한 범위 (기본: CTM_SCOPE 또는 현재 폴더 바인딩, 없으면 all; 바인딩된 폴더에서 전체 목록은 --scope all)"
	const pathScopeUsage = "경로를 해석할 워크스페이스 (기본: CTM_SCOPE 또는 현재 폴더 바인딩)"

	start := withScope(&cobra.Command{Use: "start", Short: "세션 시작 진입 문서와 필수 지침", Args: cobra.NoArgs,
		Long: "워크스페이스 진입 문서(knowledge/workspaces/<워크스페이스>/start.md)와 필수 지침을 보여줍니다.\n" +
			"--scope와 CTM_SCOPE가 없으면 현재 폴더나 상위 폴더에 연결된 홈과 워크스페이스를 찾습니다."}, "워크스페이스 이름 (기본: CTM_SCOPE 또는 현재 폴더 바인딩)")
	startJSON := withJSON(start)
	startIfBound := start.Flags().Bool("if-bound", false, "연결된 워크스페이스가 있을 때만 출력")
	start.RunE = func(cmd *cobra.Command, _ []string) error {
		if *startIfBound && cmd.Flags().Changed("scope") {
			return fmt.Errorf("--scope와 --if-bound는 함께 지정할 수 없습니다")
		}
		var id string
		var hostID string
		if strings.TrimSpace(a.explicitScopeText(cmd)) != "" {
			var err error
			hostID, _, _, err = a.resolveHostAndScope(cmd)
			if err != nil {
				return run(err)
			}
			id, err = a.workspace(cmd)
			if err != nil {
				return err
			}
		} else {
			var b client.Binding
			var found bool
			var err error
			hostID, b, found, err = client.ResolveHostAndBinding(a.explicitHost(cmd), "")
			if err != nil {
				return run(err)
			}
			if !found {
				if *startIfBound {
					return nil
				}
				return fmt.Errorf("--scope에 워크스페이스를 지정하거나 ctm bind set으로 현재 폴더를 바인딩하세요")
			}
			if err := protocol.ValidateWorkspace(b.Workspace); err != nil {
				return run(err)
			}
			id = b.Workspace
		}
		if a.home != "" && a.explicitHost(cmd) == "" {
			hostID = client.LocalHostID
		}
		backend, _, err := a.openHost(cmd.Context(), hostID)
		if err != nil {
			return err
		}
		summary, err := backend.Start(cmd.Context(), id)
		if err != nil {
			return run(err)
		}
		bg, err := backend.BuiltinGuides(cmd.Context(), id)
		if err != nil {
			return run(err)
		}
		guide := bg.StartGuide
		return a.print(*startJSON, struct {
			*protocol.Summary
			Guide string `json:"guide"`
		}{summary, guide}, func() {
			fmt.Fprint(a.out, protocol.FormatStart(summary, guide))
		})
	}

	search := withScope(&cobra.Command{Use: "search [QUERY]", Short: "문서 검색", Args: cobra.MaximumNArgs(1),
		Long:    "knowledge/ 아래 문서에서 낱말과 프론트매터 필터로 검색합니다. done·deprecated 문서는 기본 제외됩니다. 인라인 문법(scope:, type:, trust:, status:, tag:/#tag, [key], [key:val], include:done, include:deprecated, match:all)을 지원합니다.",
		Example: "  ctm search \"staging 초기화\"\n  ctm search --type task --status todo\n  ctm search \"[x-spec:auth] #ops\"\n  ctm search \"[x-spec]\"\n  ctm search --meta x-priority=high --type task"}, queryUsage)
	searchJSON := withJSON(search)
	searchTypes := search.Flags().StringSlice("type", nil, "문서 종류 필터 (예: concept, spec, task)")
	searchTrust := search.Flags().String("trust", "", "확인 상태 필터: human-reviewed, machine-confirmed, unverified, verified, demoted, stale")
	searchTags := search.Flags().StringSlice("tag", nil, "태그 필터")
	searchStatus := search.Flags().String("status", "", "상태 필터")
	searchMeta := search.Flags().StringArray("meta", nil, "프론트매터 필터 (key=value, 여러 번 지정)")
	searchDone := search.Flags().Bool("include-done", false, "완료(done) 문서 포함")
	searchDeprecated := search.Flags().Bool("include-deprecated", false, "폐기(deprecated) 문서 포함")
	searchLimit := search.Flags().Int("limit", protocol.DefaultSearchLimit, "최대 결과 수")
	searchAllTerms := search.Flags().Bool("all-terms", false, "모든 단어를 포함한 문서만")
	searchExpandHops := search.Flags().Int("expand-hops", 0, "관계 그래프 확장 홉 수 (0 또는 1)")
	search.RunE = func(cmd *cobra.Command, args []string) error {
		scope, err := a.queryScope(cmd)
		if err != nil {
			return err
		}
		metaFilters, err := parseMetaFlags(*searchMeta)
		if err != nil {
			return err
		}
		query := ""
		if len(args) == 1 {
			query = args[0]
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		res, err := b.Search(cmd.Context(), protocol.SearchOptions{
			Query:             query,
			Scope:             scope,
			Types:             *searchTypes,
			Trust:             *searchTrust,
			Tags:              *searchTags,
			Status:            *searchStatus,
			Meta:              metaFilters,
			IncludeDone:       *searchDone,
			IncludeDeprecated: *searchDeprecated,
			Limit:             *searchLimit,
			AllTerms:          *searchAllTerms,
			ExpandHops:        *searchExpandHops,
		})
		if err != nil {
			return run(err)
		}
		return a.print(*searchJSON, res, func() {
			for _, hit := range res.Items {
				parts := []string{}
				if hit.Type != "" {
					parts = append(parts, hit.Type)
				}
				if hit.Status != "" {
					parts = append(parts, hit.Status)
				}
				if badge := protocol.TrustBadge(hit.Trust, hit.Demoted, hit.Stale); badge != "" {
					parts = append(parts, badge)
				}
				if hit.GraphExpanded {
					parts = append(parts, "graph+1hop")
				}
				a.line("%s  [%s] %s", hit.Path, strings.Join(parts, " · "), hit.Title)
				if len(hit.ViaEdges) > 0 {
					viaParts := make([]string, 0, len(hit.ViaEdges))
					for _, edge := range hit.ViaEdges {
						viaParts = append(viaParts, fmt.Sprintf("%s(%s) <- %s", edge.Type, edge.Direction, edge.From))
					}
					a.line("  via: %s", strings.Join(viaParts, ", "))
				}
				if hit.Snippet != "" && hit.Snippet != hit.Title {
					if hit.Line > 0 {
						a.line("  %d: %s", hit.Line, hit.Snippet)
					} else {
						a.line("  %s", hit.Snippet)
					}
				}
			}
			if res.Total > len(res.Items) {
				a.line("총 %d건 중 %d건 표시", res.Total, len(res.Items))
			}
			if len(res.EpistemicAlerts) > 0 {
				a.line("\n[관계 경고]")
				for _, alert := range res.EpistemicAlerts {
					title := alert.Target
					if alert.TargetTitle != "" {
						title = fmt.Sprintf("%s (%s)", alert.TargetTitle, alert.Target)
					}
					a.line("- [%s] %s -> %s", alert.Type, alert.Path, title)
				}
			}
			if len(res.Items) == 0 {
				a.line("찾은 문서 없음")
			}
		})
	}

	read := withScope(&cobra.Command{Use: "read PATH", Short: "문서·목차 읽기", Args: cobra.ExactArgs(1),
		Long: "지정 경로의 문서를 읽습니다. 매칭되는 플러그인이 있으면 본문 하단에 요약 정보를 함께 표시합니다."}, pathScopeUsage)
	readJSON := withJSON(read)
	read.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := a.optionalSpace(cmd)
		if err != nil {
			return err
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		detail, err := b.ReadDetail(cmd.Context(), args[0], id)
		if err != nil {
			return run(err)
		}
		doc := detail.Doc
		return a.print(*readJSON, map[string]any{
			"path":          doc.Path,
			"type":          doc.Type,
			"title":         doc.Title,
			"description":   doc.Description,
			"status":        doc.Status,
			"trust":         doc.Trust,
			"demoted":       doc.Demoted,
			"stale":         doc.Stale,
			"stale_after":   doc.StaleAfter,
			"superseded_by": doc.SupersededBy,
			"sources":       doc.Sources,
			"generated":     doc.Generated,
			"verified":      doc.Verified,
			"links":         doc.Links,
			"backlinks":     detail.BacklinkPaths(),
			"meta":          doc.Meta,
			"inspect":       detail.Inspect,
			"base":          doc.Base,
			"content":       doc.Source,
		}, func() {
			fmt.Fprint(a.out, doc.Source)
			if !strings.HasSuffix(doc.Source, "\n") {
				a.line("")
			}
			if !doc.IsIndex {
				parts := []string{}
				if doc.Type != "" {
					parts = append(parts, doc.Type)
				}
				if doc.Status != "" {
					parts = append(parts, doc.Status)
				}
				if badge := protocol.TrustBadge(doc.Trust, doc.Demoted, doc.Stale); badge != "" {
					parts = append(parts, badge)
				}
				if doc.Base != "" {
					parts = append(parts, "base: "+doc.Base)
				}
				if len(parts) > 0 {
					a.line("\n[%s]", strings.Join(parts, " · "))
				}
				for _, res := range detail.Inspect {
					if res.Summary != "" {
						a.line("\n%s", res.Summary)
					}
				}
			} else if doc.Base != "" {
				a.line("\n[base: %s]", doc.Base)
			}
		})
	}

	ls := withScope(&cobra.Command{Use: "ls [DIR]", Short: "워크스페이스·폴더·문서 목록", Args: cobra.MaximumNArgs(1),
		Long:    "지정 경로 직속의 하위 폴더와 문서를 보여줍니다. --type, --status, --tag, --meta로 필터링할 수 있습니다.",
		Example: "  ctm ls\n  ctm ls --type spec --status active\n  ctm ls --type task --meta x-spec=auth -R"}, listUsage)
	lsJSON := withJSON(ls)
	lsTypes := ls.Flags().StringSlice("type", nil, "문서 종류 필터")
	lsTrust := ls.Flags().String("trust", "", "확인 상태 필터")
	lsStatus := ls.Flags().String("status", "", "상태 필터")
	lsTags := ls.Flags().StringSlice("tag", nil, "태그 필터")
	lsMeta := ls.Flags().StringArray("meta", nil, "프론트매터 필터 (key=value, 여러 번 지정)")
	lsRecursive := ls.Flags().BoolP("recursive", "R", false, "하위 폴더의 매칭 문서를 평면 목록으로 출력")
	ls.RunE = func(cmd *cobra.Command, args []string) error {
		scope, err := a.listScope(cmd)
		if err != nil {
			return err
		}
		metaFilters, err := parseMetaFlags(*lsMeta)
		if err != nil {
			return err
		}
		dir := ""
		if len(args) == 1 {
			dir = args[0]
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		res, err := b.List(cmd.Context(), protocol.ListOptions{
			Scope:     scope,
			Dir:       dir,
			Types:     *lsTypes,
			Status:    *lsStatus,
			Tags:      *lsTags,
			Meta:      metaFilters,
			Recursive: *lsRecursive,
			Trust:     *lsTrust,
		})
		if err != nil {
			return run(err)
		}
		return a.print(*lsJSON, res, func() {
			for _, folder := range res.Folders {
				a.line("%s/  [폴더 · 문서 %d]", folder.Path, folder.Docs)
			}
			for _, doc := range res.Docs {
				if doc.IsIndex {
					a.line("%s  %s", doc.Path, doc.Title)
					continue
				}
				parts := []string{}
				if doc.Type != "" {
					parts = append(parts, doc.Type)
				}
				if doc.Status != "" && !strings.EqualFold(doc.Status, "active") {
					parts = append(parts, doc.Status)
				}
				if badge := protocol.TrustBadge(doc.Trust, doc.Demoted, doc.Stale); badge != "" {
					parts = append(parts, badge)
				}
				line := fmt.Sprintf("%s  [%s] %s", doc.Path, strings.Join(parts, " · "), doc.Title)
				if desc := strings.Join(strings.Fields(doc.Description), " "); desc != "" {
					line += " — " + desc
				}
				a.line("%s", line)
			}
			if len(res.Folders) == 0 && len(res.Docs) == 0 {
				a.line("문서 없음")
			}
		})
	}

	writeCmd := withScope(&cobra.Command{Use: "write PATH", Short: "문서 작성 또는 수정", Args: cobra.ExactArgs(1),
		Long:    "knowledge/ 아래 마크다운 문서를 만들거나 고칩니다. 매칭 플러그인에 쓰기 검사가 있으면 저장 직전에 자동 실행됩니다. --raw로 프론트매터를 포함한 원문 전체를 저장할 수 있습니다.",
		Example: `  ctm write --scope my-workspace staging.md --type runbook --title "Staging DB" --body "매일 03:00에 초기화된다."`}, oneOrShared)
	wType := writeCmd.Flags().String("type", "", "문서 종류 (기본: concept)")
	wTitle := writeCmd.Flags().String("title", "", "문서 제목")
	wDesc := writeCmd.Flags().String("description", "", "한 줄 요약")
	wTags := writeCmd.Flags().StringSlice("tag", nil, "태그 (여러 번 또는 쉼표)")
	wResource := writeCmd.Flags().String("resource", "", "대상 리소스 URI 또는 경로")
	wStatus := writeCmd.Flags().String("status", "", "상태")
	wStale := writeCmd.Flags().String("stale-after", "", "만료 일시 (ISO 8601)")
	wSources := writeCmd.Flags().StringArray("source", nil, "근거 (여러 번 지정)")
	wMeta := writeCmd.Flags().StringArray("meta", nil, "추가 프론트매터 필드 (key=value, 빈 값이면 삭제, 같은 키 반복 시 배열)")
	wBy := writeCmd.Flags().String("by", "", "작성자 식별자 (필수: agent:<이름>, process:<이름>)")
	wVerify := writeCmd.Flags().Bool("verify", false, "작성과 동시에 확인 기록 남기기")
	wBase := writeCmd.Flags().String("base", "", "동시 수정 보호용 기준 커밋 (read 출력의 base)")
	wBody := writeCmd.Flags().String("body", "", "마크다운 본문")
	wFile := writeCmd.Flags().String("file", "", "본문 또는 --raw 원문을 읽어 올 파일 경로 ('-'이면 표준 입력)")
	wRaw := writeCmd.Flags().Bool("raw", false, "프론트매터 포함 원문 전체 저장")
	wForce := writeCmd.Flags().Bool("force", false, "유사 문서 중복 검사를 건너뛰고 새 문서 강제 생성")
	writeCmd.RunE = func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(*wBy) == "" {
			return fmt.Errorf("--by에 작성자를 지정하세요 (예: agent:<이름>, process:<이름>)")
		}
		id, err := a.space(cmd)
		if err != nil {
			return err
		}
		in := protocol.DocInput{}
		bodySet := false
		fileSet := false
		metaRaw := []string{}
		cmd.Flags().Visit(func(f *pflag.Flag) {
			switch f.Name {
			case "type":
				in.Type = protocol.Some(*wType)
			case "title":
				in.Title = protocol.Some(*wTitle)
			case "description":
				in.Description = protocol.Some(*wDesc)
			case "tag":
				in.Tags = protocol.Some(*wTags)
			case "resource":
				in.Resource = protocol.Some(*wResource)
			case "status":
				in.Status = protocol.Some(*wStatus)
			case "stale-after":
				in.StaleAfter = protocol.Some(*wStale)
			case "source":
				sources := make([]protocol.SourceRef, 0, len(*wSources))
				for _, src := range *wSources {
					if trimmed := strings.TrimSpace(src); trimmed != "" {
						sources = append(sources, protocol.SourceRef{Resource: trimmed})
					}
				}
				in.Sources = protocol.Some(sources)
			case "meta":
				metaRaw = append(metaRaw, *wMeta...)
			case "by":
				in.By = *wBy
			case "verify":
				in.Verify = *wVerify
			case "base":
				in.Base = *wBase
			case "body":
				bodySet = true
				in.Body = protocol.Some(*wBody)
			case "file":
				fileSet = true
			case "force":
				in.Force = *wForce
			}
		})
		if bodySet && fileSet {
			return fmt.Errorf("--body와 --file은 함께 지정할 수 없습니다")
		}
		if fileSet {
			var raw []byte
			if *wFile == "-" {
				raw, err = io.ReadAll(cmd.InOrStdin())
			} else {
				raw, err = os.ReadFile(*wFile)
			}
			if err != nil {
				return run(err)
			}
			in.Body = protocol.Some(string(raw))
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		var doc *protocol.Doc
		if *wRaw {
			if in.Type.Set || in.Title.Set || in.Description.Set || in.Tags.Set || in.Resource.Set || in.Status.Set || in.StaleAfter.Set || in.Sources.Set || len(metaRaw) > 0 {
				return fmt.Errorf("--raw는 --type, --title, --status, --meta 등 속성 플래그와 함께 지정할 수 없습니다")
			}
			if !in.Body.Set {
				return fmt.Errorf("--raw는 --body 또는 --file과 함께 지정하세요")
			}
			doc, err = b.SaveRawDoc(cmd.Context(), protocol.SaveRawDocRequest{
				Space:   id,
				Path:    args[0],
				Content: in.Body.Value,
				Base:    in.Base,
				By:      in.By,
				Verify:  in.Verify,
				Force:   *wForce,
			})
		} else {
			in.Meta, in.UnsetMeta, err = parseWriteMetaFlags(metaRaw)
			if err != nil {
				return err
			}
			doc, err = b.WriteDoc(cmd.Context(), protocol.WriteDocRequest{Space: id, Path: args[0], Input: in})
		}
		if err != nil {
			return run(err)
		}
		parts := []string{}
		if doc.Type != "" {
			parts = append(parts, doc.Type)
		}
		if doc.Status != "" {
			parts = append(parts, doc.Status)
		}
		if badge := protocol.TrustBadge(doc.Trust, doc.Demoted, doc.Stale); badge != "" {
			parts = append(parts, badge)
		}
		a.line("%s  [%s]", doc.Path, strings.Join(parts, " · "))
		for _, w := range doc.Warnings {
			a.line("[warning] %s: %s", w.Code, w.Message)
		}
		return nil
	}

	verifyCmd := withScope(&cobra.Command{Use: "verify PATH...", Short: "문서에 확인 기록 남기기", Args: cobra.MinimumNArgs(1),
		Long: "문서에 확인자와 시각을 기록합니다. --by는 필수이며 human, agent:<이름>, process:<이름> 형식으로 지정합니다."}, pathScopeUsage)
	vBy := verifyCmd.Flags().String("by", "", "확인자 (필수: human, agent:<이름>, process:<이름>)")
	vStale := verifyCmd.Flags().String("stale-after", "", "새 만료 일시 (ISO 8601)")
	vReason := verifyCmd.Flags().String("reason", "", "확인 근거 또는 메모")
	verifyCmd.RunE = func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(*vBy) == "" {
			return fmt.Errorf("--by에 확인자를 지정하세요 (예: human, agent:이름, process:이름)")
		}
		id, err := a.optionalSpace(cmd)
		if err != nil {
			return err
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		for _, target := range args {
			doc, err := b.VerifyDoc(cmd.Context(), protocol.VerifyDocRequest{
				Target:     target,
				Space:      id,
				By:         *vBy,
				StaleAfter: *vStale,
				Reason:     *vReason,
			})
			if err != nil {
				return run(err)
			}
			a.line("%s  [%s]", doc.Path, protocol.TrustBadge(doc.Trust, doc.Demoted, doc.Stale))
		}
		return nil
	}

	deprecateCmd := withScope(&cobra.Command{Use: "deprecate PATH", Short: "문서 폐기 및 대체 문서 지정", Args: cobra.ExactArgs(1)}, pathScopeUsage)
	dSup := deprecateCmd.Flags().String("superseded-by", "", "대체 문서 경로")
	dReason := deprecateCmd.Flags().String("reason", "", "폐기 이유")
	deprecateCmd.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := a.optionalSpace(cmd)
		if err != nil {
			return err
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		doc, err := b.DeprecateDoc(cmd.Context(), protocol.TargetReasonRequest{
			Target:       args[0],
			Space:        id,
			SupersededBy: *dSup,
			Reason:       *dReason,
		})
		if err != nil {
			return run(err)
		}
		a.line("폐기: %s", doc.Path)
		return nil
	}

	rmCmd := withScope(&cobra.Command{Use: "rm PATH", Short: "문서 또는 폴더 삭제", Args: cobra.ExactArgs(1)}, pathScopeUsage)
	rmReason := rmCmd.Flags().String("reason", "", "삭제 이유")
	rmRecursive := rmCmd.Flags().BoolP("recursive", "r", false, "폴더와 하위 문서 함께 삭제")
	_ = rmReason
	rmCmd.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := a.optionalSpace(cmd)
		if err != nil {
			return err
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		var rel string
		if *rmRecursive {
			rel, err = b.DeleteFolder(cmd.Context(), protocol.SpacePathRequest{Space: id, Path: args[0]})
		} else {
			rel, err = b.DeleteDoc(cmd.Context(), protocol.SpacePathRequest{Space: id, Path: args[0]})
		}
		if err != nil {
			return run(err)
		}
		a.line("삭제: %s", rel)
		return nil
	}

	neighborsCmd := withScope(&cobra.Command{Use: "neighbors PATH", Short: "연결된 문서와 역링크 보기", Args: cobra.ExactArgs(1)}, pathScopeUsage)
	neighborsJSON := withJSON(neighborsCmd)
	neighborsCmd.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := a.optionalSpace(cmd)
		if err != nil {
			return err
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		res, err := b.Neighbors(cmd.Context(), args[0], id)
		if err != nil {
			return run(err)
		}
		return a.print(*neighborsJSON, res, func() {
			a.line("대상: %s", res.Path)
			a.line("\n나가는 링크 (%d)", len(res.Outgoing))
			for _, item := range res.Outgoing {
				a.line("- %s  %s", item.Path, item.Title)
			}
			a.line("\n역링크 (%d)", len(res.Backlinks))
			for _, item := range res.Backlinks {
				a.line("- %s  %s", item.Path, item.Title)
			}
		})
	}

	validateCmd := withScope(&cobra.Command{Use: "validate", Short: "문서 형식, 깨진 링크, 만료, 플러그인 규칙 검사", Args: cobra.NoArgs}, queryUsage)
	validateJSON := withJSON(validateCmd)
	validateDrift := validateCmd.Flags().Bool("drift", true, "만료·재확인·목차 불일치 검사 포함")
	validateMentions := validateCmd.Flags().Bool("mentions", false, "링크 없이 본문에 언급된 기존 문서 제목 탐지")
	validateStrict := validateCmd.Flags().Bool("strict", false, "경고가 있어도 종료 코드 1 반환")
	validateFix := validateCmd.Flags().Bool("fix-index", false, "목차(index.md)를 자동 동기화한 뒤 검사")
	validateCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		scope, err := a.queryScope(cmd)
		if err != nil {
			return err
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		if *validateFix {
			if _, err := b.SyncIndexes(cmd.Context()); err != nil {
				return run(err)
			}
		}
		issues, err := b.Validate(cmd.Context(), protocol.ValidateRequest{Scope: scope, CheckDrift: *validateDrift, CheckMentions: *validateMentions})
		if err != nil {
			return run(err)
		}
		errCount, warnCount := 0, 0
		for _, issue := range issues {
			if issue.Severity == "error" {
				errCount++
			} else {
				warnCount++
			}
		}
		if err := a.print(*validateJSON, issues, func() {
			for _, issue := range issues {
				a.line("[%s] %s (%s): %s", issue.Severity, issue.Path, issue.Code, issue.Message)
			}
			if len(issues) == 0 {
				a.line("문제 없음")
			}
		}); err != nil {
			return err
		}
		if errCount > 0 || (*validateStrict && warnCount > 0) {
			return runtimeError{fmt.Errorf("검사 실패: 오류 %d건, 경고 %d건", errCount, warnCount)}
		}
		return nil
	}

	syncCmd := &cobra.Command{Use: "sync", Short: "폴더별 목차(index.md) 동기화 (복구용)", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			b, _, err := a.open(cmd.Context(), cmd)
			if err != nil {
				return err
			}
			touched, err := b.SyncIndexes(cmd.Context())
			if err != nil {
				return run(err)
			}
			if len(touched) == 0 {
				a.line("변경 없음")
				return nil
			}
			for _, p := range touched {
				a.line("갱신: %s", p)
			}
			return nil
		}}

	historyCmd := withScope(&cobra.Command{Use: "history [PATH]", Short: "변경 이력과 diff 보기", Args: cobra.MaximumNArgs(1)}, pathScopeUsage)
	historyJSON := withJSON(historyCmd)
	historyLimit := historyCmd.Flags().Int("limit", 20, "최대 결과 수")
	historyShow := historyCmd.Flags().String("show", "", "특정 이력 ID의 diff 보기")
	historyCmd.RunE = func(cmd *cobra.Command, args []string) error {
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		if *historyShow != "" {
			res, err := b.CommitDiff(cmd.Context(), *historyShow)
			if err != nil {
				return run(err)
			}
			fmt.Fprint(a.out, res.Diff)
			return nil
		}
		target := ""
		if len(args) == 1 {
			target = args[0]
		}
		id, err := a.optionalSpace(cmd)
		if err != nil {
			return err
		}
		entries, err := b.History(cmd.Context(), protocol.HistoryRequest{Space: id, Path: target, Limit: *historyLimit})
		if err != nil {
			return run(err)
		}
		return a.print(*historyJSON, entries, func() {
			for _, entry := range entries {
				a.line("%s  %s  %s", entry.ID[:10], time.Unix(entry.At, 0).Format("2006-01-02 15:04"), entry.Subject)
				if entry.Body != "" {
					a.line("  %s", strings.ReplaceAll(entry.Body, "\n", "\n  "))
				}
			}
			if len(entries) == 0 {
				a.line("이력 없음")
			}
		})
	}

	revertCmd := &cobra.Command{Use: "revert ID", Short: "변경 되돌리기", Args: cobra.ExactArgs(1)}
	revertForce := revertCmd.Flags().BoolP("force", "f", false, "충돌 시 이 커밋 직전 상태로 강제 복원")
	revertCmd.RunE = func(cmd *cobra.Command, args []string) error {
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		entry, err := b.RevertCommit(cmd.Context(), args[0], *revertForce)
		if err != nil {
			return run(err)
		}
		a.line("되돌렸습니다: %s (%s)", entry.ID[:10], entry.Subject)
		return nil
	}

	info := &cobra.Command{Use: "info", Short: "저장소 실제 디스크 경로 확인 (백업·운영용)", Args: cobra.NoArgs, Hidden: true}
	infoJSON := withJSON(info)
	info.RunE = func(cmd *cobra.Command, _ []string) error {
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		value, err := b.Info(cmd.Context())
		if err != nil {
			return run(err)
		}
		return a.print(*infoJSON, value, func() {
			a.line("홈: %s\n문서: %s\n공용: %s\n워크스페이스: %s\n스킬: %s",
				value["home"], value["knowledge"], value["shared"], value["workspaces"], value["skills"])
		})
	}

	setup := &cobra.Command{Use: "setup", Short: "전역 연동 및 워크스페이스 연결 안내", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("setup global, workspace 중 하나를 지정하세요")
		}}
	setup.AddCommand(
		&cobra.Command{Use: "global", Short: "에이전트 전역 연동 안내", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				b, err := a.openLocal(cmd.Context())
				if err != nil {
					return err
				}
				bg, err := b.BuiltinGuides(cmd.Context(), "")
				if err != nil {
					return run(err)
				}
				fmt.Fprint(a.out, bg.SetupGlobal)
				return nil
			}},
		&cobra.Command{Use: "workspace", Short: "현재 폴더의 워크스페이스 연결 안내", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				b, err := a.openLocal(cmd.Context())
				if err != nil {
					return err
				}
				bg, err := b.BuiltinGuides(cmd.Context(), "")
				if err != nil {
					return run(err)
				}
				fmt.Fprint(a.out, bg.SetupWorkspace)
				return nil
			}},
	)

	webCmd := &cobra.Command{Use: "web", Short: "실행 중인 서버의 웹 화면 주소 확인", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			homeDir, err := resolveLocalHomeDir(a.home)
			if err != nil {
				return runtimeError{err}
			}
			st, err := client.EnsureServer(cmd.Context(), homeDir, a.cfg.StartServer)
			if err != nil {
				return run(err)
			}
			a.line("%s", st.WebURL)
			return nil
		}}

	var sHost string
	var sPort int
	var sBasePath string
	var sPair bool
	var sTemp bool
	var sTTL string
	var sAutostart bool
	var sBridge bool
	serverCmd := &cobra.Command{Use: "server", Short: "로컬·원격·웹 통합 상주 서버 실행 및 관리", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			homeDir, err := resolveLocalHomeDir(a.home)
			if err != nil {
				return runtimeError{err}
			}
			if sBridge {
				return run(bridgeStdio(cmd.Context(), homeDir, a.cfg.StartServer))
			}
			if a.cfg.RunServer == nil {
				return fmt.Errorf("서버 실행 기능이 설정되지 않았습니다")
			}
			if net.ParseIP(sHost) == nil || sPort < 0 || sPort > 65535 {
				return fmt.Errorf("수신 주소와 포트를 확인하세요")
			}
			normalizedBase, err := web.NormalizeBasePath(sBasePath)
			if err != nil {
				return err
			}
			return run(a.cfg.RunServer(cmd.Context(), ServerRunOptions{
				HomeDir:   homeDir,
				WebHost:   sHost,
				WebPort:   sPort,
				BasePath:  normalizedBase,
				Autostart: sAutostart,
				Pair:      sPair,
				Temp:      sTemp,
				TTL:       sTTL,
			}))
		}}
	serverCmd.Flags().StringVar(&sHost, "host", "127.0.0.1", "웹 수신 주소")
	serverCmd.Flags().IntVar(&sPort, "port", 7420, "웹 포트")
	serverCmd.Flags().StringVar(&sBasePath, "base-path", "", "웹 경로 접두사")
	serverCmd.Flags().BoolVar(&sPair, "pair", false, "시작 시 1회용 페어링 키 발급·출력")
	serverCmd.Flags().BoolVar(&sTemp, "temp", false, "--pair와 함께 임시 페어링 키 발급")
	serverCmd.Flags().StringVar(&sTTL, "ttl", "", "임시 피어 유효 기간 (예: 1h, 24h)")
	serverCmd.Flags().BoolVar(&sAutostart, "autostart", false, "자동 기동 모드")
	serverCmd.Flags().BoolVar(&sBridge, "bridge", false, "SSH 원격 연결용 표준 입출력 브리지")
	_ = serverCmd.Flags().MarkHidden("autostart")
	_ = serverCmd.Flags().MarkHidden("bridge")

	serverStart := &cobra.Command{Use: "start", Short: "서버 백그라운드 실행", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			homeDir, err := resolveLocalHomeDir(a.home)
			if err != nil {
				return runtimeError{err}
			}
			st, err := client.EnsureServer(cmd.Context(), homeDir, a.cfg.StartServer)
			if err != nil {
				return run(err)
			}
			a.line("%s", st.WebURL)
			return nil
		}}
	serverStatus := &cobra.Command{Use: "status", Short: "서버 상태 확인", Args: cobra.NoArgs}
	serverStatusJSON := withJSON(serverStatus)
	serverStatus.RunE = func(cmd *cobra.Command, _ []string) error {
		homeDir, err := resolveLocalHomeDir(a.home)
		if err != nil {
			return runtimeError{err}
		}
		info, err := client.QueryServerStatus(cmd.Context(), homeDir)
		if err != nil {
			return run(err)
		}
		return a.print(*serverStatusJSON, info, func() {
			if !info.Running {
				a.line("중지됨")
				return
			}
			a.line("실행 중 (PID %d)\n웹: %s", info.PID, info.WebURL)
			if info.Sharing {
				a.line("공유: 켜짐 (%s)", info.ShareAddr)
			} else {
				a.line("공유: 꺼짐")
			}
		})
	}
	serverStop := &cobra.Command{Use: "stop", Short: "서버 종료", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			homeDir, err := resolveLocalHomeDir(a.home)
			if err != nil {
				return runtimeError{err}
			}
			if err := client.StopServer(cmd.Context(), homeDir); err != nil {
				return run(err)
			}
			a.line("종료했습니다")
			return nil
		}}
	serverCmd.AddCommand(serverStart, serverStatus, serverStop)

	var pairTemp bool
	var pairTTL string
	var pairJSON bool
	pairCmd := &cobra.Command{Use: "pair", Short: "원격 기기 연결용 1회용 페어링 키 발급", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			b, err := a.openLocal(cmd.Context())
			if err != nil {
				return err
			}
			st, err := b.ShareStatus(cmd.Context())
			if err != nil {
				return run(err)
			}
			if !st.Sharing {
				if _, err := b.StartSharing(cmd.Context()); err != nil {
					return run(err)
				}
			}
			kind := "permanent"
			if pairTemp {
				kind = "temporary"
			}
			res, err := b.IssuePairingKey(cmd.Context(), protocol.IssuePairingKeyRequest{Kind: kind, TTL: pairTTL})
			if err != nil {
				return run(err)
			}
			return a.print(pairJSON, res, func() {
				kindLabel := "일반 (영구)"
				if res.Kind == "temporary" {
					kindLabel = "임시 (1회성)"
				}
				a.line("페어링 키 [%s]:\n%s\n만료: %s", kindLabel, res.Key, res.ExpiresAt)
			})
		}}
	pairCmd.Flags().BoolVar(&pairTemp, "temp", false, "임시 피어용 페어링 키 발급")
	pairCmd.Flags().StringVar(&pairTTL, "ttl", "", "임시 피어 유효 기간 (예: 1h, 24h)")
	pairCmd.Flags().BoolVar(&pairJSON, "json", false, "JSON 결과 출력")

	correctCmd := withScope(&cobra.Command{Use: "correct", Short: "잘못된 사실을 범위 전체에서 분류·일괄 정정", Args: cobra.NoArgs,
		Long: "만료되거나 잘못된 사실 문자열을 범위 전체에서 찾아 분류하고 일괄 정정합니다.\n\n" +
			"분류 사양:\n" +
			"  AUTHORITATIVE: --target 정본 문서의 일치 문자열을 --replacement로 치환\n" +
			"  RESTATEMENT:   다른 활성 문서의 일치 문자열을 정본 링크([replacement](/경로))로 치환\n" +
			"  HISTORICAL:    done·deprecated 문서는 과거 이력으로 보존 (수정 제외)\n\n" +
			"자동 보호:\n" +
			"  코드 블록, 인라인 코드, 마크다운 링크 대상은 치환에서 제외됩니다.\n" +
			"  기본 실행은 미리보기만 출력하며 --apply를 지정해야 파일에 반영됩니다.\n\n" +
			"정정 판단 기준과 주의사항은 ctm correct guide로 확인합니다.",
		Example: "  ctm correct guide\n" +
			`  ctm correct --stale "구 API v1" --replacement "신 API v2" --target api-guide.md` + "\n" +
			`  ctm correct --stale "구 API v1" --replacement "신 API v2" --target api-guide.md --apply --by agent:codex`}, queryUsage)
	correctJSON := withJSON(correctCmd)
	correctStale := correctCmd.Flags().String("stale", "", "정정할 기존(오래된) 문자열 (필수)")
	correctReplacement := correctCmd.Flags().String("replacement", "", "대체할 최신 문자열 (필수)")
	correctTarget := correctCmd.Flags().String("target", "", "정본 문서 경로 (지정 시 다른 활성 문서는 정본 링크로 교체)")
	correctApply := correctCmd.Flags().Bool("apply", false, "미리보기 없이 실제 파일에 일괄 반영")
	correctBy := correctCmd.Flags().String("by", "", "수정자 식별자 (--apply 시 필수: agent:<이름>, process:<이름>)")
	correctCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if strings.TrimSpace(*correctStale) == "" || strings.TrimSpace(*correctReplacement) == "" {
			return fmt.Errorf("--stale과 --replacement를 모두 지정하세요 (가이드: ctm correct guide)")
		}
		if *correctApply && strings.TrimSpace(*correctBy) == "" {
			return fmt.Errorf("--apply 시 --by에 수정자를 지정하세요 (예: agent:<이름>, process:<이름>)")
		}
		scope, err := a.queryScope(cmd)
		if err != nil {
			return err
		}
		space, err := a.optionalSpace(cmd)
		if err != nil {
			return err
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		plan, err := b.Correct(cmd.Context(), protocol.CorrectRequest{
			Stale:       *correctStale,
			Replacement: *correctReplacement,
			Target:      *correctTarget,
			Space:       space,
			Scope:       scope,
			Apply:       *correctApply,
			By:          *correctBy,
		})
		if err != nil {
			return run(err)
		}
		return a.print(*correctJSON, plan, func() {
			mode := "미리보기 (--apply로 반영)"
			if plan.Applied {
				mode = "적용 완료"
			}
			a.line("상태: %s", mode)
			if plan.Target != "" {
				a.line("정본: %s", plan.Target)
			}
			a.line("정본 수정: %d건 · 재진술 수정: %d건 · 이력 보존: %d건", len(plan.Authoritative), len(plan.Restatements), len(plan.Historical))
			for _, item := range plan.Authoritative {
				a.line("\n[AUTHORITATIVE] %s (%d건)\n%s", item.Path, item.Matches, item.Diff)
			}
			for _, item := range plan.Restatements {
				a.line("\n[RESTATEMENT] %s (%d건)\n%s", item.Path, item.Matches, item.Diff)
			}
			if len(plan.Historical) > 0 {
				a.line("\n[HISTORICAL 보존]")
				for _, p := range plan.Historical {
					a.line("- %s", p)
				}
			}
			for _, w := range plan.Warnings {
				a.line("[warning] %s", w)
			}
		})
	}
	correctGuideCmd := withScope(&cobra.Command{
		Use:         "guide",
		Short:       "사실 일괄 정정 가이드 보기",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"ctm-guide": "correct"},
	}, pathScopeUsage)
	correctGuideCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		ws, _ := a.optionalSpace(cmd)
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		bg, err := b.BuiltinGuides(cmd.Context(), ws)
		if err != nil {
			return run(err)
		}
		fmt.Fprint(a.out, bg.CorrectGuide)
		if !strings.HasSuffix(bg.CorrectGuide, "\n") {
			a.line("")
		}
		return nil
	}
	correctCmd.AddCommand(correctGuideCmd)

	dedupCmd := withScope(&cobra.Command{Use: "dedup KEEP REMOVE", Short: "중복 문서를 하나로 병합하고 역링크 재작성", Args: cobra.ExactArgs(2),
		Long:    "REMOVE 문서의 태그·출처·본문을 KEEP 문서에 병합하고, 모든 스코프의 역링크와 superseded_by 참조를 KEEP으로 재작성한 뒤 REMOVE 문서를 삭제합니다. 기본은 미리보기이며 --apply로 반영합니다.",
		Example: "  ctm dedup shared/auth.md workspaces/app/auth.md\n  ctm dedup shared/auth.md workspaces/app/auth.md --apply --by agent:codex"}, pathScopeUsage)
	dedupJSON := withJSON(dedupCmd)
	dedupApply := dedupCmd.Flags().Bool("apply", false, "미리보기 없이 병합·역링크 재작성·삭제 반영")
	dedupBy := dedupCmd.Flags().String("by", "", "수정자 식별자 (--apply 시 필수: agent:<이름>, process:<이름>)")
	dedupCmd.RunE = func(cmd *cobra.Command, args []string) error {
		if *dedupApply && strings.TrimSpace(*dedupBy) == "" {
			return fmt.Errorf("--apply 시 --by에 수정자를 지정하세요 (예: agent:<이름>, process:<이름>)")
		}
		space, err := a.optionalSpace(cmd)
		if err != nil {
			return err
		}
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		plan, err := b.Dedup(cmd.Context(), protocol.DedupRequest{
			Keep:   args[0],
			Remove: args[1],
			Space:  space,
			Apply:  *dedupApply,
			By:     *dedupBy,
		})
		if err != nil {
			return run(err)
		}
		return a.print(*dedupJSON, plan, func() {
			mode := "미리보기 (--apply로 반영)"
			if plan.Applied {
				mode = "병합 완료"
			}
			a.line("상태: %s", mode)
			a.line("유지: %s", plan.Keep)
			a.line("제거: %s", plan.Remove)
			if plan.TargetDiff != "" {
				a.line("\n[대상 문서 변경]\n%s", plan.TargetDiff)
			}
			if len(plan.LinkRewrites) > 0 {
				a.line("\n[역링크 재작성 (%d건)]", len(plan.LinkRewrites))
				for _, item := range plan.LinkRewrites {
					a.line("%s\n%s", item.Path, item.Diff)
				}
			}
			for _, w := range plan.Warnings {
				a.line("[warning] %s", w)
			}
		})
	}

	distillCmd := withScope(&cobra.Command{
		Use:         "distill",
		Short:       "세션 지식 정리 가이드 보기",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"ctm-guide": "distill"},
	}, pathScopeUsage)
	distillJSON := withJSON(distillCmd)
	distillCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		ws, _ := a.optionalSpace(cmd)
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		bg, err := b.BuiltinGuides(cmd.Context(), ws)
		if err != nil {
			return run(err)
		}
		return a.print(*distillJSON, map[string]string{"guide": bg.DistillGuide}, func() {
			fmt.Fprint(a.out, bg.DistillGuide)
			if !strings.HasSuffix(bg.DistillGuide, "\n") {
				a.line("")
			}
		})
	}

	curateCmd := withScope(&cobra.Command{
		Use:         "curate",
		Short:       "주기적 지식 성찰·정비 가이드 보기",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{"ctm-guide": "curate"},
	}, pathScopeUsage)
	curateJSON := withJSON(curateCmd)
	curateCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		ws, _ := a.optionalSpace(cmd)
		b, _, err := a.open(cmd.Context(), cmd)
		if err != nil {
			return err
		}
		bg, err := b.BuiltinGuides(cmd.Context(), ws)
		if err != nil {
			return run(err)
		}
		return a.print(*curateJSON, map[string]string{"guide": bg.CurateGuide}, func() {
			fmt.Fprint(a.out, bg.CurateGuide)
			if !strings.HasSuffix(bg.CurateGuide, "\n") {
				a.line("")
			}
		})
	}

	root.AddGroup(
		&cobra.Group{ID: "explore", Title: "탐색 · 조회:"},
		&cobra.Group{ID: "docs", Title: "문서 관리:"},
		&cobra.Group{ID: "skill", Title: "스킬:"},
		&cobra.Group{ID: "audit", Title: "점검 · 이력:"},
		&cobra.Group{ID: "system", Title: "설정 · 운영:"},
	)
	assign := func(groupID string, cmds ...*cobra.Command) {
		for _, cmd := range cmds {
			cmd.GroupID = groupID
			root.AddCommand(cmd)
		}
	}
	assign("explore", start, ls, search, read, neighborsCmd)
	assign("docs", writeCmd, verifyCmd, deprecateCmd, rmCmd, correctCmd, dedupCmd, distillCmd, curateCmd)
	assign("skill", a.skillCommand())
	assign("audit", validateCmd, syncCmd, historyCmd, revertCmd)
	assign("system", serverCmd, webCmd, pairCmd, a.bindCommand(), setup, info)

	pluginCtx := PluginContext{
		Out: out,
		Client: func(ctx context.Context) (protocol.Backend, error) {
			b, _, err := a.open(ctx, nil)
			return b, err
		},
		Workspace: a.workspace,
		Print:     a.print,
		WrapErr:   run,
	}
	pluginGroupAdded := false
	for _, entry := range cfg.Plugins {
		before := map[*cobra.Command]bool{}
		for _, c := range root.Commands() {
			before[c] = true
		}
		if entry.Command != nil {
			entry.Command.RegisterCommands(root, pluginCtx)
		}
		var added []*cobra.Command
		var pluginRoot *cobra.Command
		for _, c := range root.Commands() {
			if before[c] {
				continue
			}
			added = append(added, c)
			if c.Name() == entry.Name {
				pluginRoot = c
			}
		}
		if pluginRoot == nil && len(added) > 0 {
			pluginRoot = added[0]
		}
		g := entry.Guide
		if strings.TrimSpace(g.Content) != "" {
			if pluginRoot == nil && entry.Name != "" {
				pName := entry.Name
				short := strings.TrimSpace(g.Description)
				if short == "" {
					short = strings.TrimSpace(g.Title)
				}
				pluginRoot = &cobra.Command{
					Use:   pName,
					Short: short,
					Args:  cobra.NoArgs,
					RunE: func(*cobra.Command, []string) error {
						return fmt.Errorf("%s guide를 지정하세요 (자세한 안내: ctm %s -h)", pName, pName)
					},
				}
				root.AddCommand(pluginRoot)
				added = append(added, pluginRoot)
			}
			if pluginRoot != nil {
				hasGuide := false
				for _, sub := range pluginRoot.Commands() {
					if sub.Name() == "guide" {
						hasGuide = true
						break
					}
				}
				if !hasGuide {
					guideDoc := g
					if guideDoc.Name == "" {
						guideDoc.Name = entry.Name
					}
					guideTitle := strings.TrimSpace(guideDoc.Title)
					if guideTitle == "" {
						guideTitle = entry.Name + " 가이드"
					}
					guideSub := &cobra.Command{
						Use:         "guide",
						Short:       guideTitle + " 보기",
						Args:        cobra.NoArgs,
						Annotations: map[string]string{"ctm-plugin-guide": entry.Name},
					}
					subJSON := withJSON(guideSub)
					guideSub.RunE = func(*cobra.Command, []string) error {
						return a.print(*subJSON, guideDoc, func() {
							fmt.Fprint(a.out, guideDoc.Content)
							if !strings.HasSuffix(guideDoc.Content, "\n") {
								a.line("")
							}
						})
					}
					pluginRoot.AddCommand(guideSub)
				}
			}
		}
		for _, c := range added {
			if !pluginGroupAdded {
				root.AddGroup(&cobra.Group{ID: "plugin", Title: "플러그인:"})
				pluginGroupAdded = true
			}
			c.GroupID = "plugin"
			if c.Annotations == nil {
				c.Annotations = map[string]string{}
			}
			c.Annotations["ctm-plugin"] = entry.Name
		}
	}

	root.SetHelpCommand(&cobra.Command{Hidden: true, GroupID: "system"})
	return root, a
}

func NewCommand(out, stderr io.Writer, cfg Config) *cobra.Command {
	root, _ := newCommand(out, stderr, cfg)
	return root
}

func (a *app) queryScope(cmd *cobra.Command) (protocol.Scope, error) {
	_, text, _, err := a.resolveHostAndScope(cmd)
	if err != nil {
		return protocol.Scope{}, runtimeError{err}
	}
	if text == "" {
		return protocol.Scope{All: true}, nil
	}
	return protocol.ParseScope(text)
}

func (a *app) listScope(cmd *cobra.Command) (protocol.Scope, error) {
	_, text, _, err := a.resolveHostAndScope(cmd)
	if err != nil {
		return protocol.Scope{}, runtimeError{err}
	}
	text = strings.TrimSpace(text)
	if text == "" || text == "all" {
		return protocol.Scope{All: true}, nil
	}
	scope := protocol.Scope{}
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "all" {
			scope.All = true
			continue
		}
		sp, err := protocol.ParseSpace(part)
		if err != nil {
			return protocol.Scope{}, err
		}
		dup := false
		for _, existing := range scope.Spaces {
			if existing == sp {
				dup = true
				break
			}
		}
		if !dup {
			scope.Spaces = append(scope.Spaces, sp)
		}
	}
	return scope, nil
}

func HelpPages(cfg Config) []api.HelpPage {
	root := NewCommand(io.Discard, io.Discard, cfg)
	pages := []api.HelpPage{}
	render := func(cmd *cobra.Command) string {
		cmd.InitDefaultHelpFlag()
		var text bytes.Buffer
		cmd.SetOut(&text)
		_ = cmd.Help()
		return text.String()
	}
	var collect func(*cobra.Command, string, string, string)
	collect = func(cmd *cobra.Command, parent, group, plugin string) {
		for _, child := range cmd.Commands() {
			if child.Hidden || child.Name() == "help" || child.Annotations["ctm-plugin-guide"] != "" {
				continue
			}
			pages = append(pages, api.HelpPage{
				Command: child.CommandPath(),
				Title:   child.Short,
				Group:   group,
				Parent:  parent,
				Plugin:  plugin,
				Guide:   child.Annotations["ctm-guide"],
				Content: render(child),
			})
			collect(child, child.CommandPath(), group, plugin)
		}
	}
	for _, g := range root.Groups() {
		title := strings.TrimSuffix(g.Title, ":")
		for _, child := range root.Commands() {
			if child.Hidden || child.Name() == "help" || child.GroupID != g.ID {
				continue
			}
			pluginName := child.Annotations["ctm-plugin"]
			pages = append(pages, api.HelpPage{
				Command: child.CommandPath(),
				Title:   child.Short,
				Group:   title,
				Parent:  "",
				Plugin:  pluginName,
				Guide:   child.Annotations["ctm-guide"],
				Content: render(child),
			})
			collect(child, child.CommandPath(), title, pluginName)
		}
	}
	return pages
}

func Run(ctx context.Context, args []string, out, stderr io.Writer, cfg Config) int {
	root, a := newCommand(out, stderr, cfg)
	defer a.closeAll()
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
