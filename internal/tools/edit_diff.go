package tools

import (
	"fmt"
	"strings"
)

// Diff rendering limits. The model sees a short diff of what changed so it can
// verify the edit without re-reading the whole file.
const (
	editDiffMaxChars = 2000
	editDiffContext  = 2
	editDiffMaxCells = 250_000
)

type diffOpKind int

const (
	diffEqual diffOpKind = iota
	diffDelete
	diffInsert
)

type diffOp struct {
	kind diffOpKind
	text string
}

// formatEditDiff renders a compact line diff with line numbers and a little
// context. Old lines start with '-', new lines with '+'. Long diffs are cut
// with a note to read the file.
func formatEditDiff(oldContent, newContent string, maxChars int) string {
	oldLines := splitLinesForCounting(oldContent)
	newLines := splitLinesForCounting(newContent)
	ops := diffLineOps(oldLines, newLines)

	// Show changed lines plus a few unchanged lines around each change.
	show := make([]bool, len(ops))
	any := false
	for i, op := range ops {
		if op.kind == diffEqual {
			continue
		}
		any = true
		lo := i - editDiffContext
		if lo < 0 {
			lo = 0
		}
		hi := i + editDiffContext
		if hi >= len(ops) {
			hi = len(ops) - 1
		}
		for k := lo; k <= hi; k++ {
			show[k] = true
		}
	}
	if !any {
		return ""
	}

	var out strings.Builder
	oldLine, newLine := 1, 1
	i := 0
	for i < len(ops) {
		if !show[i] {
			switch ops[i].kind {
			case diffEqual:
				oldLine++
				newLine++
			case diffDelete:
				oldLine++
			case diffInsert:
				newLine++
			}
			i++
			continue
		}
		end := i
		for end < len(ops) && show[end] {
			end++
		}
		startOld, startNew := oldLine, newLine
		var body strings.Builder
		oldCount, newCount := 0, 0
		for k := i; k < end; k++ {
			op := ops[k]
			switch op.kind {
			case diffEqual:
				body.WriteString(" " + op.text + "\n")
				oldLine++
				newLine++
				oldCount++
				newCount++
			case diffDelete:
				body.WriteString("-" + op.text + "\n")
				oldLine++
				oldCount++
			case diffInsert:
				body.WriteString("+" + op.text + "\n")
				newLine++
				newCount++
			}
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", startOld, oldCount, startNew, newCount)
		out.WriteString(body.String())
		i = end
	}

	result := out.String()
	if maxChars > 0 && len(result) > maxChars {
		cut := result[:maxChars]
		if idx := strings.LastIndexByte(cut, '\n'); idx >= 0 {
			cut = cut[:idx+1]
		}
		result = cut + "[... diff cut; read the file to see the rest]\n"
	}
	return result
}

// diffLineOps produces a line-level edit script from old lines to new lines.
func diffLineOps(a, b []string) []diffOp {
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix &&
		a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	aMid := a[prefix : len(a)-suffix]
	bMid := b[prefix : len(b)-suffix]

	ops := make([]diffOp, 0, len(a)+len(b))
	for _, line := range a[:prefix] {
		ops = append(ops, diffOp{diffEqual, line})
	}
	if len(aMid) > 0 && len(bMid) > 0 && len(aMid)*len(bMid) <= editDiffMaxCells {
		ops = append(ops, lcsLineOps(aMid, bMid)...)
	} else {
		for _, line := range aMid {
			ops = append(ops, diffOp{diffDelete, line})
		}
		for _, line := range bMid {
			ops = append(ops, diffOp{diffInsert, line})
		}
	}
	for _, line := range a[len(a)-suffix:] {
		ops = append(ops, diffOp{diffEqual, line})
	}
	return ops
}

// lcsLineOps builds the longest-common-subsequence edit script for small
// middle sections. Larger sections fall back to delete-all then insert-all in
// diffLineOps.
func lcsLineOps(a, b []string) []diffOp {
	n, m := len(a), len(b)
	width := m + 1
	table := make([]int32, (n+1)*width)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				table[i*width+j] = table[(i+1)*width+j+1] + 1
			case table[(i+1)*width+j] >= table[i*width+j+1]:
				table[i*width+j] = table[(i+1)*width+j]
			default:
				table[i*width+j] = table[i*width+j+1]
			}
		}
	}
	ops := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{diffEqual, a[i]})
			i++
			j++
		case table[(i+1)*width+j] >= table[i*width+j+1]:
			ops = append(ops, diffOp{diffDelete, a[i]})
			i++
		default:
			ops = append(ops, diffOp{diffInsert, b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{diffDelete, a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{diffInsert, b[j]})
	}
	return ops
}
