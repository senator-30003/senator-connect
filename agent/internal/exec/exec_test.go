package exec_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"senator-connect/agent/internal/exec"
)

func TestNormalizeLimits(t *testing.T) {
	req, err := exec.Request{Command: "true"}.Normalize()
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if req.TimeoutMS != exec.DefaultTimeoutMS || req.MaxOutputBytes != exec.DefaultMaxOutputBytes {
		t.Fatalf("defaults: %+v", req)
	}
	valid := exec.Request{Command: "true", TimeoutMS: 100, MaxOutputBytes: 1}
	if _, err := valid.Normalize(); err != nil {
		t.Fatalf("min boundaries rejected: %v", err)
	}
	valid = exec.Request{Command: strings.Repeat("a", 4096), TimeoutMS: 60000, MaxOutputBytes: exec.MaxOutputBytesLimit}
	if _, err := valid.Normalize(); err != nil {
		t.Fatalf("max boundaries rejected: %v", err)
	}
	bad := []exec.Request{
		{Command: ""},
		{Command: "   "},
		{Command: strings.Repeat("a", 4097)},
		{Command: "true", TimeoutMS: 99},
		{Command: "true", TimeoutMS: 60001},
		{Command: "true", TimeoutMS: -1},
		{Command: "true", MaxOutputBytes: -1},
		{Command: "true", MaxOutputBytes: exec.MaxOutputBytesLimit + 1},
	}
	for _, r := range bad {
		if _, err := r.Normalize(); !errors.Is(err, exec.ErrBadRequest) {
			t.Fatalf("expected ErrBadRequest for %+v, got %v", r, err)
		}
	}
}

func TestEchoExitZero(t *testing.T) {
	result, err := exec.Run(context.Background(), exec.Request{Command: "echo hello"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 || result.Stdout != "hello\n" || result.Stderr != "" ||
		result.Truncated || result.TimedOut || result.Duration <= 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestExitCodeAndStderr(t *testing.T) {
	result, err := exec.Run(context.Background(), exec.Request{Command: "exit 7"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 7 {
		t.Fatalf("exit code = %d, want 7", result.ExitCode)
	}
	result, err = exec.Run(context.Background(), exec.Request{Command: "echo oops >&2; exit 3"})
	if err != nil {
		t.Fatalf("Run stderr: %v", err)
	}
	if result.ExitCode != 3 || result.Stderr != "oops\n" || result.Stdout != "" {
		t.Fatalf("stderr result = %+v", result)
	}
}

func TestOutputTruncationBoundaryAndSharedLimit(t *testing.T) {
	exact, err := exec.Run(context.Background(), exec.Request{Command: "printf 12345", MaxOutputBytes: 5})
	if err != nil {
		t.Fatalf("Run exact: %v", err)
	}
	if exact.Stdout != "12345" || exact.Truncated {
		t.Fatalf("exact boundary: %+v", exact)
	}
	cut, err := exec.Run(context.Background(), exec.Request{Command: "printf 1234567890", MaxOutputBytes: 5})
	if err != nil {
		t.Fatalf("Run cut: %v", err)
	}
	if cut.Stdout != "12345" || !cut.Truncated {
		t.Fatalf("cut: %+v", cut)
	}
	shared, err := exec.Run(context.Background(), exec.Request{
		Command:        "echo abc; echo defgh >&2",
		MaxOutputBytes: 4,
	})
	if err != nil {
		t.Fatalf("Run shared: %v", err)
	}
	if len(shared.Stdout)+len(shared.Stderr) != 4 || !shared.Truncated {
		t.Fatalf("shared limit: %+v", shared)
	}
}

func TestTimeoutKillsProcessGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	command := "sleep 30 & echo $! > child.pid; wait"
	start := time.Now()
	result, err := exec.Run(context.Background(), exec.Request{
		Command:   command,
		Dir:       dir,
		TimeoutMS: 200,
	})
	if err != nil {
		t.Fatalf("Run timeout: %v", err)
	}
	if !result.TimedOut || result.ExitCode != -1 {
		t.Fatalf("timeout result = %+v", result)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("pid file: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		t.Fatalf("bad child pid %q: %v", raw, err)
	}
	if !processGone(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("child process %d survived timeout", pid)
	}
}

func processGone(pid int) bool {
	for i := 0; i < 100; i++ {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func TestStartFailureReported(t *testing.T) {
	if _, err := exec.Run(context.Background(), exec.Request{Command: "true", Dir: "/nonexistent-dir-xyz"}); err == nil {
		t.Fatal("expected start error for missing working directory")
	}
}
