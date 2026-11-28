package core

import (
	"reflect"
	"slices"
	"strings"
)

func normalizeBody(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

func trimmedOpt(o Optional[string]) Optional[string] {
	if !o.Set {
		return Optional[string]{}
	}
	return Some(strings.TrimSpace(o.Value))
}

func effectiveConceptStatus(status string) string {
	status = strings.TrimSpace(status)
	if status == "" {
		return "active"
	}
	return status
}

func normalizeChecklistSection(sec string) string {
	sec = normalizeBody(sec)
	if sec == "" {
		return ""
	}
	lines := strings.Split(sec, "\n")
	out := make([]string, 0, len(lines))
	fenced := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			out = append(out, line)
			continue
		}
		if fenced {
			out = append(out, line)
			continue
		}
		if m := checkItemPattern.FindStringSubmatch(trimmed); m != nil {
			mark := "[ ]"
			if m[1] == "x" || m[1] == "X" {
				mark = "[x]"
			}
			out = append(out, "- "+mark+" "+strings.TrimSpace(m[2]))
			continue
		}
		if m := plainBulletRegexp.FindStringSubmatch(trimmed); m != nil {
			out = append(out, "- [ ] "+strings.TrimSpace(m[1]))
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func missingBaseConflict() error {
	return &ConflictError{
		Message:   "기준 버전을 찾을 수 없습니다. 문서를 다시 읽은 뒤 저장하세요",
		Conflicts: []string{"기준 버전"},
	}
}

func contentChangedBeyondVerified(baseRaw, curRaw string) bool {
	baseHead, baseBody := splitFrontmatter(baseRaw)
	curHead, curBody := splitFrontmatter(curRaw)
	if strings.ReplaceAll(baseBody, "\r\n", "\n") != strings.ReplaceAll(curBody, "\r\n", "\n") {
		return true
	}
	baseMeta, err1 := parseMeta(baseHead)
	curMeta, err2 := parseMeta(curHead)
	if err1 != nil || err2 != nil {
		return true
	}
	delete(baseMeta, "verified")
	delete(baseMeta, "generated")
	delete(curMeta, "verified")
	delete(curMeta, "generated")
	return !reflect.DeepEqual(baseMeta, curMeta)
}

func (h Home) prepareBaseMerge(rel, base, curRaw string, verify bool) (baseDoc, curDoc *Doc, skip bool, err error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return nil, nil, true, nil
	}
	baseRaw, found, err := h.fileAt(base, rel)
	if err != nil {
		return nil, nil, false, err
	}
	if !found {
		return nil, nil, false, missingBaseConflict()
	}
	if curRaw == baseRaw {
		return nil, nil, true, nil
	}
	if verify && contentChangedBeyondVerified(baseRaw, curRaw) {
		return nil, nil, false, &ConflictError{
			Message:   "기준 이후 변경된 내용이 있어 바로 확인할 수 없습니다. 문서를 다시 읽은 뒤 저장하세요",
			Conflicts: []string{"확인"},
		}
	}
	baseDoc = h.parseDoc(rel, baseRaw)
	if baseDoc.MetaErr != "" {
		return nil, nil, false, missingBaseConflict()
	}
	curDoc = h.parseDoc(rel, curRaw)
	if curDoc.MetaErr != "" {
		return nil, nil, false, errf("문서 속성이 손상되어 편집할 수 없습니다: %s", curDoc.MetaErr)
	}
	return baseDoc, curDoc, false, nil
}

func mergeComparable[T comparable](in Optional[T], base, cur T, label string, conflicts *[]string) Optional[T] {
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

func mergeSlice[T comparable](in Optional[[]T], base, cur []T, clean func([]T) []T, label string, conflicts *[]string) Optional[[]T] {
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

func mergeRenderedSection[T any](in Optional[T], inRendered, baseRendered, curRendered, label string, conflicts *[]string) Optional[T] {
	if !in.Set || inRendered == baseRendered {
		return Optional[T]{}
	}
	if curRendered == baseRendered {
		return in
	}
	if inRendered == curRendered {
		return Optional[T]{}
	}
	*conflicts = appendUnique(*conflicts, label)
	return Optional[T]{}
}

func (h Home) mergeBodyField(in Optional[string], baseBody, curBody string, conflicts *[]string) (Optional[string], error) {
	if !in.Set {
		return Optional[string]{}, nil
	}
	inNorm, baseNorm, curNorm := normalizeBody(in.Value), normalizeBody(baseBody), normalizeBody(curBody)
	if inNorm == baseNorm || inNorm == curNorm {
		return Optional[string]{}, nil
	}
	if curNorm == baseNorm {
		return Some(inNorm), nil
	}
	merged, conflict, err := h.mergeFile(curNorm, baseNorm, inNorm)
	if err != nil {
		return Optional[string]{}, err
	}
	if conflict {
		*conflicts = appendUnique(*conflicts, "본문")
		return Optional[string]{}, nil
	}
	return Some(normalizeBody(merged)), nil
}

func (h Home) mergeConceptInput(rel, curRaw string, in ConceptInput) (ConceptInput, bool, error) {
	baseDoc, curDoc, skip, err := h.prepareBaseMerge(rel, in.Base, curRaw, in.Verify)
	if err != nil || skip {
		return in, false, err
	}
	conflicts := []string{}
	out := ConceptInput{By: in.By, Verify: in.Verify}
	out.Type = mergeComparable(in.Type, baseDoc.Type, curDoc.Type, "종류", &conflicts)
	out.Title = mergeComparable(in.Title, baseDoc.Title, curDoc.Title, "제목", &conflicts)
	out.Description = mergeComparable(trimmedOpt(in.Description), baseDoc.Description, curDoc.Description, "설명", &conflicts)
	out.Tags = mergeSlice(in.Tags, baseDoc.Tags, curDoc.Tags, cleanTags, "태그", &conflicts)
	out.Resource = mergeComparable(trimmedOpt(in.Resource), baseDoc.Resource, curDoc.Resource, "리소스", &conflicts)
	out.Status = mergeComparable(in.Status, effectiveConceptStatus(baseDoc.Status), effectiveConceptStatus(curDoc.Status), "상태", &conflicts)
	out.StaleAfter = mergeComparable(in.StaleAfter, baseDoc.StaleAfter, curDoc.StaleAfter, "만료일", &conflicts)
	out.Sources = mergeSlice(in.Sources, baseDoc.Sources, curDoc.Sources, cleanSources, "근거", &conflicts)
	out.Body, err = h.mergeBodyField(in.Body, baseDoc.Body, curDoc.Body, &conflicts)
	if err != nil {
		return ConceptInput{}, false, err
	}
	if len(conflicts) > 0 {
		return ConceptInput{}, false, &ConflictError{Conflicts: conflicts}
	}
	return out, !out.hasChanges(), nil
}

func (h Home) mergeSpecInput(rel, curRaw string, in SpecInput) (SpecInput, bool, error) {
	baseDoc, curDoc, skip, err := h.prepareBaseMerge(rel, in.Base, curRaw, in.Verify)
	if err != nil || skip {
		return in, false, err
	}
	baseSpec, curSpec := specOf(baseDoc), specOf(curDoc)
	conflicts := []string{}
	out := SpecInput{By: in.By, Verify: in.Verify}
	out.Title = mergeComparable(in.Title, baseDoc.Title, curDoc.Title, "제목", &conflicts)
	out.Description = mergeComparable(trimmedOpt(in.Description), baseDoc.Description, curDoc.Description, "설명", &conflicts)
	out.Status = mergeComparable(in.Status, baseSpec.Status, curSpec.Status, "상태", &conflicts)
	out.Sources = mergeSlice(in.Sources, baseDoc.Sources, curDoc.Sources, cleanSources, "근거", &conflicts)
	if in.Body.Set {
		out.Body, err = h.mergeBodyField(in.Body, baseDoc.Body, curDoc.Body, &conflicts)
		if err != nil {
			return SpecInput{}, false, err
		}
	} else {
		if in.Intent.Set {
			out.Intent = mergeComparable(Some(normalizeBody(in.Intent.Value)), normalizeBody(section(baseDoc.Body, sectionIntent)), normalizeBody(section(curDoc.Body, sectionIntent)), sectionIntent, &conflicts)
		}
		if in.Requirements.Set {
			inRendered := normalizeBody(formatSpecList(in.Requirements.Value, "R", false, reservedNumbers(baseDoc.Body, "R")))
			out.Requirements = mergeRenderedSection(in.Requirements, inRendered, normalizeBody(section(baseDoc.Body, sectionRequirements)), normalizeBody(section(curDoc.Body, sectionRequirements)), sectionRequirements, &conflicts)
		}
		if in.Decisions.Set {
			inRendered := normalizeBody(formatSpecList(in.Decisions.Value, "D", false, reservedNumbers(baseDoc.Body, "D")))
			out.Decisions = mergeRenderedSection(in.Decisions, inRendered, normalizeBody(section(baseDoc.Body, sectionDecisions)), normalizeBody(section(curDoc.Body, sectionDecisions)), sectionDecisions, &conflicts)
		}
		if in.Questions.Set {
			inRendered := normalizeBody(formatSpecList(in.Questions.Value, "Q", true, reservedNumbers(baseDoc.Body, "Q")))
			out.Questions = mergeRenderedSection(in.Questions, inRendered, normalizeBody(section(baseDoc.Body, sectionQuestions)), normalizeBody(section(curDoc.Body, sectionQuestions)), sectionQuestions, &conflicts)
		}
		if in.Verification.Set {
			out.Verification = mergeComparable(Some(normalizeBody(in.Verification.Value)), normalizeBody(section(baseDoc.Body, sectionVerification)), normalizeBody(section(curDoc.Body, sectionVerification)), sectionVerification, &conflicts)
		}
	}
	if len(conflicts) > 0 {
		return SpecInput{}, false, &ConflictError{Conflicts: conflicts}
	}
	return out, out.empty(), nil
}

func (h Home) mergeTaskInput(rel, curRaw string, in TaskInput) (TaskInput, bool, error) {
	baseDoc, curDoc, skip, err := h.prepareBaseMerge(rel, in.Base, curRaw, false)
	if err != nil || skip {
		return in, false, err
	}
	baseTask, curTask := taskOf(baseDoc), taskOf(curDoc)
	conflicts := []string{}
	out := TaskInput{By: in.By}
	out.Title = mergeComparable(in.Title, baseDoc.Title, curDoc.Title, "제목", &conflicts)
	out.Description = mergeComparable(trimmedOpt(in.Description), baseDoc.Description, curDoc.Description, "설명", &conflicts)
	out.Status = mergeComparable(in.Status, baseTask.Status, curTask.Status, "상태", &conflicts)
	out.Priority = mergeComparable(in.Priority, baseTask.Priority, curTask.Priority, "우선순위", &conflicts)
	out.Owner = mergeComparable(in.Owner, baseTask.Owner, curTask.Owner, "담당자", &conflicts)
	out.Spec = mergeComparable(in.Spec, baseTask.Spec, curTask.Spec, "스펙", &conflicts)
	out.Covers = mergeSlice(in.Covers, baseTask.Covers, curTask.Covers, cleanIDs, "커버 항목", &conflicts)
	out.DependsOn = mergeSlice(in.DependsOn, baseTask.DependsOn, curTask.DependsOn, cleanIDs, "선행 작업", &conflicts)
	if in.Goal.Set {
		out.Goal = mergeComparable(Some(normalizeBody(in.Goal.Value)), normalizeBody(section(baseDoc.Body, sectionGoal)), normalizeBody(section(curDoc.Body, sectionGoal)), sectionGoal, &conflicts)
	}
	if in.Current.Set {
		out.Current = mergeComparable(Some(normalizeBody(in.Current.Value)), normalizeBody(section(baseDoc.Body, sectionCurrent)), normalizeBody(section(curDoc.Body, sectionCurrent)), sectionCurrent, &conflicts)
	}
	if in.Next.Set {
		out.Next = mergeComparable(Some(normalizeBody(in.Next.Value)), normalizeBody(section(baseDoc.Body, sectionNext)), normalizeBody(section(curDoc.Body, sectionNext)), sectionNext, &conflicts)
	}
	if in.DoneWhen.Set {
		inRendered := normalizeChecklistSection(checklistText(in.DoneWhen.Value, parseChecklist(baseDoc.Body)))
		baseRendered := normalizeChecklistSection(section(baseDoc.Body, sectionDone))
		curRendered := normalizeChecklistSection(section(curDoc.Body, sectionDone))
		out.DoneWhen = mergeRenderedSection(in.DoneWhen, inRendered, baseRendered, curRendered, sectionDone, &conflicts)
	}
	if len(conflicts) > 0 {
		return TaskInput{}, false, &ConflictError{Conflicts: conflicts}
	}
	return out, out.empty(), nil
}
