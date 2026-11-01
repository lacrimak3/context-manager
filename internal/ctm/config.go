package ctm

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

var errf = fmt.Errorf

type Scope struct {
	Shared     bool     `json:"shared"`
	All        bool     `json:"all"`
	Workspaces []string `json:"workspaces"`
}

func DefaultScope() Scope { return Scope{Shared: true, Workspaces: []string{}} }
func ParseScope(text string) (Scope, error) {
	s := Scope{Workspaces: []string{}}
	for _, value := range strings.Split(text, ",") {
		value = strings.TrimSpace(value)
		switch value {
		case "shared":
			s.Shared = true
		case "all":
			s.All = true
		case "":
			return s, errf("조회 범위를 지정하세요")
		default:
			value = strings.TrimPrefix(value, "workspaces/")
			if err := ValidateWorkspace(value); err != nil {
				return s, err
			}
			if !contains(s.Workspaces, value) {
				s.Workspaces = append(s.Workspaces, value)
			}
		}
	}
	return s, nil
}
func contains(items []string, s string) bool {
	for _, x := range items {
		if x == s {
			return true
		}
	}
	return false
}
func ValidateWorkspace(name string) error {
	valid := name != "" && name != "." && name != ".." && name != "shared" && name != "all"
	for _, r := range name {
		valid = valid && (unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_')
	}
	if !valid {
		return errf("워크스페이스 이름에는 문자, 숫자, '-'와 '_'를 사용하세요: %s", name)
	}
	return nil
}
func ExpandHome(name string) (string, error) {
	if name == "~" || strings.HasPrefix(name, "~/") || strings.HasPrefix(name, "~\\") {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if name == "~" {
			return h, nil
		}
		return filepath.Join(h, name[2:]), nil
	}
	return name, nil
}
func AppHome() (string, error) {
	h := os.Getenv("CTM_HOME")
	if h == "" {
		u, e := os.UserHomeDir()
		if e != nil {
			return "", e
		}
		h = filepath.Join(u, ".ctm")
	}
	h, e := ExpandHome(h)
	if e != nil {
		return "", e
	}
	return filepath.Abs(h)
}

type Layout struct {
	Home   string
	System string
}

func Discover(home string) (Layout, error) {
	h, e := AppHome()
	if e != nil {
		return Layout{}, e
	}
	if home == "" {
		home = filepath.Join(h, "data")
	}
	home, e = ExpandHome(home)
	if e != nil {
		return Layout{}, e
	}
	home, e = filepath.Abs(home)
	return Layout{Home: home, System: filepath.Join(h, "system")}, e
}
func (l Layout) Ensure() error {
	for _, p := range []string{l.Shared(), filepath.Join(l.Home, "workspaces")} {
		if e := os.MkdirAll(p, 0755); e != nil {
			return e
		}
	}
	return nil
}
func (l Layout) Shared() string { return filepath.Join(l.Home, "shared") }
func (l Layout) Info() map[string]any {
	return map[string]any{"version": Version, "home": l.Home, "shared": l.Shared(), "workspaces": filepath.Join(l.Home, "workspaces"), "guide_command": "ctm guide"}
}
func (l Layout) Setup() (map[string]any, error) {
	s, e := Guide("setup")
	if e != nil {
		return nil, e
	}
	_, rest, ok := strings.Cut(s, "```markdown\n")
	template, _, end := strings.Cut(rest, "\n```")
	if !ok || !end {
		return nil, errf("설정 지침의 CTM 사용법 템플릿을 찾을 수 없습니다")
	}
	return map[string]any{"shared_path": l.Shared(), "workspaces_path": filepath.Join(l.Home, "workspaces"), "agent_instructions": template, "instructions": s}, nil
}
