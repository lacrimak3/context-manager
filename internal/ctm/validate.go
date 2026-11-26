package ctm

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type ValidationIssue struct {
	Path     string `json:"path"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

var logDateHeading = regexp.MustCompile(`^## (\d{4}-\d{2}-\d{2})$`)

func (h Home) Validate(scope Scope, checkDrift bool) ([]ValidationIssue, error) {
	issues := []ValidationIssue{}
	add := func(rel, code, severity, msg string) {
		issues = append(issues, ValidationIssue{Path: rel, Code: code, Severity: severity, Message: msg})
	}

	rootIndex := knowledgeRoot + "/index.md"
	if raw, err := os.ReadFile(h.path(rootIndex)); os.IsNotExist(err) {
		add(rootIndex, "missing_index", "warning", "루트 index.md가 없습니다. ctm sync로 생성할 수 있습니다")
	} else if err == nil {
		head, _ := splitFrontmatter(string(raw))
		if strings.TrimSpace(head) == "" {
			add(rootIndex, "missing_okf_version", "warning", "루트 index.md에 okf_version 프론트매터가 없습니다")
		} else if meta, err := parseMeta(head); err != nil {
			add(rootIndex, "invalid_frontmatter", "error", err.Error())
		} else if metaText(meta, "okf_version") == "" {
			add(rootIndex, "missing_okf_version", "warning", "루트 index.md에 okf_version이 없습니다")
		}
	}

	logPath := knowledgeRoot + "/log.md"
	if raw, err := os.ReadFile(h.path(logPath)); err == nil {
		prevDate := ""
		for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "## ") {
				match := logDateHeading.FindStringSubmatch(trimmed)
				if match == nil {
					add(logPath, "invalid_log_heading", "error", "log.md 날짜 제목은 '## YYYY-MM-DD' 형식이어야 합니다: "+trimmed)
					continue
				}
				if prevDate != "" && match[1] > prevDate {
					add(logPath, "log_order", "error", "log.md는 최신 날짜가 위에 와야 합니다: "+match[1]+" > "+prevDate)
				}
				prevDate = match[1]
			}
		}
	}

	base := h.path(knowledgeRoot)
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != base && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !isMarkdown(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(h.Dir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.Name() == "index.md" && rel != rootIndex {
			if raw, err := os.ReadFile(p); err == nil {
				if head, _ := splitFrontmatter(string(raw)); strings.TrimSpace(head) != "" {
					add(rel, "subdir_index_frontmatter", "error", "하위 폴더 index.md에는 상단 속성(YAML)을 둘 수 없습니다")
				}
			}
		}
		return nil
	})

	paths, err := h.walkDocs()
	if err != nil {
		return nil, err
	}
	for _, rel := range paths {
		space, layer, _, ok := locate(rel)
		if !ok || !scope.includes(space) {
			continue
		}
		raw, err := os.ReadFile(h.path(rel))
		if err != nil {
			return nil, err
		}
		doc := h.parseDoc(rel, string(raw))
		if layer == LayerTasks {
			if problem := taskOf(doc).Problem; problem != "" {
				add(rel, "invalid_task", "error", problem)
			}
			continue
		}
		if doc.MetaErr != "" {
			add(rel, "invalid_frontmatter", "error", doc.MetaErr)
			continue
		}
		if doc.Type == "" {
			continue
		}
		if doc.Generated != nil && doc.Generated.At != "" {
			if _, ok := parseTimestamp(doc.Generated.At); !ok {
				add(rel, "invalid_timestamp", "error", "generated.at이 ISO 8601 형식이 아닙니다: "+doc.Generated.At)
			}
		}
		for _, v := range doc.Verified {
			if v.At != "" {
				if _, ok := parseTimestamp(v.At); !ok {
					add(rel, "invalid_timestamp", "error", "verified.at이 ISO 8601 형식이 아닙니다: "+v.At)
				}
			}
		}
		if doc.StaleAfter != "" {
			if _, ok := parseTimestamp(doc.StaleAfter); !ok {
				add(rel, "invalid_timestamp", "error", "stale_after가 ISO 8601 형식이 아닙니다: "+doc.StaleAfter)
			}
		}
		if doc.SupersededBy != "" {
			target, ok := resolveMarkdownTarget(path.Dir(rel), doc.SupersededBy)
			if !ok {
				add(rel, "broken_superseded_by", "error", "superseded_by 경로가 올바르지 않습니다: "+doc.SupersededBy)
			} else if _, err := os.Stat(h.path(target)); os.IsNotExist(err) {
				add(rel, "broken_superseded_by", "error", "superseded_by 대상 문서가 없습니다: "+doc.SupersededBy)
			}
		}
		for _, link := range doc.Links {
			if _, err := os.Stat(h.path(link)); os.IsNotExist(err) {
				add(rel, "broken_link", "warning", "깨진 상대 링크: "+link)
			}
		}
		if checkDrift && !strings.EqualFold(doc.Status, "deprecated") {
			if doc.Demoted {
				add(rel, "trust_demoted", "warning", "검증 이후 수정되어 신뢰 등급이 강등되었습니다 (재검증 필요)")
			}
			if doc.Stale {
				add(rel, "stale", "warning", "유효 기간(stale_after: "+doc.StaleAfter+")이 지났습니다")
			}
			for _, src := range doc.Sources {
				if src.Resource == "" || src.LastModified == "" {
					continue
				}
				srcTime, ok := parseTimestamp(src.LastModified)
				if !ok {
					add(rel, "invalid_timestamp", "error", "sources.last_modified가 ISO 8601 형식이 아닙니다: "+src.LastModified)
					continue
				}
				if filepath.IsAbs(src.Resource) {
					if info, err := os.Stat(src.Resource); err == nil && info.ModTime().After(srcTime.Add(time.Second)) {
						add(rel, "source_drift", "warning", "원본 근거 파일이 갱신되었습니다: "+src.Resource)
					}
				}
			}
		}
	}

	if checkDrift {
		desired, err := h.buildIndexes()
		if err != nil {
			return nil, err
		}
		for rel, want := range desired {
			if raw, err := os.ReadFile(h.path(rel)); err != nil || string(raw) != want {
				add(rel, "index_drift", "warning", "index.md가 현재 지식 목록과 다릅니다 (ctm sync로 동기화)")
			}
		}
	}

	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Severity != issues[j].Severity {
			return issues[i].Severity == "error"
		}
		if issues[i].Path != issues[j].Path {
			return issues[i].Path < issues[j].Path
		}
		return issues[i].Code < issues[j].Code
	})
	return issues, nil
}
