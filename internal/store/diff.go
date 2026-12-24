package store

import (
	"fmt"
	"strings"
)

type diffOpKind int

const (
	opEqual diffOpKind = iota
	opDelete
	opInsert
)

type diffOp struct {
	kind diffOpKind
	text string
	aIdx int
	bIdx int
}

func splitDiffLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

func myersDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	if n == 0 {
		ops := make([]diffOp, m)
		for i, line := range b {
			ops[i] = diffOp{kind: opInsert, text: line, aIdx: 0, bIdx: i}
		}
		return ops
	}
	if m == 0 {
		ops := make([]diffOp, n)
		for i, line := range a {
			ops[i] = diffOp{kind: opDelete, text: line, aIdx: i, bIdx: 0}
		}
		return ops
	}

	prefix := 0
	for prefix < n && prefix < m && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < n-prefix && suffix < m-prefix && a[n-1-suffix] == b[m-1-suffix] {
		suffix++
	}

	ops := make([]diffOp, 0, n+m)
	for i := 0; i < prefix; i++ {
		ops = append(ops, diffOp{kind: opEqual, text: a[i], aIdx: i, bIdx: i})
	}

	midA := a[prefix : n-suffix]
	midB := b[prefix : m-suffix]
	if len(midA) > 0 || len(midB) > 0 {
		midOps := myersCore(midA, midB, prefix, prefix)
		ops = append(ops, midOps...)
	}

	for i := 0; i < suffix; i++ {
		ai := n - suffix + i
		bi := m - suffix + i
		ops = append(ops, diffOp{kind: opEqual, text: a[ai], aIdx: ai, bIdx: bi})
	}
	return ops
}

