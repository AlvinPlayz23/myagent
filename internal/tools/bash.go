package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/AlvinPlayz23/myagent/internal/types"
)

// Execution bounds.
const (
	// bashWaitDelay caps how long Wait blocks on output pipes still held by
	// orphaned descendants after the shell dies; past it the pipes are
	// force-closed, so a timeout or abort always returns instead of hanging.
	bashWaitDelay = 5 * time.Second
	// bashMaxBufferedBytes caps in-memory output: the first bashHeadBytes
	// and the most recent bashTailBytes are kept, so both the start and the
	// end of a long output are available.
	bashMaxBufferedBytes = 256 << 10
	// bashHeadBytes is the part of the buffer kept for the start of output.
	bashHeadBytes = 64 << 10
	// bashTailBytes is the part of the buffer kept for the end of output.
	bashTailBytes = bashMaxBufferedBytes - bashHeadBytes
	// bashTrimSlack amortizes buffer compaction: trimming happens only once
	// the buffer overshoots the cap by this much.
	bashTrimSlack = 64 << 10
	// bashMaxFullOutputBytes caps the saved full-output file so a runaway
	// command cannot fill the disk.
	bashMaxFullOutputBytes = 32 << 20
	// maxTimeoutSecs bounds the model-supplied timeout so a bogus value
	// cannot overflow the context-deadline arithmetic.
	maxTimeoutSecs = 24 * 60 * 60
)

// BashTool executes a shell command in the working directory. Ported from pi
// bash.ts: streams stdout+stderr, supports an optional per-call timeout (in
// seconds, no default), keeps the start and end of long output, collapses
// carriage-return progress frames, and streams the raw output to a temp file
// so the full output can be saved when the model view is truncated.
type BashTool struct {
	Cwd string
}

func (t *BashTool) Name() string { return "bash" }

func (t *BashTool) Description() string {
	// Verbatim from pi bash.ts createBashToolDefinition.
	return fmt.Sprintf(
		"Execute a bash command in the current working directory. Returns stdout and stderr. "+
			"Output is truncated to the first and last part when it exceeds %d lines or %dKB (whichever is hit first). "+
			"If truncated, full output is saved to a temp file. Optionally provide a timeout in seconds.",
		DefaultMaxLines, DefaultMaxBytes/1024,
	)
}

func (t *BashTool) Parameters() map[string]any {
	// Ported verbatim from pi bash.ts bashSchema.
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{"type": "string", "description": "Bash command to execute"},
			"timeout": map[string]any{"type": "number", "description": "Timeout in seconds (optional, no default timeout)"},
		},
		"required": []string{"command"},
	}
}

