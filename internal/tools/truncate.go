// Package tools implements the core tools (read, write, edit, bash) plus the
// optional websearch tool.
//
// The core tools are ported from pi packages/coding-agent/src/core/tools/;
// their names, descriptions, and JSON schemas are copied verbatim because
// models are RL-trained on them.
package tools

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Truncation limits. Ported from pi tools/truncate.ts.
const (
	DefaultMaxLines = 2000
	DefaultMaxBytes = 50 * 1024 // 50KB
)

// TruncationResult mirrors pi's TruncationResult.
type TruncationResult struct {
	Content               string
	Truncated             bool
	TruncatedBy           string // "lines" | "bytes" | ""
	TotalLines            int
	TotalBytes            int
	OutputLines           int
	OutputBytes           int
	LastLinePartial       bool
	FirstLineExceedsLimit bool
	MaxLines              int
	MaxBytes              int
}

// FormatSize renders bytes as a human-readable size. Ported from pi formatSize.
func FormatSize(bytes int) string {
	switch {
	case bytes < 1024:
		return fmt.Sprintf("%dB", bytes)
	case bytes < 1024*1024:
		return fmt.Sprintf("%.1fKB", float64(bytes)/1024)
	default:
		return fmt.Sprintf("%.1fMB", float64(bytes)/(1024*1024))
	}
}

// splitLinesForCounting mirrors pi's splitLinesForCounting: split on "\n" and
// drop a trailing empty produced by a final newline.
func splitLinesForCounting(content string) []string {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	if strings.HasSuffix(content, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// TruncateHead keeps the first N lines/bytes. Ported from pi truncateHead.
func TruncateHead(content string, maxLines, maxBytes int) TruncationResult {
	if maxLines == 0 {
		maxLines = DefaultMaxLines
	}
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}
	totalBytes := len(content)
	lines := splitLinesForCounting(content)
	totalLines := len(lines)

	if totalLines <= maxLines && totalBytes <= maxBytes {
		return TruncationResult{
			Content: content, Truncated: false, TruncatedBy: "",
			TotalLines: totalLines, TotalBytes: totalBytes,
			OutputLines: totalLines, OutputBytes: totalBytes,
			MaxLines: maxLines, MaxBytes: maxBytes,
		}
	}

	if len(lines) > 0 && len(lines[0]) > maxBytes {
		return TruncationResult{
			Content: "", Truncated: true, TruncatedBy: "bytes",
			TotalLines: totalLines, TotalBytes: totalBytes,
			FirstLineExceedsLimit: true,
			MaxLines:              maxLines, MaxBytes: maxBytes,
		}
	}

	var out []string
	outBytes := 0
	truncatedBy := "lines"
	for i := 0; i < len(lines) && i < maxLines; i++ {
		lineBytes := len(lines[i])
		if i > 0 {
			lineBytes++ // newline
		}
		if outBytes+lineBytes > maxBytes {
			truncatedBy = "bytes"
			break
		}
		out = append(out, lines[i])
		outBytes += lineBytes
	}
	if len(out) >= maxLines && outBytes <= maxBytes {
		truncatedBy = "lines"
	}
	outContent := strings.Join(out, "\n")
	return TruncationResult{
		Content: outContent, Truncated: true, TruncatedBy: truncatedBy,
		TotalLines: totalLines, TotalBytes: totalBytes,
		OutputLines: len(out), OutputBytes: len(outContent),
		MaxLines: maxLines, MaxBytes: maxBytes,
	}
}

// TruncateTail keeps the last N lines/bytes. Ported from pi truncateTail.
func TruncateTail(content string, maxLines, maxBytes int) TruncationResult {
	if maxLines == 0 {
		maxLines = DefaultMaxLines
	}
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}
	totalBytes := len(content)
	lines := splitLinesForCounting(content)
	totalLines := len(lines)

	if totalLines <= maxLines && totalBytes <= maxBytes {
		return TruncationResult{
			Content: content, Truncated: false, TruncatedBy: "",
			TotalLines: totalLines, TotalBytes: totalBytes,
			OutputLines: totalLines, OutputBytes: totalBytes,
			MaxLines: maxLines, MaxBytes: maxBytes,
		}
	}

	var out []string
	outBytes := 0
	truncatedBy := "lines"
	lastLinePartial := false
	for i := len(lines) - 1; i >= 0 && len(out) < maxLines; i-- {
		lineBytes := len(lines[i])
		if len(out) > 0 {
			lineBytes++ // newline
		}
		if outBytes+lineBytes > maxBytes {
			truncatedBy = "bytes"
			if len(out) == 0 {
				truncated := truncateStringToBytesFromEnd(lines[i], maxBytes)
				out = append([]string{truncated}, out...)
				outBytes = len(truncated)
				lastLinePartial = true
			}
			break
		}
		out = append([]string{lines[i]}, out...)
		outBytes += lineBytes
	}
	if len(out) >= maxLines && outBytes <= maxBytes {
		truncatedBy = "lines"
	}
	outContent := strings.Join(out, "\n")
	return TruncationResult{
		Content: outContent, Truncated: true, TruncatedBy: truncatedBy,
		TotalLines: totalLines, TotalBytes: totalBytes,
		OutputLines: len(out), OutputBytes: len(outContent),
		LastLinePartial: lastLinePartial,
		MaxLines:        maxLines, MaxBytes: maxBytes,
	}
}

