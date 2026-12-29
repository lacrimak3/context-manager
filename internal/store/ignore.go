package store

import (
	"os"
	"path"
	"strings"
)

const ignoreFile = ".ctmignore"

type ignoreRule struct {
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
	parts    []string
}

type ignoreMatcher struct {
	rules []ignoreRule
}

func isInternalExcluded(rel string) bool {
	if rel == "" || strings.Contains(rel, "\\") || strings.HasPrefix(rel, "/") {
		return true
	}
	if IsReservedIndex(rel) {
		return true
	}
	if rel == "skills/vendor" || strings.HasPrefix(rel, "skills/vendor/") {
		return true
	}
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if part == ".." || part == ".git" {
			return true
		}
		if i == 0 && part == ".ctm" {
			return true
		}
	}
	base := parts[len(parts)-1]
	return strings.HasPrefix(base, ".ctm-save-")
}

func parseIgnoreRules(content string) *ignoreMatcher {
	rules := []ignoreRule{}
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		line = trimmed
		negated := false
		if strings.HasPrefix(line, "!") {
			negated = true
			line = strings.TrimPrefix(line, "!")
		}
		dirOnly := false
		if strings.HasSuffix(line, "/") {
			dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		anchored := false
		if strings.HasPrefix(line, "/") {
			anchored = true
			line = strings.TrimPrefix(line, "/")
		}
		if line == "" {
			continue
		}
		if strings.Contains(line, "/") {
			anchored = true
		}
		rules = append(rules, ignoreRule{
			pattern:  line,
			negated:  negated,
			dirOnly:  dirOnly,
			anchored: anchored,
			parts:    strings.Split(line, "/"),
		})
	}
	return &ignoreMatcher{rules: rules}
}

func matchGlobParts(patParts, targetParts []string) bool {
	if len(patParts) == 0 {
		return len(targetParts) == 0
	}
	if patParts[0] == "**" {
		if matchGlobParts(patParts[1:], targetParts) {
			return true
		}
		if len(targetParts) > 0 && matchGlobParts(patParts, targetParts[1:]) {
			return true
		}
		return false
	}
	if len(targetParts) == 0 {
		return false
	}
	matched, err := path.Match(patParts[0], targetParts[0])
	if err != nil || !matched {
		return false
	}
	return matchGlobParts(patParts[1:], targetParts[1:])
}

func (m *ignoreMatcher) matchRule(rule ignoreRule, rel string, isDir bool) bool {
	if rule.dirOnly && !isDir {
		return false
	}
	if !rule.anchored {
		matched, err := path.Match(rule.pattern, path.Base(rel))
		return err == nil && matched
	}
	return matchGlobParts(rule.parts, strings.Split(rel, "/"))
}

func (m *ignoreMatcher) ignored(rel string, isDir bool) bool {
	if isInternalExcluded(rel) {
		return true
	}
	parts := strings.Split(rel, "/")
	state := false
	for _, rule := range m.rules {
		for i := 0; i < len(parts); i++ {
			cand := strings.Join(parts[:i+1], "/")
			candIsDir := isDir || i < len(parts)-1
			if m.matchRule(rule, cand, candIsDir) {
				state = !rule.negated
				break
			}
		}
	}
	return state
}

func (m *ignoreMatcher) canSkipDir(rel string) bool {
	if isInternalExcluded(rel) {
		return true
	}
	if !m.ignored(rel, true) {
		return false
	}
	dirParts := strings.Split(rel, "/")
	for _, rule := range m.rules {
		if !rule.negated {
			continue
		}
		if !rule.anchored {
			return false
		}
		if len(rule.parts) > len(dirParts) && matchPrefixParts(rule.parts[:len(dirParts)], dirParts) {
			return false
		}
		for _, part := range rule.parts {
			if part == "**" {
				return false
			}
		}
	}
	return true
}

func matchPrefixParts(patParts, dirParts []string) bool {
	for i := range dirParts {
		if i >= len(patParts) {
			return false
		}
		if patParts[i] == "**" {
			return true
		}
		matched, err := path.Match(patParts[i], dirParts[i])
		if err != nil || !matched {
			return false
		}
	}
	return true
}

func (s Store) loadIgnore() *ignoreMatcher {
	raw, err := os.ReadFile(s.Path(ignoreFile))
	if err != nil {
		return &ignoreMatcher{}
	}
	return parseIgnoreRules(string(raw))
}