func (t *BashTool) Execute(ctx context.Context, _ string, args map[string]any) (*types.ToolResult, error) {
	command, ok := argString(args, "command")
	if !ok || command == "" {
		return nil, fmt.Errorf("bash: missing required 'command' argument")
	}

	// Optional timeout (seconds). Applied as a derived context.
	runCtx := ctx
	var cancel context.CancelFunc
	timedOut := false
	var timeoutSecs float64
	if secs, ok := args["timeout"]; ok {
		f, isNum := secs.(float64)
		if !isNum || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 || f > maxTimeoutSecs {
			return nil, fmt.Errorf("bash: timeout must be a positive number of seconds up to %d", maxTimeoutSecs)
		}
		timeoutSecs = f
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(f*float64(time.Second)))
		defer cancel()
	}

	shell, shellArgs := shellConfig()
	cmd := exec.CommandContext(runCtx, shell, append(shellArgs, command)...)
	cmd.Dir = t.Cwd
	cmd.WaitDelay = bashWaitDelay

	// Combine stdout and stderr into a single ordered stream. Keep a bounded
	// head and tail in memory and stream the raw output to a temp file, so a
	// truncated run can save the complete output even past the memory cap.
	fullFile, fileErr := os.CreateTemp("", "myagent-bash-*.log")
	fullName := ""
	if fileErr == nil {
		fullName = fullFile.Name()
	} else {
		fullFile = nil
	}
	output := newOutputCapture(bashHeadBytes, bashTailBytes, bashTrimSlack, bashMaxFullOutputBytes)
	output.attachFile(fullFile)
	cmd.Stdout = output
	cmd.Stderr = output

	// Contain the whole child tree: a process group on Unix, a Job Object on
	// Windows. On cancellation cmd.Cancel tears down the tree, not just the
	// shell; WaitDelay guarantees Wait returns even when orphaned
	// grandchildren keep the output pipes open.
	prepareProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("bash: start %s: %w", shell, err)
	}
	pg, err := attachProcessGroup(cmd)
	if err != nil {
		// Tree containment unavailable (e.g. nested-job restrictions on
		// Windows): degrade to killing just the shell rather than failing.
		pg = &processGroup{kill: func() { _ = cmd.Process.Kill() }, release: func() {}}
	}
	cmd.Cancel = func() error { pg.kill(); return nil }

	waitErr := cmd.Wait()
	pg.release()
	output.closeFile()

	// ErrWaitDelay means the process ended but orphaned descendants held the
	// pipes until WaitDelay force-closed them; the command itself completed.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		waitErr = nil
	}

	// Distinguish timeout vs. abort vs. exit code.
	if runCtx.Err() == context.DeadlineExceeded {
		timedOut = true
	}

	snap := output.snapshot()
	totalLines := int(snap.newlines)
	if snap.totalBytes > 0 && !snap.endsWithNewline {
		totalLines++
	}

	// Collapse progress-bar frames, then keep the start and end of the output.
	head := collapseCarriageReturns(snap.head)
	tail := collapseCarriageReturns(snap.tail)
	tr := ShapeCapturedOutput(head, tail, snap.omitted, totalLines, DefaultMaxLines, DefaultMaxBytes)
	text := tr.Head
	var details map[string]any
	if tr.Truncated {
		fullPath := ""
		if fullName != "" && !snap.fileFailed {
			fullPath = fullName
		} else if fullName != "" {
			_ = os.Remove(fullName)
		}
		fullInfo := " Full output could not be saved."
		if fullPath != "" {
			fullInfo = " Full output: " + fullPath
			if snap.filePartial {
				fullInfo = fmt.Sprintf(" Full output: %s (saved the first %s only)", fullPath, FormatSize(bashMaxFullOutputBytes))
			}
		}
		firstOmitted := tr.HeadLines + 1
		lastOmitted := tr.TotalLines - tr.TailLines
		if lastOmitted < firstOmitted {
			lastOmitted = firstOmitted
		}
		marker := fmt.Sprintf("[... %s omitted (lines %d-%d of %d).%s ...]",
			FormatSize(tr.OmittedBytes), firstOmitted, lastOmitted, tr.TotalLines, fullInfo)
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += marker
		if tr.Tail != "" {
			text += "\n" + tr.Tail
		}
		details = map[string]any{
			"truncation":   tr,
			"truncatedBy":  tr.TruncatedBy,
			"omittedBytes": tr.OmittedBytes,
			"totalLines":   tr.TotalLines,
		}
		if fullPath != "" {
			details["fullOutputPath"] = fullPath
			if snap.filePartial {
				details["fullOutputTruncated"] = true
			}
		}
	} else if fullName != "" {
		// No truncation: do not leave a temp file behind.
		_ = os.Remove(fullName)
	}

	appendStatus := func(base, status string) string {
		if base != "" {
			return base + "\n\n" + status
		}
		return status
	}

	// Aborted (parent context cancelled, not our timeout).
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s", appendStatus(text, "Command aborted"))
	}
	if timedOut {
		return nil, fmt.Errorf("%s", appendStatus(text, fmt.Sprintf("Command timed out after %g seconds", timeoutSecs)))
	}
	if waitErr != nil {
		if exitErr, ok := waitErr.(*exec.ExitError); ok {
			return nil, fmt.Errorf("%s", appendStatus(text, exitMessage(exitErr)))
		}
		return nil, fmt.Errorf("%s", appendStatus(text, waitErr.Error()))
	}

	if text == "" {
		text = "(no output)"
	}
	return types.TextResult(text, details), nil
}

// outputCapture accumulates combined command output with bounded memory. It
// keeps the first headMax bytes and the most recent tailMax bytes, counts the
// bytes dropped between them, and streams the raw output to an optional temp
// file so the saved full output is complete.
type outputCapture struct {
	mu          sync.Mutex
	head        []byte
	tail        []byte
	headMax     int
	tailMax     int
	slack       int
	totalBytes  int64
	newlines    int64
	lastByte    byte
	omitted     int64
	file        *os.File
	fileLimit   int64
	fileWritten int64
	filePartial bool
	fileFailed  bool
}

func newOutputCapture(headMax, tailMax, slack int, fileLimit int64) *outputCapture {
	return &outputCapture{
		head:      make([]byte, 0, 4096),
		tail:      make([]byte, 0, 4096),
		headMax:   headMax,
		tailMax:   tailMax,
		slack:     slack,
		fileLimit: fileLimit,
	}
}

func (b *outputCapture) attachFile(f *os.File) { b.file = f }

func (b *outputCapture) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	b.totalBytes += int64(len(p))
	b.newlines += int64(bytes.Count(p, []byte{'\n'}))
	b.lastByte = p[len(p)-1]

	rest := p
	if len(b.head) < b.headMax {
		n := b.headMax - len(b.head)
		if n > len(rest) {
			n = len(rest)
		}
		b.head = append(b.head, rest[:n]...)
		rest = rest[n:]
	}
	if len(rest) > 0 {
		b.tail = append(b.tail, rest...)
		if excess := len(b.tail) - b.tailMax; excess > b.slack {
			b.omitted += int64(excess)
			copy(b.tail, b.tail[excess:])
			b.tail = b.tail[:len(b.tail)-excess]
		}
	}
	b.writeFileLocked(p)
	return len(p), nil
}