// truncateStringToBytesFromEnd keeps the last maxBytes of s at a valid UTF-8
// boundary. Ported from pi truncateStringToBytesFromEnd.
func truncateStringToBytesFromEnd(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}

// collapseCarriageReturns keeps what a terminal would show on each line: the
// text after the last carriage return. Progress bars that redraw with \r
// collapse to their final frame. Ported from oppi collapseCarriageReturns.
func collapseCarriageReturns(text string) string {
	if !strings.ContainsRune(text, '\r') {
		return text
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if !strings.ContainsRune(line, '\r') {
			continue
		}
		parts := strings.Split(line, "\r")
		last := ""
		for j := len(parts) - 1; j >= 0; j-- {
			if parts[j] != "" {
				last = parts[j]
				break
			}
		}
		lines[i] = last
	}
	return strings.Join(lines, "\n")
}

// MiddleTruncation is the result of TruncateMiddle. Head and Tail are the two
// kept parts; the caller places a marker between them.
type MiddleTruncation struct {
	Head         string
	Tail         string
	Truncated    bool
	TruncatedBy  string // "lines" | "bytes" | ""
	HeadLines    int
	TailLines    int
	TotalLines   int
	OmittedBytes int
	MaxLines     int
	MaxBytes     int
}

// TruncateMiddle keeps about one third of the budget from the start and two
// thirds from the end, cutting on line boundaries where it can. Unlike
// TruncateTail, the start of a long output (headers, first errors) survives.
// Ported from oppi truncateMiddle.
func TruncateMiddle(content string, maxLines, maxBytes int) MiddleTruncation {
	if maxLines == 0 {
		maxLines = DefaultMaxLines
	}
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}
	totalBytes := len(content)
	lines := splitLinesForCounting(content)
	totalLines := len(lines)
	if totalLines <= maxLines && totalBytes <= maxBytes {
		return MiddleTruncation{
			Head: content, Tail: "", Truncated: false,
			HeadLines: totalLines, TotalLines: totalLines,
			MaxLines: maxLines, MaxBytes: maxBytes,
		}
	}

	headBudget := maxLines / 3
	if headBudget < 1 {
		headBudget = 1
	}
	tailLineBudget := maxLines - headBudget

	var head, tail, truncatedBy string
	if totalBytes > maxBytes {
		truncatedBy = "bytes"
		headBytesBudget := maxBytes / 3
		tailBytesBudget := maxBytes - headBytesBudget

		headEnd := headBytesBudget
		if idx := strings.LastIndexByte(content[:headBytesBudget], '\n'); idx >= headBytesBudget/2 {
			headEnd = idx + 1
		}
		tailStart := len(content) - tailBytesBudget
		if rel := strings.IndexByte(content[tailStart:], '\n'); rel >= 0 && rel <= tailBytesBudget/2 {
			tailStart += rel + 1
		}
		if tailStart < headEnd {
			tailStart = headEnd
		}
		head = keepFirstLines(content[:headEnd], headBudget)
		tail = keepLastLines(content[tailStart:], tailLineBudget)
	} else {
		truncatedBy = "lines"
		head = strings.Join(lines[:headBudget], "\n")
		tailStartLine := totalLines - tailLineBudget
		if tailStartLine < headBudget {
			tailStartLine = headBudget
		}
		tail = strings.Join(lines[tailStartLine:], "\n")
	}

	headLines := len(splitLinesForCounting(head))
	tailLines := len(splitLinesForCounting(tail))
	omitted := totalBytes - len(head) - len(tail)
	if omitted < 0 {
		omitted = 0
	}
	return MiddleTruncation{
		Head: head, Tail: tail, Truncated: true, TruncatedBy: truncatedBy,
		HeadLines: headLines, TailLines: tailLines, TotalLines: totalLines,
		OmittedBytes: omitted, MaxLines: maxLines, MaxBytes: maxBytes,
	}
}

// ShapeCapturedOutput builds the middle truncation for a captured command
// output. head and tail are the retained start and end; omittedBytes counts
// text already dropped between them; totalLines is the true line count of the
// whole output.
func ShapeCapturedOutput(head, tail string, omittedBytes int64, totalLines, maxLines, maxBytes int) MiddleTruncation {
	tr := TruncateMiddle(head+tail, maxLines, maxBytes)
	if omittedBytes <= 0 {
		return tr
	}
	if tr.Truncated {
		tr.OmittedBytes += int(omittedBytes)
		tr.TotalLines = totalLines
		return tr
	}
	// The capture dropped bytes between head and tail, but the text before
	// collapsing was small enough to fit the limits. Keep both parts and mark
	// the gap as omitted.
	return MiddleTruncation{
		Head: head, Tail: tail, Truncated: true, TruncatedBy: "",
		HeadLines:  len(splitLinesForCounting(head)),
		TailLines:  len(splitLinesForCounting(tail)),
		TotalLines: totalLines, OmittedBytes: int(omittedBytes),
		MaxLines: maxLines, MaxBytes: maxBytes,
	}
}

// keepFirstLines keeps at most n lines from the start of s.
func keepFirstLines(s string, n int) string {
	lines := splitLinesForCounting(s)
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[:n], "\n")
}

// keepLastLines keeps at most n lines from the end of s.
func keepLastLines(s string, n int) string {
	lines := splitLinesForCounting(s)
	if len(lines) <= n {
		return s
	}
	if n <= 0 {
		return ""
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}
