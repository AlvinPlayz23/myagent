package tools

import (
	"bytes"
	"context"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestOutputCaptureKeepsHeadAndTailAndCountsDrops(t *testing.T) {
	b := newOutputCapture(512, 512, 256, 1<<20)
	b.attachFile(nil)
	const chunks = 100
	for i := 0; i < chunks; i++ {
		if _, err := b.Write(bytes.Repeat([]byte{byte('a' + i%26)}, 100)); err != nil {
			t.Fatal(err)
		}
	}
	snap := b.snapshot()
	if snap.omitted <= 0 {
		t.Fatalf("omitted = %d, want middle bytes to be dropped", snap.omitted)
	}
	if len(snap.tail) > 512+256 {
		t.Errorf("retained tail %d bytes, want at most tailMax+slack", len(snap.tail))
	}
	if want := string(bytes.Repeat([]byte{byte('a' + 0)}, 100)); snap.head[:len(want)] != want {
		t.Errorf("head does not start with the first write")
	}
	wantSuffix := string(bytes.Repeat([]byte{byte('a' + (chunks-1)%26)}, 100))
	if !strings.HasSuffix(snap.tail, wantSuffix) {
		t.Errorf("tail does not retain the most recent write")
	}
	if snap.totalBytes != chunks*100 {
		t.Errorf("totalBytes = %d, want %d", snap.totalBytes, chunks*100)
	}
	if snap.newlines != 0 {
		t.Errorf("newlines = %d, want 0", snap.newlines)
	}
}

func TestCollapseCarriageReturns(t *testing.T) {
	in := "downloading 1%\rdownloading 50%\rdownloading 100%\ndone\r\nnext"
	want := "downloading 100%\ndone\nnext"
	if got := collapseCarriageReturns(in); got != want {
		t.Errorf("collapseCarriageReturns(%q) = %q, want %q", in, got, want)
	}
}

func TestTruncateMiddleKeepsStartAndEnd(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		b.WriteString("line ")
		b.WriteString(strings.Repeat("x", 20))
		b.WriteByte('\n')
	}
	tr := TruncateMiddle(b.String(), 2000, 50*1024)
	if !tr.Truncated {
		t.Fatalf("Truncated = false, want true")
	}
	if !strings.HasPrefix(tr.Head, "line x") {
		t.Errorf("Head does not keep the start of the output")
	}
	if !strings.Contains(tr.Tail, "line x") {
		t.Errorf("Tail does not keep the end of the output")
	}
	if tr.OmittedBytes <= 0 {
		t.Errorf("OmittedBytes = %d, want > 0", tr.OmittedBytes)
	}
	if tr.TotalLines != 5000 {
		t.Errorf("TotalLines = %d, want 5000", tr.TotalLines)
	}
}

// TestBashTimeoutReturnsDespiteOrphanedChild reproduces the hang: the command
// exits leaving a background child holding the output pipes. Before the fix,
// Wait blocked until the child exited (~20s) even though the timeout fired at
// 2s; now the tree is killed and WaitDelay caps any residual pipe wait.
func TestBashTimeoutReturnsDespiteOrphanedChild(t *testing.T) {
	if testing.Short() {
		t.Skip("timing-dependent test")
	}
	shell, _ := shellConfig()
	base := strings.ToLower(filepath.Base(shell))
	orphanCmd := "sleep 20 & echo spawned"
	if runtime.GOOS == "windows" && !strings.HasPrefix(base, "bash") {
		orphanCmd = `start /b cmd /c "timeout /t 20 /nobreak"`
	}

	tool := &BashTool{Cwd: t.TempDir()}
	start := time.Now()
	_, err := tool.Execute(context.Background(), "call-1", map[string]any{
		"command": orphanCmd,
		"timeout": float64(2),
	})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want a timeout error", err)
	}
	if elapsed > 15*time.Second {
		t.Fatalf("Execute took %s: orphaned descendant kept the pipes open", elapsed)
	}
}

func TestBashEchoSucceeds(t *testing.T) {
	tool := &BashTool{Cwd: t.TempDir()}
	res, err := tool.Execute(context.Background(), "call-1", map[string]any{
		"command": "echo hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	if text := res.Content[0].Text; !strings.Contains(text, "hello") {
		t.Errorf("text = %q, want it to contain hello", text)
	}
}

func TestBashRejectsInvalidTimeout(t *testing.T) {
	tool := &BashTool{Cwd: t.TempDir()}
	for _, tv := range []any{float64(-1), float64(0), math.Inf(1), "soon", 1e9} {
		if _, err := tool.Execute(context.Background(), "call-1", map[string]any{
			"command": "echo hi", "timeout": tv,
		}); err == nil || !strings.Contains(err.Error(), "timeout") {
			t.Errorf("timeout %v: err = %v, want invalid-timeout error", tv, err)
		}
	}
}
