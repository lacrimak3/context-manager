package core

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
	specItemsBySpace := map[string]map[string]map[string]bool{}
	activeSpecsBySpace := map[string][]Spec{}
	tasksBySpace := map[string][]Task{}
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
			task := taskOf(doc)
			tasksBySpace[space] = append(tasksBySpace[space], task)
			if task.Problem != "" {
				add(rel, "invalid_task", "error", task.Problem)
			}
			if doc.Generated != nil && doc.Generated.At != "" {
				if _, ok := parseTimestamp(doc.Generated.At); !ok {
					add(rel, "invalid_timestamp", "error", "generated.at이 ISO 8601 형식이 아닙니다: "+doc.Generated.At)
				}
			}
			if checkDrift && !isTaskClosed(task.Status) {
				missing := []string{}
				for _, heading := range []string{sectionGoal, sectionDone, sectionNext} {
					if section(doc.Body, heading) == "" {
						missing = append(missing, heading)
					}
				}
				if len(missing) > 0 {
					add(rel, "empty_task_section", "warning", "비어 있는 작업 섹션: "+strings.Join(missing, ", "))
				}
			}
			continue
		}
		if layer == LayerSpecs {
			if doc.MetaErr != "" {
				add(rel, "invalid_frontmatter", "error", doc.MetaErr)
				continue
			}
			if isCanonicalSpec(rel) {
				spec := specOf(doc)
				if spec.Problem != "" {
					add(rel, "invalid_spec", "error", spec.Problem)
				}
				if specItemsBySpace[space] == nil {
					specItemsBySpace[space] = map[string]map[string]bool{}
				}
				idSet := map[string]bool{}
				for _, item := range spec.Items {
					idSet[item.ID] = true
				}
				specItemsBySpace[space][spec.ID] = idSet
				if checkDrift && strings.EqualFold(spec.Status, "active") {
					activeSpecsBySpace[space] = append(activeSpecsBySpace[space], spec)
					missing := []string{}
					for _, heading := range []string{sectionIntent, sectionRequirements, sectionVerification} {
						if section(doc.Body, heading) == "" {
							missing = append(missing, heading)
						}
					}
					if len(missing) > 0 {
						add(rel, "empty_spec_section", "warning", "비어 있는 스펙 섹션: "+strings.Join(missing, ", "))
					}
				}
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
			for _, link := range doc.Links {
				if _, err := os.Stat(h.path(link)); os.IsNotExist(err) {
					add(rel, "broken_link", "warning", "깨진 상대 링크: "+link)
				}
			}
			if checkDrift && !strings.EqualFold(doc.Status, "deprecated") && !strings.EqualFold(doc.Status, "done") && doc.Demoted {
				add(rel, "trust_demoted", "warning", "승인 이후 수정되어 재확인이 필요합니다")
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

	for space, tasks := range tasksBySpace {
		knownTasks := map[string]bool{}
		graph := map[string][]string{}
		for _, task := range tasks {
			if task.ID != "" {
				knownTasks[task.ID] = true
				graph[task.ID] = task.DependsOn
			}
		}
		specMap := specItemsBySpace[space]
		for _, task := range tasks {
			if len(task.Covers) > 0 && task.Spec == "" {
				add(task.Path, "broken_cover_ref", "error", "x-covers가 지정되었지만 x-spec이 없습니다")
			}
			if task.Spec != "" {
				items, ok := specMap[task.Spec]
				if !ok {
					add(task.Path, "broken_spec_ref", "error", "존재하지 않는 스펙을 가리킵니다: "+task.Spec)
				} else {
					for _, cov := range task.Covers {
						if !items[cov] {
							add(task.Path, "broken_cover_ref", "error", "스펙 '"+task.Spec+"'에 없는 항목 ID입니다: "+cov)
						}
					}
				}
			}
			for _, dep := range task.DependsOn {
				if dep == task.ID {
					add(task.Path, "broken_dependency", "error", "작업이 자기 자신을 선행 작업으로 가리킵니다: "+dep)
				} else if !knownTasks[dep] {
					add(task.Path, "broken_dependency", "error", "존재하지 않는 선행 작업을 가리킵니다: "+dep)
				}
			}
			if task.ID != "" && len(task.DependsOn) > 0 && hasDependencyCycle(graph, task.ID) {
				add(task.Path, "dependency_cycle", "error", "선행 작업에 순환 의존이 있습니다")
			}
		}
	}

	if checkDrift {
		for _, tasks := range tasksBySpace {
			statusByID := map[string]string{}
			for _, task := range tasks {
				if task.ID != "" {
					statusByID[task.ID] = task.Status
				}
			}
			for _, task := range tasks {
				if isTaskClosed(task.Status) {
					continue
				}
				for _, dep := range task.DependsOn {
					if strings.EqualFold(statusByID[dep], "deprecated") {
						add(task.Path, "deprecated_dependency", "warning", "폐기(deprecated)된 선행 작업을 참조합니다: "+dep)
					}
				}
			}
		}
		for space, specs := range activeSpecsBySpace {
			coveredBySpec := map[string]map[string]bool{}
			for _, task := range tasksBySpace[space] {
				if task.Spec == "" || strings.EqualFold(task.Status, "deprecated") {
					continue
				}
				if coveredBySpec[task.Spec] == nil {
					coveredBySpec[task.Spec] = map[string]bool{}
				}
				for _, cov := range task.Covers {
					coveredBySpec[task.Spec][cov] = true
				}
			}
			for _, spec := range specs {
				covered := coveredBySpec[spec.ID]
				uncovered := []string{}
				for _, item := range spec.Items {
					if (item.Kind == "R" || item.Kind == "US") && !covered[item.ID] {
						uncovered = append(uncovered, item.ID)
					}
				}
				if len(uncovered) > 0 {
					add(spec.Path, "uncovered_requirement", "warning", "작업에 배정되지 않은 요구사항: "+strings.Join(uncovered, ", "))
				}
			}
		}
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
