package protocol

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	Version               = "0.3.0"
	OKFVersion            = "0.3"
	KnowledgeRoot         = "knowledge"
	DefaultSearchLimit    = 20
	TrustUnverified       = "unverified"
	TrustMachineConfirmed = "machine-confirmed"
	TrustHumanReviewed    = "human-reviewed"
)

type Optional[T any] struct {
	Set   bool
	Value T
}

func Some[T any](v T) Optional[T] {
	return Optional[T]{Set: true, Value: v}
}

func (o Optional[T]) MarshalJSON() ([]byte, error) {
	if !o.Set {
		return []byte(`{"set":false}`), nil
	}
	return marshalJSON(struct {
		Set   bool `json:"set"`
		Value T    `json:"value"`
	}{Set: true, Value: o.Value})
}

func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		o.Set = false
		return nil
	}
	var probe struct {
		Set   *bool `json:"set"`
		Value T     `json:"value"`
	}
	if strings.HasPrefix(trimmed, "{") && unmarshalJSON(data, &probe) == nil && probe.Set != nil {
		o.Set = *probe.Set
		if o.Set {
			o.Value = probe.Value
		}
		return nil
	}
	var val T
	if err := unmarshalJSON(data, &val); err != nil {
		return err
	}
	o.Set = true
	o.Value = val
	return nil
}

type Scope struct {
	All    bool     `json:"all,omitempty"`
	Spaces []string `json:"spaces,omitempty"`
}

func ValidateWorkspace(name string) error {
	valid := name != "" && name != "." && name != ".." && name != "shared" && name != "all"
	for _, r := range name {
		valid = valid && (unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_')
	}
	if !valid {
		return fmt.Errorf("워크스페이스 이름에는 문자, 숫자, '-'와 '_'를 사용하세요: %s", name)
	}
	return nil
}

func containsStr(items []string, val string) bool {
	for _, item := range items {
		if item == val {
			return true
		}
	}
	return false
}

func appendUniqueStr(items []string, val string) []string {
	if containsStr(items, val) {
		return items
	}
	return append(items, val)
}

func ParseScope(text string) (Scope, error) {
	scope := Scope{}
	for _, value := range strings.Split(text, ",") {
		value = strings.TrimSpace(value)
		switch value {
		case "all":
			scope.All = true
		case "shared":
			scope.Spaces = appendUniqueStr(scope.Spaces, "")
		case "":
			return scope, fmt.Errorf("범위(scope)에 워크스페이스 이름, shared 또는 all을 지정하세요")
		default:
			if err := ValidateWorkspace(value); err != nil {
				return scope, err
			}
			scope.Spaces = appendUniqueStr(scope.Spaces, value)
		}
	}
	if len(scope.Spaces) == 1 && scope.Spaces[0] != "" {
		scope.Spaces = append(scope.Spaces, "")
	}
	return scope, nil
}

func ParseSpace(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "shared" {
		return "", nil
	}
	if text == "" || text == "all" || strings.Contains(text, ",") {
		return "", fmt.Errorf("범위(scope)에 워크스페이스 하나 또는 shared를 지정하세요")
	}
	return text, ValidateWorkspace(text)
}

func SpaceName(space string) string {
	if space == "" {
		return "shared"
	}
	return space
}

func TrustBadge(trust string, demoted, stale bool) string {
	if trust == "" {
		trust = TrustUnverified
	}
	out := trust
	if demoted {
		out += " · demoted"
	}
	if stale {
		out += " · stale"
	}
	return out
}

func FormatStart(s *Summary, guide string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "워크스페이스: %s (--scope %s)\n", s.Workspace, s.Workspace)
	if trimmed := strings.TrimSpace(guide); trimmed != "" {
		b.WriteString("\n" + trimmed + "\n")
	}
	if s.Entry != nil {
		if body := strings.TrimSpace(s.Entry.Body); body != "" {
			b.WriteString("\n" + body + "\n")
		}
	}
	return b.String()
}