func myersCore(a, b []string, aOff, bOff int) []diffOp {
	n, m := len(a), len(b)
	if n == 0 {
		ops := make([]diffOp, m)
		for i, line := range b {
			ops[i] = diffOp{kind: opInsert, text: line, aIdx: aOff, bIdx: bOff + i}
		}
		return ops
	}
	if m == 0 {
		ops := make([]diffOp, n)
		for i, line := range a {
			ops[i] = diffOp{kind: opDelete, text: line, aIdx: aOff + i, bIdx: bOff}
		}
		return ops
	}

	maxD := n + m
	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, min(maxD+1, 256))

	found := -1
	for d := 0; d <= maxD; d++ {
		snap := make([]int, 2*d+1)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			snap[k+d] = x
			if x >= n && y >= m {
				found = d
				break
			}
		}
		trace = append(trace, snap)
		if found >= 0 {
			break
		}
	}

	rev := make([]diffOp, 0, n+m)
	x, y := n, m
	for d := found; d > 0; d-- {
		k := x - y
		prev := trace[d-1]
		var prevK int
		if k == -d || (k != d && prev[k-1+(d-1)] < prev[k+1+(d-1)]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[prevK+(d-1)]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			rev = append(rev, diffOp{kind: opEqual, text: a[x], aIdx: aOff + x, bIdx: bOff + y})
		}
		if x == prevX {
			y--
			rev = append(rev, diffOp{kind: opInsert, text: b[y], aIdx: aOff + x, bIdx: bOff + y})
		} else {
			x--
			rev = append(rev, diffOp{kind: opDelete, text: a[x], aIdx: aOff + x, bIdx: bOff + y})
		}
	}
	for x > 0 && y > 0 {
		x--
		y--
		rev = append(rev, diffOp{kind: opEqual, text: a[x], aIdx: aOff + x, bIdx: bOff + y})
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

func UnifiedDiff(rel, oldText, newText string, oldExists, newExists bool) string {
	oldNorm := strings.ReplaceAll(oldText, "\r\n", "\n")
	newNorm := strings.ReplaceAll(newText, "\r\n", "\n")
	if oldExists == newExists && oldNorm == newNorm {
		return ""
	}
	oldLines := splitDiffLines(oldNorm)
	newLines := splitDiffLines(newNorm)
	if !oldExists {
		oldLines = nil
	}
	if !newExists {
		newLines = nil
	}
	ops := myersDiff(oldLines, newLines)

	type hunk struct {
		start int
		end   int
	}
	const ctxLines = 3
	var hunks []hunk
	for i, op := range ops {
		if op.kind == opEqual {
			continue
		}
		s := max(0, i-ctxLines)
		e := min(len(ops), i+ctxLines+1)
		if len(hunks) > 0 && s <= hunks[len(hunks)-1].end {
			hunks[len(hunks)-1].end = e
		} else {
			hunks = append(hunks, hunk{start: s, end: e})
		}
	}
	if len(hunks) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("diff --git a/" + rel + " b/" + rel + "\n")
	if !oldExists {
		b.WriteString("new file mode 100644\n")
		b.WriteString("--- /dev/null\n")
		b.WriteString("+++ b/" + rel + "\n")
	} else if !newExists {
		b.WriteString("deleted file mode 100644\n")
		b.WriteString("--- a/" + rel + "\n")
		b.WriteString("+++ /dev/null\n")
	} else {
		b.WriteString("--- a/" + rel + "\n")
		b.WriteString("+++ b/" + rel + "\n")
	}

	for _, h := range hunks {
		slice := ops[h.start:h.end]
		oldStart := 0
		newStart := 0
		oldCount := 0
		newCount := 0
		for _, op := range slice {
			switch op.kind {
			case opEqual:
				if oldCount == 0 && oldStart == 0 {
					oldStart = op.aIdx + 1
				}
				if newCount == 0 && newStart == 0 {
					newStart = op.bIdx + 1
				}
				oldCount++
				newCount++
			case opDelete:
				if oldCount == 0 && oldStart == 0 {
					oldStart = op.aIdx + 1
				}
				if newCount == 0 && newStart == 0 {
					newStart = op.bIdx
				}
				oldCount++
			case opInsert:
				if oldCount == 0 && oldStart == 0 {
					oldStart = op.aIdx
				}
				if newCount == 0 && newStart == 0 {
					newStart = op.bIdx + 1
				}
				newCount++
			}
		}
		if oldCount == 0 {
			oldStart = max(0, oldStart)
		}
		if newCount == 0 {
			newStart = max(0, newStart)
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, op := range slice {
			switch op.kind {
			case opEqual:
				b.WriteByte(' ')
			case opDelete:
				b.WriteByte('-')
			case opInsert:
				b.WriteByte('+')
			}
			b.WriteString(op.text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

type editHunk struct {
	start int
	end   int
	lines []string
}

func collectEdits(base, side []string) []editHunk {
	ops := myersDiff(base, side)
	var edits []editHunk
	var cur *editHunk
	flush := func() {
		if cur != nil {
			edits = append(edits, *cur)
			cur = nil
		}
	}
	for _, op := range ops {
		switch op.kind {
		case opEqual:
			flush()
		case opDelete:
			if cur == nil {
				cur = &editHunk{start: op.aIdx, end: op.aIdx + 1}
			} else {
				cur.end = op.aIdx + 1
			}
		case opInsert:
			if cur == nil {
				cur = &editHunk{start: op.aIdx, end: op.aIdx}
			}
			cur.lines = append(cur.lines, op.text)
		}
	}
	flush()
	return edits
}

func linesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func hunksOverlap(a, b editHunk) bool {
	if a.start == a.end && b.start == b.end {
		return a.start == b.start
	}
	if a.start == a.end {
		return a.start >= b.start && a.start <= b.end
	}
	if b.start == b.end {
		return b.start >= a.start && b.start <= a.end
	}
	return a.start < b.end && b.start < a.end
}

func Diff3Merge(current, base, incoming string) (string, bool) {
	curNorm := mergeFileText(current)
	baseNorm := mergeFileText(base)
	incNorm := mergeFileText(incoming)
	if curNorm == incNorm || curNorm == baseNorm {
		return incNorm, false
	}
	if incNorm == baseNorm {
		return curNorm, false
	}

	baseLines := splitDiffLines(baseNorm)
	curLines := splitDiffLines(curNorm)
	incLines := splitDiffLines(incNorm)

	curEdits := collectEdits(baseLines, curLines)
	incEdits := collectEdits(baseLines, incLines)

	var out []string
	pos := 0
	ci, ii := 0, 0
	for ci < len(curEdits) || ii < len(incEdits) {
		if ii >= len(incEdits) || (ci < len(curEdits) && curEdits[ci].end < incEdits[ii].start && !hunksOverlap(curEdits[ci], incEdits[ii])) {
			e := curEdits[ci]
			out = append(out, baseLines[pos:e.start]...)
			out = append(out, e.lines...)
			pos = e.end
			ci++
			continue
		}
		if ci >= len(curEdits) || (incEdits[ii].end < curEdits[ci].start && !hunksOverlap(curEdits[ci], incEdits[ii])) {
			e := incEdits[ii]
			out = append(out, baseLines[pos:e.start]...)
			out = append(out, e.lines...)
			pos = e.end
			ii++
			continue
		}
		ce := curEdits[ci]
		ie := incEdits[ii]
		if ce.start == ie.start && ce.end == ie.end && linesEqual(ce.lines, ie.lines) {
			out = append(out, baseLines[pos:ce.start]...)
			out = append(out, ce.lines...)
			pos = ce.end
			ci++
			ii++
			continue
		}
		return "", true
	}
	out = append(out, baseLines[pos:]...)
	if len(out) == 0 {
		return "", false
	}
	return strings.Join(out, "\n") + "\n", false
}
