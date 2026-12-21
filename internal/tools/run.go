package tools

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// CaptureOptions configures RunCaptured.
type CaptureOptions struct {
	// Cwd is the working directory; empty means the process default.
	Cwd string
	// Stdin, when non-nil, is fed to the command and then closed.
	Stdin []byte
	// Timeout, when positive, bounds the run. Zero means no timeout.
	Timeout time.Duration
	// Env entries ("KEY=VALUE") are appended to the inherited environment.
	Env []string
}

// CaptureResult is the outcome of a captured command. Stdout and Stderr are
// kept separate (unlike BashTool, which interleaves them) so a caller parsing
// machine-readable output never has to filter log lines.
type CaptureResult struct {
	Stdout    string
	Stderr    string
	ExitCode  int
	TimedOut  bool
	Aborted   bool
	Truncated bool
}

// RunCaptured runs a shell command string with bounded capture, separate
// stdout/stderr, and the same process-tree containment as BashTool: on
// timeout or cancellation the whole descendant tree is killed (process group
// on Unix, Job Object on Windows), so no orphan can outlive the call.
//
// The returned error is non-nil only when the command could not be started;
// timeouts, cancellation and non-zero exits are reported through the result so
// callers can decide how to react (the hook layer treats them differently).
func RunCaptured(ctx context.Context, command string, opts CaptureOptions) (CaptureResult, error) {
	var res CaptureResult

	runCtx := ctx
	var cancel context.CancelFunc
	if opts.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	shell, shellArgs := shellConfig()
	cmd := exec.CommandContext(runCtx, shell, append(shellArgs, command)...)
	cmd.Dir = opts.Cwd
	cmd.WaitDelay = bashWaitDelay
	if opts.Stdin != nil {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}
	if len(opts.Env) > 0 {
		cmd.Env = append(os.Environ(), opts.Env...)
	}

	stdout := newOutputCapture(bashHeadBytes, bashTailBytes, bashTrimSlack, 0)
	stderr := newOutputCapture(bashHeadBytes, bashTailBytes, bashTrimSlack, 0)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	prepareProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return res, err
	}
	pg, err := attachProcessGroup(cmd)
	if err != nil {
		pg = &processGroup{kill: func() { _ = cmd.Process.Kill() }, release: func() {}}
	}
	cmd.Cancel = func() error { pg.kill(); return nil }

	waitErr := cmd.Wait()
	pg.release()

	// Orphaned descendants held the pipes past WaitDelay: the command itself
	// still completed, so this is not a failure.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		waitErr = nil
	}

	outSnap := stdout.snapshot()
	errSnap := stderr.snapshot()
	res.Stdout = capturedText(outSnap)
	res.Stderr = capturedText(errSnap)
	res.Truncated = outSnap.omitted > 0 || errSnap.omitted > 0
	res.ExitCode = 0

	if exitErr, ok := waitErr.(*exec.ExitError); ok {
		res.ExitCode = exitErr.ExitCode()
	} else if waitErr != nil && res.ExitCode == 0 {
		res.ExitCode = -1
	}
	if runCtx.Err() == context.DeadlineExceeded {
		res.TimedOut = true
	}
	if ctx.Err() != nil {
		res.Aborted = true
	}
	return res, nil
}

// capturedText joins the retained start and end of a stream, with a marker
// when bytes between them were dropped.
func capturedText(s captureSnapshot) string {
	if s.omitted <= 0 {
		return s.head + s.tail
	}
	return strings.TrimRight(s.head, "\n") + "\n[... output truncated ...]\n" + s.tail
}
