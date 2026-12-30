package tools

import (
	"fmt"
	"strconv"
	"strings"
)

type lineDiffOp struct {
	kind byte
	line string
}

func myersLineDiff(a, b []string) []lineDiffOp {
	n, m := len(a), len(b)
	prefix := 0
	for prefix < n && prefix < m && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < n-prefix && suffix < m-prefix && a[n-1-suffix] == b[m-1-suffix] {
		suffix++
	}
	out := make([]lineDiffOp, 0, n+m)
	for i := 0; i < prefix; i++ {
		out = append(out, lineDiffOp{kind: '=', line: a[i]})
	}
	midA := a[prefix : n-suffix]
	midB := b[prefix : m-suffix]
	out = append(out, myersMiddleOps(midA, midB)...)
	for i := n - suffix; i < n; i++ {
		out = append(out, lineDiffOp{kind: '=', line: a[i]})
	}
	return out
}

func myersMiddleOps(a, b []string) []lineDiffOp {
	n, m := len(a), len(b)
	maxD := min(n+m, 1024)
	width := 2*maxD + 3
	offset := maxD + 1
	v := make([]int, width)
	trace := make([][]int, 0, maxD+1)
	for d := 0; d <= maxD; d++ {
		trace = append(trace, append([]int(nil), v...))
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
			if x >= n && y >= m {
				return backtrackMyers(trace, a, b, offset)
			}
		}
	}
	out := make([]lineDiffOp, 0, n+m)
	for _, l := range a {
		out = append(out, lineDiffOp{kind: '-', line: l})
	}
	for _, l := range b {
		out = append(out, lineDiffOp{kind: '+', line: l})
	}
	return out
}

