package ctm

import (
	"encoding/json"
	"strconv"
	"strings"
)

// ValidateAttributeFilter lets argv parsing report invalid conditions before
// making a request. Query execution validates the same conditions independently.
func ValidateAttributeFilter(expression string) error {
	_, _, err := attributeFilter(expression)
	return err
}

func documentFilter(scope Scope, expression string) (string, []any, error) {
	where, args := scopeFilter(scope)
	condition, values, err := attributeFilter(expression)
	if err != nil {
		return "", nil, err
	}
	if condition != "" {
		where += " AND " + condition
		args = append(args, values...)
	}
	return where, args, nil
}

// Keys are literal top-level names, or object paths with RFC 6901 escaping. Each step
// stays a VARIANT; only the expected value crosses the JSON input boundary.
func attributeFilter(expression string) (string, []any, error) {
	filters, operator, err := attributeConditions(expression)
	if err != nil {
		return "", nil, err
	}
	conditions := make([]string, 0, len(filters))
	args := make([]any, 0, len(filters))
	for _, filter := range filters {
		key, value, ok := strings.Cut(filter, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" {
			return "", nil, errf("--filter는 KEY=VALUE로 지정하세요: %s", filter)
		}
		keys := []string{key}
		if strings.HasPrefix(key, "/") {
			keys = strings.Split(key[1:], "/")
			for i, part := range keys {
				for j := 0; j < len(part); j++ {
					if part[j] == '~' {
						if j+1 == len(part) || part[j+1] != '0' && part[j+1] != '1' {
							return "", nil, errf("속성 경로에서 '~'는 '~0', '/'는 '~1'로 적으세요: %s", key)
						}
						j++
					}
				}
				keys[i] = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			}
		}
		if !json.Valid([]byte(value)) {
			if strings.HasPrefix(value, "\"") || strings.HasPrefix(value, "[") || strings.HasPrefix(value, "{") {
				return "", nil, errf("필터 값을 올바른 JSON으로 적으세요: %s", filter)
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				return "", nil, err
			}
			value = string(encoded)
		}
		query := "EXISTS (SELECT 1 FROM (SELECT d.attributes AS value) AS p0"
		var exists string
		for i, part := range keys {
			parent := "p" + strconv.Itoa(i) + ".value"
			field := "'" + quote(part) + "'"
			extract := "variant_extract(" + parent + ", " + field + ")"
			exists = "list_contains(variant_keys(" + parent + "), " + field + ")"
			query += " CROSS JOIN LATERAL (SELECT " + extract + " AS value) AS p" + strconv.Itoa(i+1)
		}
		candidate := "p" + strconv.Itoa(len(keys)) + ".value"
		query += " CROSS JOIN (SELECT ?::JSON::VARIANT AS value) AS expected WHERE " + exists +
			" AND CASE WHEN variant_type(" + candidate + ") = 'ARRAY'" +
			" THEN CASE WHEN variant_type(expected.value) = 'ARRAY'" +
			" THEN variant_contains(" + candidate + ", expected.value) ELSE false END" +
			" ELSE " + candidate + " IS NOT DISTINCT FROM expected.value END)"
		conditions = append(conditions, query)
		args = append(args, value)
	}
	if len(conditions) == 0 {
		return "", args, nil
	}
	return "(" + strings.Join(conditions, operator) + ")", args, nil
}

// Split only at unquoted operators outside JSON values. One expression may use
// either AND or OR; grouping the resulting SQL keeps scope and folder limits.
func attributeConditions(expression string) ([]string, string, error) {
	if strings.TrimSpace(expression) == "" {
		return nil, "", nil
	}
	conditions := []string{}
	start := 0
	inValue, quoted, escaped := false, false, false
	var brackets []byte
	var operator byte
	for i := 0; i < len(expression); i++ {
		c := expression[i]
		if quoted {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				quoted = false
			}
			continue
		}
		if (c == '&' || c == '|') && len(brackets) == 0 {
			condition := strings.TrimSpace(expression[start:i])
			if condition == "" {
				return nil, "", errf("%c 양쪽에 KEY=VALUE 조건을 입력하세요", c)
			}
			if operator != 0 && operator != c {
				return nil, "", errf("한 필터 식에는 &와 | 중 한 종류만 사용하세요")
			}
			operator = c
			conditions = append(conditions, condition)
			start, inValue = i+1, false
			continue
		}
		if !inValue {
			inValue = c == '='
			continue
		}
		switch c {
		case '"':
			quoted = true
		case '[', '{':
			brackets = append(brackets, c)
		case ']', '}':
			if len(brackets) == 0 || c == ']' && brackets[len(brackets)-1] != '[' || c == '}' && brackets[len(brackets)-1] != '{' {
				return nil, "", errf("필터 값을 올바른 JSON으로 적으세요")
			}
			brackets = brackets[:len(brackets)-1]
		}
	}
	if quoted || len(brackets) != 0 {
		return nil, "", errf("필터 값의 따옴표와 괄호를 닫으세요")
	}
	condition := strings.TrimSpace(expression[start:])
	if condition == "" {
		return nil, "", errf("%c 양쪽에 KEY=VALUE 조건을 입력하세요", operator)
	}
	join := " AND "
	if operator == '|' {
		join = " OR "
	}
	return append(conditions, condition), join, nil
}
