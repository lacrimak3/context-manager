package store

import (
	"math"
	"reflect"
	"slices"
	"strings"
)

func NormalizeBody(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

func TrimmedOpt(o Optional[string]) Optional[string] {
	if !o.Set {
		return Optional[string]{}
	}
	return Some(strings.TrimSpace(o.Value))
}

func MissingBaseConflict() error {
	return &ConflictError{
		Message:   "기준 버전을 찾을 수 없습니다. 문서를 다시 읽은 뒤 저장하세요",
		Conflicts: []string{"기준 버전"},
	}
}

func ContentChangedBeyondKeys(baseRaw, curRaw string, ignoreKeys ...string) bool {
	baseHead, baseBody := SplitFrontmatter(baseRaw)
	curHead, curBody := SplitFrontmatter(curRaw)
	if strings.ReplaceAll(baseBody, "\r\n", "\n") != strings.ReplaceAll(curBody, "\r\n", "\n") {
		return true
	}
	baseMeta, err1 := ParseMeta(baseHead)
	curMeta, err2 := ParseMeta(curHead)
	if err1 != nil || err2 != nil {
		return true
	}
	for _, key := range ignoreKeys {
		delete(baseMeta, key)
		delete(curMeta, key)
	}
	return !reflect.DeepEqual(baseMeta, curMeta)
}

func MergeComparable[T comparable](in Optional[T], base, cur T, label string, conflicts *[]string) Optional[T] {
	if !in.Set || in.Value == base {
		return Optional[T]{}
	}
	if cur == base {
		return in
	}
	if in.Value == cur {
		return Optional[T]{}
	}
	*conflicts = appendUnique(*conflicts, label)
	return Optional[T]{}
}

func MergeSlice[T comparable](in Optional[[]T], base, cur []T, clean func([]T) []T, label string, conflicts *[]string) Optional[[]T] {
	if !in.Set {
		return Optional[[]T]{}
	}
	inVal, baseVal, curVal := clean(in.Value), clean(base), clean(cur)
	if slices.Equal(inVal, baseVal) {
		return Optional[[]T]{}
	}
	if slices.Equal(curVal, baseVal) {
		return Some(inVal)
	}
	if slices.Equal(inVal, curVal) {
		return Optional[[]T]{}
	}
	*conflicts = appendUnique(*conflicts, label)
	return Optional[[]T]{}
}

func normalizeMetaCompare(v any) any {
	v = NormalizeValue(v)
	switch typed := v.(type) {
	case int:
		return int64(typed)
	case int8:
		return int64(typed)
	case int16:
		return int64(typed)
	case int32:
		return int64(typed)
	case int64:
		return typed
	case uint:
		if uint64(typed) <= math.MaxInt64 {
			return int64(typed)
		}
		return uint64(typed)
	case uint8:
		return int64(typed)
	case uint16:
		return int64(typed)
	case uint32:
		return int64(typed)
	case uint64:
		if typed <= math.MaxInt64 {
			return int64(typed)
		}
		return typed
	case float32:
		f := float64(typed)
		if !math.IsNaN(f) && !math.IsInf(f, 0) && math.Trunc(f) == f && f >= float64(math.MinInt64) && f < 9223372036854775808.0 {
			return int64(f)
		}
		return f
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && math.Trunc(typed) == typed && typed >= float64(math.MinInt64) && typed < 9223372036854775808.0 {
			return int64(typed)
		}
		return typed
	case []string:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = item
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = normalizeMetaCompare(item)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, val := range typed {
			out[k] = normalizeMetaCompare(val)
		}
		return out
	default:
		rv := reflect.ValueOf(v)
		if rv.IsValid() && rv.Kind() == reflect.Slice {
			out := make([]any, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				out[i] = normalizeMetaCompare(rv.Index(i).Interface())
			}
			return out
		}
		return v
	}
}

func metaValuesEqual(a, b any) bool {
	return reflect.DeepEqual(normalizeMetaCompare(a), normalizeMetaCompare(b))
}

func MergeMetaMap(in map[string]any, unset []string, baseMeta, curMeta map[string]any, conflicts *[]string) (map[string]any, []string) {
	outSet := map[string]any{}
	outUnset := []string{}
	for key, val := range in {
		baseVal, baseOk := baseMeta[key]
		curVal, curOk := curMeta[key]
		if baseOk && metaValuesEqual(val, baseVal) {
			continue
		}
		if (!baseOk && !curOk) || (baseOk && curOk && metaValuesEqual(curVal, baseVal)) {
			outSet[key] = val
			continue
		}
		if curOk && metaValuesEqual(val, curVal) {
			continue
		}
		*conflicts = appendUnique(*conflicts, key)
	}
	for _, key := range unset {
		_, baseOk := baseMeta[key]
		curVal, curOk := curMeta[key]
		if !baseOk {
			continue
		}
		if !curOk {
			continue
		}
		if metaValuesEqual(curVal, baseMeta[key]) {
			outUnset = appendUnique(outUnset, key)
			continue
		}
		*conflicts = appendUnique(*conflicts, key)
	}
	if len(outSet) == 0 {
		outSet = nil
	}
	return outSet, outUnset
}

func (s Store) MergeBodyField(in Optional[string], baseBody, curBody string, conflicts *[]string) (Optional[string], error) {
	if !in.Set {
		return Optional[string]{}, nil
	}
	inNorm, baseNorm, curNorm := NormalizeBody(in.Value), NormalizeBody(baseBody), NormalizeBody(curBody)
	if inNorm == baseNorm || inNorm == curNorm {
		return Optional[string]{}, nil
	}
	if curNorm == baseNorm {
		return Some(inNorm), nil
	}
	merged, conflict, err := s.MergeFile(curNorm, baseNorm, inNorm)
	if err != nil {
		return Optional[string]{}, err
	}
	if conflict {
		*conflicts = appendUnique(*conflicts, "본문")
		return Optional[string]{}, nil
	}
	return Some(NormalizeBody(merged)), nil
}
