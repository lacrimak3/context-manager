package store

import (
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

func MergeMetaMap(in map[string]any, unset []string, baseMeta, curMeta map[string]any, conflicts *[]string) (map[string]any, []string) {
	outSet := map[string]any{}
	outUnset := []string{}
	for key, val := range in {
		baseVal, baseOk := baseMeta[key]
		curVal, curOk := curMeta[key]
		if baseOk && reflect.DeepEqual(val, baseVal) {
			continue
		}
		if (!baseOk && !curOk) || (baseOk && curOk && reflect.DeepEqual(curVal, baseVal)) {
			outSet[key] = val
			continue
		}
		if curOk && reflect.DeepEqual(val, curVal) {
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
		if reflect.DeepEqual(curVal, baseMeta[key]) {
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
