package okf

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Issue struct {
	Path     string `json:"path"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

func ValidateRootIndex(rel string, meta map[string]any, metaErr string, exists bool) []Issue {
	if !exists {
		return []Issue{{Path: rel, Code: "missing_index", Severity: "warning", Message: "루트 index.md가 없습니다. ctm sync로 생성할 수 있습니다"}}
	}
	if metaErr != "" {
		return []Issue{{Path: rel, Code: "invalid_frontmatter", Severity: "error", Message: metaErr}}
	}
	if len(meta) == 0 || metaText(meta, "okf_version") == "" {
		return []Issue{{Path: rel, Code: "missing_okf_version", Severity: "warning", Message: "루트 index.md에 okf_version이 없습니다"}}
	}
	return nil
}

func ValidateDoc(rel string, f Fields, metaErr string, checkDrift bool) []Issue {
	if metaErr != "" {
		return []Issue{{Path: rel, Code: "invalid_frontmatter", Severity: "error", Message: metaErr}}
	}
	if f.Type == "" {
		return nil
	}
	issues := []Issue{}
	add := func(code, severity, msg string) {
		issues = append(issues, Issue{Path: rel, Code: code, Severity: severity, Message: msg})
	}
	if f.Generated != nil && f.Generated.At != "" {
		if _, ok := ParseTimestamp(f.Generated.At); !ok {
			add("invalid_timestamp", "error", "generated.at이 ISO 8601 형식이 아닙니다: "+f.Generated.At)
		}
	}
	for _, v := range f.Verified {
		if v.At != "" {
			if _, ok := ParseTimestamp(v.At); !ok {
				add("invalid_timestamp", "error", "verified.at이 ISO 8601 형식이 아닙니다: "+v.At)
			}
		}
	}
	if f.StaleAfter != "" {
		if _, ok := ParseTimestamp(f.StaleAfter); !ok {
			add("invalid_timestamp", "error", "stale_after가 ISO 8601 형식이 아닙니다: "+f.StaleAfter)
		}
	}
	if checkDrift && !strings.EqualFold(f.Status, "deprecated") && !strings.EqualFold(f.Status, "done") {
		if f.Demoted {
			add("trust_demoted", "warning", "검증 이후 수정되어 신뢰 등급이 강등되었습니다 (재검증 필요)")
		}
		if f.Stale {
			add("stale", "warning", "유효 기간(stale_after: "+f.StaleAfter+")이 지났습니다")
		}
		for _, src := range f.Sources {
			if src.Resource == "" || src.LastModified == "" {
				continue
			}
			srcTime, ok := ParseTimestamp(src.LastModified)
			if !ok {
				add("invalid_timestamp", "error", "sources.last_modified가 ISO 8601 형식이 아닙니다: "+src.LastModified)
				continue
			}
			if filepath.IsAbs(src.Resource) {
				if info, err := os.Stat(src.Resource); err == nil && info.ModTime().After(srcTime.Add(time.Second)) {
					add("source_drift", "warning", "원본 근거 파일이 갱신되었습니다: "+src.Resource)
				}
			}
		}
	}
	return issues
}