func backtrackMyers(trace [][]int, a, b []string, offset int) []lineDiffOp {
	x, y := len(a), len(b)
	rev := make([]lineDiffOp, 0, x+y)
	for d := len(trace) - 1; d > 0; d-- {
		vprev := trace[d]
		k := x - y
		prevK := k - 1
		if k == -d || (k != d && vprev[offset+k-1] < vprev[offset+k+1]) {
			prevK = k + 1
		}
		prevX := vprev[offset+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			rev = append(rev, lineDiffOp{kind: '=', line: a[x-1]})
			x--
			y--
		}
		if d > 0 {
			if x == prevX {
				rev = append(rev, lineDiffOp{kind: '+', line: b[y-1]})
				y--
			} else {
				rev = append(rev, lineDiffOp{kind: '-', line: a[x-1]})
				x--
			}
		}
	}
	for x > 0 && y > 0 {
		rev = append(rev, lineDiffOp{kind: '=', line: a[x-1]})
		x--
		y--
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	out := make([]lineDiffOp, 0, len(rev))
	for i := 0; i < len(rev); {
		if rev[i].kind == '=' {
			out = append(out, rev[i])
			i++
			continue
		}
		var dels, adds []lineDiffOp
		for i < len(rev) && rev[i].kind != '=' {
			if rev[i].kind == '-' {
				dels = append(dels, rev[i])
			} else {
				adds = append(adds, rev[i])
			}
			i++
		}
		out = append(out, dels...)
		out = append(out, adds...)
	}
	return out
}

func applyReplacementsToOriginal(original string, replacements []editSpan) string {
	crlfOrig := make([]int, 0)
	for pos := 0; pos+1 < len(original); {
		idx := strings.Index(original[pos:], "\r\n")
		if idx < 0 {
			break
		}
		p := pos + idx
		crlfOrig = append(crlfOrig, p)
		pos = p + 2
	}
	crlfIdx := 0
	toOriginal := func(offset int) int {
		for crlfIdx < len(crlfOrig) && crlfOrig[crlfIdx]-crlfIdx < offset {
			crlfIdx++
		}
		return offset + crlfIdx
	}

	var parts []string
	endsWithCR := false
	push := func(part string) {
		if part == "" {
			return
		}
		if endsWithCR && part[0] == '\n' {
			parts = append(parts, "\n")
		}
		parts = append(parts, part)
		endsWithCR = part[len(part)-1] == '\r'
	}
	position := 0
	for _, r := range replacements {
		start := toOriginal(r.start)
		if start < position {
			continue
		}
		push(original[position:start])
		ending := getLineEndingAt(original, start)
		repl := r.newText
		if ending != "\n" {
			repl = strings.ReplaceAll(repl, "\n", ending)
		}
		push(repl)
		position = toOriginal(r.end)
	}
	push(original[position:])
	return strings.Join(parts, "")
}

func getLineEndingAt(content string, offset int) string {
	if offset > len(content) {
		offset = len(content)
	}
	lineFeed := strings.IndexByte(content[offset:], '\n')
	if lineFeed >= 0 {
		lineFeed += offset
	} else {
		lineFeed = strings.LastIndexByte(content, '\n')
	}
	if lineFeed < 0 {
		if strings.Contains(content, "\r") {
			return "\r"
		}
		return "\n"
	}
	if lineFeed > 0 && content[lineFeed-1] == '\r' {
		return "\r\n"
	}
	return "\n"
}

type displayDiffPart struct {
	kind  byte
	lines []string
}

func countDisplayLines(s string) int {
	return strings.Count(s, "\n") + 1
}

func formatDisplayDiffLines(parts []displayDiffPart, lineNumWidth, contextLines int) (string, int) {
	var out []string
	oldLineNum, newLineNum := 1, 1
	lastWasChange := false
	firstChanged := 0
	skipMarker := " " + strings.Repeat(" ", lineNumWidth) + " ..."
	pushNum := func(prefix byte, num int, line string) {
		out = append(out, fmt.Sprintf("%c%*d %s", prefix, lineNumWidth, num, line))
	}
	for i, part := range parts {
		isChange := part.kind == '+' || part.kind == '-'
		if isChange {
			if firstChanged == 0 {
				firstChanged = newLineNum
			}
			for _, line := range part.lines {
				if part.kind == '+' {
					pushNum('+', newLineNum, line)
					newLineNum++
				} else {
					pushNum('-', oldLineNum, line)
					oldLineNum++
				}
			}
			lastWasChange = true
			continue
		}
		nextIsChange := i+1 < len(parts) && parts[i+1].kind != '='
		raw := part.lines
		switch {
		case lastWasChange && nextIsChange:
			if len(raw) <= contextLines*2 {
				for _, line := range raw {
					pushNum(' ', oldLineNum, line)
					oldLineNum++
					newLineNum++
				}
			} else {
				for _, line := range raw[:contextLines] {
					pushNum(' ', oldLineNum, line)
					oldLineNum++
					newLineNum++
				}
				out = append(out, skipMarker)
				skipped := len(raw) - 2*contextLines
				oldLineNum += skipped
				newLineNum += skipped
				for _, line := range raw[len(raw)-contextLines:] {
					pushNum(' ', oldLineNum, line)
					oldLineNum++
					newLineNum++
				}
			}
		case lastWasChange:
			shown := min(len(raw), contextLines)
			for _, line := range raw[:shown] {
				pushNum(' ', oldLineNum, line)
				oldLineNum++
				newLineNum++
			}
			if skipped := len(raw) - shown; skipped > 0 {
				out = append(out, skipMarker)
				oldLineNum += skipped
				newLineNum += skipped
			}
		case nextIsChange:
			skipped := max(0, len(raw)-contextLines)
			if skipped > 0 {
				out = append(out, skipMarker)
				oldLineNum += skipped
				newLineNum += skipped
			}
			for _, line := range raw[skipped:] {
				pushNum(' ', oldLineNum, line)
				oldLineNum++
				newLineNum++
			}
		default:
			oldLineNum += len(raw)
			newLineNum += len(raw)
		}
		lastWasChange = false
	}
	return strings.Join(out, "\n"), firstChanged
}

func computeEditDiffDetails(path, original, finalText string) EditToolDetails {
	_, origBody := splitBOM(original)
	_, newBody := splitBOM(finalText)
	origBody = normalizeToLF(origBody)
	newBody = normalizeToLF(newBody)
	if origBody == newBody {
		return EditToolDetails{}
	}
	oldLines := splitLinesKeepEnds(origBody)
	newLines := splitLinesKeepEnds(newBody)
	ops := myersLineDiff(oldLines, newLines)
	lineNumWidth := len(strconv.Itoa(max(countDisplayLines(origBody), countDisplayLines(newBody))))
	parts := make([]displayDiffPart, 0, len(ops))
	for _, op := range ops {
		if len(parts) > 0 && parts[len(parts)-1].kind == op.kind {
			parts[len(parts)-1].lines = append(parts[len(parts)-1].lines, strings.TrimSuffix(op.line, "\n"))
		} else {
			parts = append(parts, displayDiffPart{kind: op.kind, lines: []string{strings.TrimSuffix(op.line, "\n")}})
		}
	}
	diffText, firstChanged := formatDisplayDiffLines(parts, lineNumWidth, 4)

	const ctx = 4
	var changeIdx []int
	oldBefore := make([]int, len(ops)+1)
	newBefore := make([]int, len(ops)+1)
	for i, op := range ops {
		oldBefore[i+1] = oldBefore[i]
		newBefore[i+1] = newBefore[i]
		if op.kind != '+' {
			oldBefore[i+1]++
		}
		if op.kind != '-' {
			newBefore[i+1]++
		}
		if op.kind != '=' {
			changeIdx = append(changeIdx, i)
		}
	}
	var patch strings.Builder
	patch.WriteString("--- " + path + "\n+++ " + path + "\n")
	if len(changeIdx) > 0 {
		type hunkGroup struct{ first, last int }
		var groups []hunkGroup
		cur := hunkGroup{first: changeIdx[0], last: changeIdx[0]}
		for _, idx := range changeIdx[1:] {
			if idx-cur.last-1 <= 2*ctx {
				cur.last = idx
			} else {
				groups = append(groups, cur)
				cur = hunkGroup{first: idx, last: idx}
			}
		}
		groups = append(groups, cur)
		prevHi := 0
		for gi, g := range groups {
			lo := max(prevHi, max(0, g.first-ctx))
			hi := min(len(ops), g.last+1+ctx)
			if gi+1 < len(groups) {
				hi = min(hi, max(lo, groups[gi+1].first-ctx))
			}
			prevHi = hi
			oldStart := oldBefore[lo] + 1
			newStart := newBefore[lo] + 1
			oldCount := oldBefore[hi] - oldBefore[lo]
			newCount := newBefore[hi] - newBefore[lo]
			if oldCount == 0 {
				oldStart--
			}
			if newCount == 0 {
				newStart--
			}
			fmt.Fprintf(&patch, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
			for _, op := range ops[lo:hi] {
				prefix := op.kind
				if prefix == '=' {
					prefix = ' '
				}
				writeDiffLine(&patch, prefix, op.line)
			}
		}
	}
	return EditToolDetails{
		Diff:             diffText,
		Patch:            patch.String(),
		FirstChangedLine: firstChanged,
	}
}

func spansFromBaseDiff(base, updated string) []editSpan {
	oldLines := splitLinesKeepEnds(base)
	ops := myersLineDiff(oldLines, splitLinesKeepEnds(updated))
	starts := make([]int, len(oldLines)+1)
	off := 0
	for i, l := range oldLines {
		starts[i] = off
		off += len(l)
	}
	starts[len(oldLines)] = off
	var out []editSpan
	oldIdx := 0
	for i := 0; i < len(ops); {
		if ops[i].kind == '=' {
			oldIdx++
			i++
			continue
		}
		startByte := starts[oldIdx]
		var nb strings.Builder
		for i < len(ops) && ops[i].kind != '=' {
			if ops[i].kind == '-' {
				oldIdx++
			} else {
				nb.WriteString(ops[i].line)
			}
			i++
		}
		out = append(out, editSpan{start: startByte, end: starts[oldIdx], newText: nb.String()})
	}
	return out
}
