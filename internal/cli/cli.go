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

var trustLabel = map[string]string{
	ctm.TrustHumanReviewed:    "human-reviewed",
	ctm.TrustMachineConfirmed: "machine-confirmed",
	ctm.TrustUnverified:       "unverified",
}

func trustBadge(trust string, demoted, stale bool) string {
	parts := []string{}
	if label := trustLabel[trust]; label != "" {
		parts = append(parts, label)
	}
	if demoted {
		parts = append(parts, "demoted")
	}
	if stale {
		parts = append(parts, "stale")
	}
	return strings.Join(parts, "·")
}

func NewCommand(out, stderr io.Writer) *cobra.Command {
	a := &app{out: out}
	root := &cobra.Command{Use: "ctm", Short: "지식, 작업, 스킬을 한 곳에서 관리합니다", Version: ctm.Version, SilenceUsage: true, SilenceErrors: true,
		RunE: func(*cobra.Command, []string) error { return fmt.Errorf("실행할 명령을 지정하세요") }}
	root.SetOut(out)
	root.SetErr(stderr)
	root.SetVersionTemplate("ctm {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&a.home, "home", "", "홈 폴더 (기본: CTM_HOME 또는 ~/.ctm/home)")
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
	const queryUsage = "워크스페이스 이름(공용 포함), shared, all 또는 쉼표로 연결한 범위 (기본: CTM_SCOPE, 없으면 all)"

	start := withScope(&cobra.Command{Use: "start", Short: "세션을 시작할 때 읽을 작업과 지식 목차", Args: cobra.NoArgs,
		Long: "이어갈 작업, 지식 문서 목록, 재확인·만료 알림, 사용법을 보여줍니다. 본문은 필요한 것만 ctm read로 읽습니다."}, one)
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

	search := withScope(&cobra.Command{Use: "search QUERY", Short: "지식 문서 검색", Args: cobra.ExactArgs(1),
		Long:    "지식 문서에서 낱말로 찾습니다. 종류, 확인 상태, 태그, 상태로 걸러낼 수 있습니다.",
		Example: "  ctm search --scope my-workspace \"staging 초기화\"\n  ctm search --trust human-reviewed --type decision \"인증\""}, queryUsage)
	searchJSON := withJSON(search)
	searchTypes := search.Flags().StringSlice("type", nil, "문서 종류 필터 (예: concept, decision, runbook)")
	searchTrust := search.Flags().String("trust", "", "확인 상태 필터: human-reviewed, machine-confirmed, unverified, verified, demoted, stale")
	searchTags := search.Flags().StringSlice("tag", nil, "태그 필터")
	searchStatus := search.Flags().String("status", "", "상태 필터 (지식·스펙: active, draft, deprecated / 작업: todo, doing, waiting, review, done)")
	searchDeprecated := search.Flags().Bool("include-deprecated", false, "폐기(deprecated) 문서 포함")
	searchSpecs := search.Flags().Bool("include-specs", false, "스펙 문서도 함께 검색")
	searchTasks := search.Flags().Bool("include-tasks", false, "작업 문서도 함께 검색")
	searchLimit := search.Flags().Int("limit", 10, "최대 결과 수")
	searchAllTerms := search.Flags().Bool("all-terms", false, "모든 단어를 포함한 문서만")
	search.RunE = func(cmd *cobra.Command, args []string) error {
		scope, err := queryScope(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		hits, err := h.Search(ctm.SearchOptions{
			Query:             args[0],
			Scope:             scope,
			Types:             *searchTypes,
			Trust:             *searchTrust,
			Tags:              *searchTags,
			Status:            *searchStatus,
			IncludeDeprecated: *searchDeprecated,
			IncludeSpecs:      *searchSpecs,
			IncludeTasks:      *searchTasks,
			Limit:             *searchLimit,
			AllTerms:          *searchAllTerms,
		})
		if err != nil {
			return run(err)
		}
		return a.print(*searchJSON, hits, func() {
			for _, hit := range hits {
				meta := hit.Type
				if badge := trustBadge(hit.Trust, hit.Demoted, hit.Stale); badge != "" {
					if meta != "" {
						meta += " · "
					}
					meta += badge
				}
				switch hit.Layer {
				case ctm.LayerTasks:
					meta = "작업"
				case ctm.LayerSpecs:
					meta = "스펙 · " + trustBadge(hit.Trust, hit.Demoted, hit.Stale)
				}
				a.line("%s  [%s] %s", hit.Path, meta, hit.Title)
				if hit.Snippet != "" && hit.Snippet != hit.Title {
					a.line("  %d: %s", hit.Line, hit.Snippet)
				}
			}
			if len(hits) == 0 {
				a.line("찾은 문서 없음")
			}
		})
	}

	read := withScope(&cobra.Command{Use: "read PATH", Short: "문서, 목차, 변경 로그 읽기", Args: cobra.ExactArgs(1),
		Long: "지정 경로의 문서를 읽습니다. 지식 문서는 종류와 확인 상태를 함께 보여줍니다."}, "경로를 해석할 워크스페이스 (기본: CTM_SCOPE)")
	readJSON := withJSON(read)
	read.RunE = func(cmd *cobra.Command, args []string) error {
		id, _ := ctm.ParseSpace(scopeText(cmd))
		h, err := a.open()
		if err != nil {
			return err
		}
		doc, err := h.Read(args[0], id)
		if err != nil {
			return run(err)
		}
		backlinks := []string{}
		if doc.Layer == ctm.LayerKnowledge || doc.Layer == ctm.LayerSpecs {
			if view, err := h.Load(ctm.Scope{All: true}); err == nil {
				for _, b := range view.Backlinks(doc.Path) {
					backlinks = append(backlinks, b.Path)
				}
			}
		}
		return a.print(*readJSON, map[string]any{
			"path":          doc.Path,
			"layer":         doc.Layer,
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
			"backlinks":     backlinks,
			"meta":          doc.Meta,
			"content":       doc.Source,
		}, func() {
			fmt.Fprint(a.out, doc.Source)
			if !strings.HasSuffix(doc.Source, "\n") {
				a.line("")
			}
			if doc.Layer == ctm.LayerKnowledge || doc.Layer == ctm.LayerSpecs {
				a.line("\n[%s · %s]", doc.Type, trustBadge(doc.Trust, doc.Demoted, doc.Stale))
			}
		})
	}

	ls := withScope(&cobra.Command{Use: "ls", Short: "지식 문서 목록", Args: cobra.NoArgs}, queryUsage)
	lsJSON := withJSON(ls)
	lsTypes := ls.Flags().StringSlice("type", nil, "문서 종류 필터")
	lsTrust := ls.Flags().String("trust", "", "확인 상태 필터")
	lsStatus := ls.Flags().String("status", "", "상태 필터")
	lsTags := ls.Flags().StringSlice("tag", nil, "태그 필터")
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
			if doc.Layer != ctm.LayerKnowledge {
				continue
			}
			if len(*lsTypes) > 0 && !containsFold(*lsTypes, doc.Type) {
				continue
			}
			if *lsStatus != "" && !strings.EqualFold(doc.Status, *lsStatus) {
				continue
			}
			if *lsTrust != "" && !matchesTrustCLI(doc, *lsTrust) {
				continue
			}
			if len(*lsTags) > 0 && !hasTagCLI(doc.Tags, *lsTags) {
				continue
			}
			docs = append(docs, doc)
		}
		return a.print(*lsJSON, docs, func() {
			for _, doc := range docs {
				a.line("%s  [%s · %s] %s", doc.Path, doc.Type, trustBadge(doc.Trust, doc.Demoted, doc.Stale), doc.Title)
			}
			if len(docs) == 0 {
				a.line("문서 없음")
			}
		})
	}

	writeCmd := withScope(&cobra.Command{Use: "write PATH", Short: "지식 문서 작성 또는 수정", Args: cobra.ExactArgs(1),
		Long:    "지식 문서를 만들거나 고칩니다. 확인된 문서를 수정하면 확인 상태가 풀립니다. 목차와 변경 로그도 함께 갱신됩니다.",
		Example: `  ctm write --scope my-workspace staging.md --type runbook --title "Staging DB" --description "staging 초기화 시각" --source "docs/ops.md" --body "매일 03:00에 초기화된다."`}, oneOrShared)
	wType := writeCmd.Flags().String("type", "", "문서 종류 (기본: concept)")
	wTitle := writeCmd.Flags().String("title", "", "문서 제목")
	wDesc := writeCmd.Flags().String("description", "", "한 줄 요약")
	wTags := writeCmd.Flags().StringSlice("tag", nil, "태그 (여러 번 또는 쉼표)")
	wResource := writeCmd.Flags().String("resource", "", "대상 리소스 URI 또는 경로")
	wStatus := writeCmd.Flags().String("status", "", "상태: active, draft")
	wStale := writeCmd.Flags().String("stale-after", "", "만료 일시 (ISO 8601, 예: 2027-01-01)")
	wSources := writeCmd.Flags().StringArray("source", nil, "근거 (파일 경로, 커밋, URL 등, 여러 번 지정)")
	wBy := writeCmd.Flags().String("by", "", "작성자 식별자 (기본: agent:ctm)")
	wVerify := writeCmd.Flags().Bool("verify", false, "작성과 동시에 확인 기록 남기기")
	wBody := writeCmd.Flags().String("body", "", "마크다운 본문")
	wFile := writeCmd.Flags().String("file", "", "본문을 읽어 올 파일 경로")
	writeCmd.RunE = func(cmd *cobra.Command, args []string) error {
		id, err := space(cmd)
		if err != nil {
			return err
		}
		body := *wBody
		if *wFile != "" {
			raw, err := os.ReadFile(*wFile)
			if err != nil {
				return run(err)
			}
			body = string(raw)
		}
		sources := make([]ctm.SourceRef, 0, len(*wSources))
		for _, src := range *wSources {
			if strings.TrimSpace(src) != "" {
				sources = append(sources, ctm.SourceRef{Resource: strings.TrimSpace(src)})
			}
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		doc, err := h.WriteConcept(id, args[0], ctm.ConceptInput{
			Type:        *wType,
			Title:       *wTitle,
			Description: *wDesc,
			Body:        body,
			Tags:        *wTags,
			Resource:    *wResource,
			Status:      *wStatus,
			StaleAfter:  *wStale,
			Sources:     sources,
			By:          *wBy,
			Verify:      *wVerify,
		})
		if err != nil {
			return run(err)
		}
		a.line("%s  [%s · %s]", doc.Path, doc.Type, trustBadge(doc.Trust, doc.Demoted, doc.Stale))
		return nil
	}

	verifyCmd := withScope(&cobra.Command{Use: "verify PATH...", Short: "지식·스펙 문서에 확인 기록 남기기", Args: cobra.MinimumNArgs(1),
		Long:    "지식 또는 스펙 문서에 확인자와 시각을 기록합니다. --by는 필수이며 human, agent:<이름>, process:<이름> 형식으로 지정합니다.",
		Example: `  ctm verify --scope my-workspace staging.md --by human --reason "실제 설정 파일 대조 완료"`}, "경로를 해석할 워크스페이스 (기본: CTM_SCOPE)")
	vBy := verifyCmd.Flags().String("by", "", "확인자 (필수: human, agent:<이름>, process:<이름>)")
	vStale := verifyCmd.Flags().String("stale-after", "", "새 만료 일시 (ISO 8601)")
	vReason := verifyCmd.Flags().String("reason", "", "확인 근거 또는 메모")
	verifyCmd.RunE = func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(*vBy) == "" {
			return fmt.Errorf("--by에 확인자를 지정하세요 (예: human, agent:이름, process:이름)")
		}
		id, _ := ctm.ParseSpace(scopeText(cmd))
		h, err := a.open()
		if err != nil {
			return err
		}
		for _, target := range args {
			doc, err := h.VerifyDoc(target, id, *vBy, *vStale, *vReason)
			if err != nil {
				return run(err)
			}
			a.line("%s  [%s]", doc.Path, trustBadge(doc.Trust, doc.Demoted, doc.Stale))
		}
		return nil
	}

	deprecateCmd := withScope(&cobra.Command{Use: "deprecate PATH", Short: "지식 문서 폐기 및 대체 문서 지정", Args: cobra.ExactArgs(1),
		Example: `  ctm deprecate --scope my-workspace old.md --superseded-by new.md --reason "v2 아키텍처로 대체"`}, "경로를 해석할 워크스페이스 (기본: CTM_SCOPE)")
	dSup := deprecateCmd.Flags().String("superseded-by", "", "대체 문서 경로")
	dReason := deprecateCmd.Flags().String("reason", "", "폐기 이유")
	deprecateCmd.RunE = func(cmd *cobra.Command, args []string) error {
		id, _ := ctm.ParseSpace(scopeText(cmd))
		h, err := a.open()
		if err != nil {
			return err
		}
		doc, err := h.DeprecateDoc(args[0], id, *dSup, *dReason)
		if err != nil {
			return run(err)
		}
		a.line("폐기: %s", doc.Path)
		return nil
	}

	rmCmd := withScope(&cobra.Command{Use: "rm PATH", Short: "지식 문서 삭제", Args: cobra.ExactArgs(1)}, "경로를 해석할 워크스페이스 (기본: CTM_SCOPE)")
	rmReason := rmCmd.Flags().String("reason", "", "삭제 이유")
	rmCmd.RunE = func(cmd *cobra.Command, args []string) error {
		id, _ := ctm.ParseSpace(scopeText(cmd))
		h, err := a.open()
		if err != nil {
			return err
		}
		rel, err := h.DeleteDoc(args[0], id, *rmReason)
		if err != nil {
			return run(err)
		}
		a.line("삭제: %s", rel)
		return nil
	}

	neighborsCmd := withScope(&cobra.Command{Use: "neighbors PATH", Short: "연결된 문서와 역링크 보기", Args: cobra.ExactArgs(1)}, "경로를 해석할 워크스페이스 (기본: CTM_SCOPE)")
	neighborsJSON := withJSON(neighborsCmd)
	neighborsCmd.RunE = func(cmd *cobra.Command, args []string) error {
		id, _ := ctm.ParseSpace(scopeText(cmd))
		h, err := a.open()
		if err != nil {
			return err
		}
		res, err := h.Neighbors(args[0], id)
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

	validateCmd := withScope(&cobra.Command{Use: "validate", Short: "문서 형식, 깨진 링크, 만료 검사", Args: cobra.NoArgs,
		Long: "지식 문서의 속성 형식, 목차·로그 형식, 깨진 링크를 검사합니다. --drift를 켜면 만료, 재확인 필요 문서, 근거 파일 변경, 목차 불일치도 함께 찾습니다."}, queryUsage)
	validateJSON := withJSON(validateCmd)
	validateDrift := validateCmd.Flags().Bool("drift", true, "만료·재확인·근거 변경·목차 불일치 검사 포함")
	validateStrict := validateCmd.Flags().Bool("strict", false, "경고가 있어도 종료 코드 1 반환")
	validateFix := validateCmd.Flags().Bool("fix-index", false, "목차(index.md)를 자동 동기화한 뒤 검사")
	validateCmd.RunE = func(cmd *cobra.Command, _ []string) error {
		scope, err := queryScope(cmd)
		if err != nil {
			return err
		}
		h, err := a.open()
		if err != nil {
			return err
		}
		if *validateFix {
			if _, err := h.SyncIndexes(); err != nil {
				return run(err)
			}
		}
		issues, err := h.Validate(scope, *validateDrift)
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

	syncCmd := &cobra.Command{Use: "sync", Short: "폴더별 목차(index.md) 동기화", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			h, err := a.open()
			if err != nil {
				return err
			}
			touched, err := h.SyncIndexes()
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

	logCmd := &cobra.Command{Use: "log", Short: "변경 로그(log.md) 보기", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			h, err := a.open()
			if err != nil {
				return err
			}
			doc, err := h.Read("knowledge/log.md", "")
			if err != nil {
				return run(err)
			}
			fmt.Fprint(a.out, doc.Source)
			return nil
		}}

	historyCmd := withScope(&cobra.Command{Use: "history [PATH]", Short: "지식 변경 이력과 diff 보기", Args: cobra.MaximumNArgs(1)}, "경로를 해석할 워크스페이스 (기본: CTM_SCOPE)")
	historyJSON := withJSON(historyCmd)
	historyLimit := historyCmd.Flags().Int("limit", 20, "최대 결과 수")
	historyShow := historyCmd.Flags().String("show", "", "특정 이력 ID의 diff 보기")
	historyCmd.RunE = func(cmd *cobra.Command, args []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		if *historyShow != "" {
			_, diff, err := h.CommitDiff(*historyShow)
			if err != nil {
				return run(err)
			}
			fmt.Fprint(a.out, diff)
			return nil
		}
		target := ""
		if len(args) == 1 {
			target = args[0]
		}
		id, _ := ctm.ParseSpace(scopeText(cmd))
		entries, err := h.History(id, target, *historyLimit)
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

	revertCmd := &cobra.Command{Use: "revert ID", Short: "지식 변경 되돌리기", Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			h, err := a.open()
			if err != nil {
				return err
			}
			entry, err := h.RevertCommit(args[0])
			if err != nil {
				return run(err)
			}
			a.line("되돌렸습니다: %s (%s)", entry.ID[:10], entry.Subject)
			return nil
		}}

	migrateCmd := &cobra.Command{Use: "migrate", Short: "이전 구조의 홈을 현재 구조로 변환", Args: cobra.NoArgs}
	migrateJSON := withJSON(migrateCmd)
	migrateCmd.RunE = func(*cobra.Command, []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		res, err := h.Migrate()
		if err != nil {
			return run(err)
		}
		return a.print(*migrateJSON, res, func() {
			a.line("변환 완료: 지식 %d, 초안 %d, 작업 %d, 목차 %d", res.Concepts, res.Drafts, res.Tasks, res.Indexes)
		})
	}

	mcpCmd := &cobra.Command{Use: "mcp", Short: "에이전트 연동용 MCP 서버 실행", Args: cobra.NoArgs,
		Long: "표준 입출력(stdio)으로 MCP 클라이언트와 연결해 지식과 작업 도구를 제공합니다.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			h, err := ctm.Discover(a.home)
			if err != nil {
				return runtimeError{err}
			}
			return run(ctm.ServeMCP(cmd.Context(), h, os.Stdin, a.out))
		}}

	info := &cobra.Command{Use: "info", Short: "홈과 폴더 위치", Args: cobra.NoArgs}
	infoJSON := withJSON(info)
	info.RunE = func(*cobra.Command, []string) error {
		h, err := a.open()
		if err != nil {
			return err
		}
		value := h.Info()
		return a.print(*infoJSON, value, func() {
			a.line("홈: %s\n지식: %s\n공용: %s\n워크스페이스: %s\n스펙: %s\n작업: %s\n스킬: %s",
				value["home"], value["knowledge"], value["shared"], value["workspaces"], value["specs"], value["tasks"], value["skills"])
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
	web := &cobra.Command{Use: "web", Short: "지식·작업·스킬 웹 화면 실행", Args: cobra.NoArgs,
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

	root.AddCommand(
		start, search, read, ls, writeCmd, verifyCmd, deprecateCmd, rmCmd, neighborsCmd,
		validateCmd, syncCmd, logCmd, historyCmd, revertCmd, migrateCmd, mcpCmd,
		a.specCommand(), a.taskCommand(), a.skillCommand(), setup, info, web,
	)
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

func containsFold(items []string, value string) bool {
	for _, item := range items {
		if strings.EqualFold(item, value) {
			return true
		}
	}
	return false
}

func hasTagCLI(docTags, filter []string) bool {
	for _, want := range filter {
		if containsFold(docTags, want) {
			return true
		}
	}
	return false
}

func matchesTrustCLI(doc *ctm.Doc, filter string) bool {
	switch strings.ToLower(strings.TrimSpace(filter)) {
	case "", "all":
		return true
	case "verified":
		return doc.Trust == ctm.TrustHumanReviewed || doc.Trust == ctm.TrustMachineConfirmed
	case "demoted":
		return doc.Demoted
	case "stale":
		return doc.Stale
	default:
		return strings.EqualFold(doc.Trust, filter)
	}
}

func (a *app) start(s *ctm.Summary) {
	a.line("워크스페이스: %s", s.Workspace)
	if len(s.Specs) > 0 {
		a.line("\n스펙")
		for _, spec := range s.Specs {
			a.specLine(spec)
		}
	}
	a.line("\n작업")
	for _, task := range s.Tasks {
		a.taskLine(task)
	}
	if len(s.Tasks) == 0 {
		a.line("- 없음")
	}
	index := func(title string, items []ctm.ConceptLine, more int) {
		if len(items) == 0 {
			return
		}
		a.line("\n%s", title)
		for _, item := range items {
			a.line("- %s [%s · %s] — %s", item.Path, item.Type, trustBadge(item.Trust, item.Demoted, item.Stale), item.Description)
		}
		if more > 0 {
			a.line("- 외 %d개는 ctm search 또는 %s로 찾습니다", more, s.IndexPath)
		}
	}
	index("지식. 필요한 것만 ctm read로 읽습니다.", s.Concepts, s.More)
	index("공용 지식", s.Shared, s.SharedMore)
	if len(s.Concepts) == 0 && len(s.Shared) == 0 {
		a.line("\n지식 없음")
	}
	alerts := []string{}
	if s.Demoted > 0 {
		alerts = append(alerts, fmt.Sprintf("재확인 필요 %d", s.Demoted))
	}
	if s.Stale > 0 {
		alerts = append(alerts, fmt.Sprintf("만료됨 %d", s.Stale))
	}
	if len(alerts) > 0 {
		a.line("\n점검 필요: %s (ctm validate --drift --scope %s)", strings.Join(alerts, " · "), s.Workspace)
	}
}

func (a *app) specLine(spec ctm.Spec) {
	parts := []string{spec.Status, trustBadge(spec.Trust, spec.Demoted, spec.Stale)}
	if spec.TasksTotal > 0 {
		parts = append(parts, fmt.Sprintf("작업 %d/%d", spec.TasksDone, spec.TasksTotal))
	}
	if len(spec.OpenQuestions) > 0 {
		parts = append(parts, fmt.Sprintf("미정 %d", len(spec.OpenQuestions)))
	}
	line := fmt.Sprintf("- %s [%s] %s", spec.ID, strings.Join(parts, " · "), spec.Title)
	if spec.Description != "" {
		line += " — " + spec.Description
	}
	a.line("%s", line)
	if spec.Problem != "" {
		a.line("  문제: %s (%s)", spec.Problem, spec.Path)
	}
}

func (a *app) taskLine(task ctm.Task) {
	state := task.Status
	if task.Frontier {
		state = "ready"
	} else if task.Blocked && task.Status == "todo" {
		state = "blocked:" + strings.Join(task.OpenDeps, ",")
	}
	meta := []string{state + "·" + task.Priority}
	if task.CheckTotal > 0 {
		meta = append(meta, fmt.Sprintf("%d/%d", task.CheckDone, task.CheckTotal))
	}
	if task.Spec != "" {
		tag := "spec:" + task.Spec
		if len(task.Covers) > 0 {
			tag += "(" + strings.Join(task.Covers, ",") + ")"
		}
		meta = append(meta, tag)
	}
	owner := ""
	if task.Owner != "" {
		owner = " @" + task.Owner
	}
	a.line("- %s [%s]%s %s", task.ID, strings.Join(meta, " · "), owner, task.Title)
	if task.Next != "" {
		a.line("  다음: %s", task.Next)
	}
	if task.Problem != "" {
		a.line("  문제: %s (%s)", task.Problem, task.Path)
	}
}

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