// writeFileLocked appends raw output to the full-output temp file up to the
// size cap. A write error disables the file instead of failing the command.
func (b *outputCapture) writeFileLocked(p []byte) {
	if b.file == nil || b.fileFailed || b.filePartial {
		return
	}
	remaining := b.fileLimit - b.fileWritten
	if remaining <= 0 {
		b.filePartial = true
		return
	}
	chunk := p
	if int64(len(chunk)) > remaining {
		chunk = chunk[:remaining]
		b.filePartial = true
	}
	if len(chunk) == 0 {
		return
	}
	if _, err := b.file.Write(chunk); err != nil {
		b.fileFailed = true
		_ = b.file.Close()
		b.file = nil
		return
	}
	b.fileWritten += int64(len(chunk))
}

func (b *outputCapture) closeFile() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.file != nil {
		if err := b.file.Close(); err != nil {
			b.fileFailed = true
		}
		b.file = nil
	}
}

type captureSnapshot struct {
	head            string
	tail            string
	omitted         int64
	totalBytes      int64
	newlines        int64
	endsWithNewline bool
	filePartial     bool
	fileFailed      bool
}

func (b *outputCapture) snapshot() captureSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return captureSnapshot{
		head:            string(b.head),
		tail:            string(b.tail),
		omitted:         b.omitted,
		totalBytes:      b.totalBytes,
		newlines:        b.newlines,
		endsWithNewline: b.totalBytes > 0 && b.lastByte == '\n',
		filePartial:     b.filePartial,
		fileFailed:      b.fileFailed,
	}
}

// shellConfig returns the shell and its command-string flag for the current OS.
//
// On Windows we must NOT use exec.LookPath("bash"): that resolves to
// C:\Windows\System32\bash.exe, the WSL launcher stub, which runs commands
// inside a Linux environment (failing entirely when WSL isn't installed, and
// operating on the wrong filesystem even when it is). Instead we resolve, in
// priority order:
//
//  1. the MYAGENT_SHELL env var (used verbatim), for full user control;
//  2. a real Git Bash / MSYS2 bash, explicitly excluding the System32 and
//     WindowsApps WSL stubs, so bash-style commands keep working;
//  3. cmd.exe via %ComSpec% as a guaranteed native fallback.
func shellConfig() (string, []string) {
	if shell := strings.TrimSpace(os.Getenv("MYAGENT_SHELL")); shell != "" {
		return shell, shellArgsFor(shell)
	}
	if runtime.GOOS == "windows" {
		if bash := findWindowsBash(); bash != "" {
			return bash, []string{"-c"}
		}
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = "cmd.exe"
		}
		return comspec, []string{"/C"}
	}
	return "/bin/sh", []string{"-c"}
}

// shellArgsFor picks the command-string flag for a shell path: "/C" for
// cmd.exe, "-Command" for PowerShell, and "-c" for everything else (bash/sh).
func shellArgsFor(shell string) []string {
	base := strings.ToLower(filepath.Base(shell))
	base = strings.TrimSuffix(base, ".exe")
	switch base {
	case "cmd":
		return []string{"/C"}
	case "powershell", "pwsh":
		return []string{"-Command"}
	default:
		return []string{"-c"}
	}
}

// isWSLStub reports whether a bash path is actually the Windows WSL launcher
// stub (System32\bash.exe) or a WindowsApps alias rather than a real bash.
func isWSLStub(path string) bool {
	lower := strings.ToLower(filepath.ToSlash(path))
	return strings.Contains(lower, "/system32/") || strings.Contains(lower, "/windowsapps/")
}

// findWindowsBash locates a real Git Bash / MSYS2 bash on Windows, explicitly
// skipping the System32/WindowsApps WSL stub. Returns "" if none is found.
func findWindowsBash() string {
	// 1. Common Git-for-Windows / MSYS2 install locations.
	var candidates []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		if root := os.Getenv(env); root != "" {
			candidates = append(candidates,
				filepath.Join(root, "Git", "bin", "bash.exe"),
				filepath.Join(root, "Git", "usr", "bin", "bash.exe"),
			)
		}
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		candidates = append(candidates,
			filepath.Join(local, "Programs", "Git", "bin", "bash.exe"),
		)
	}
	for _, c := range candidates {
		if !isWSLStub(c) && fileExists(c) {
			return c
		}
	}

	// 2. Walk PATH, skipping the System32/WindowsApps stubs.
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, "bash.exe")
		if !isWSLStub(candidate) && fileExists(candidate) {
			return candidate
		}
	}
	return ""
}

// fileExists reports whether path exists and is a regular file.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
