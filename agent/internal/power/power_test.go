package power_test

import (
	"context"
	"errors"
	"os"
	osexec "os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"senator-connect/agent/internal/power"
)

type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	err   error
	at    time.Time
}

func (f *fakeRunner) Execute(_ context.Context, action string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, action)
	f.at = time.Now()
	return f.err
}

func (f *fakeRunner) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func TestValidateAndActions(t *testing.T) {
	m := power.NewManager([]string{"shutdown", "sleep", "bogus"}, &fakeRunner{})
	if err := m.Validate("reboot"); !errors.Is(err, power.ErrActionDenied) {
		t.Fatalf("reboot: got %v, want denied", err)
	}
	if err := m.Validate("explode"); !errors.Is(err, power.ErrUnsupportedAction) {
		t.Fatalf("explode: got %v, want unsupported", err)
	}
	if err := m.Validate("sleep"); err != nil {
		t.Fatalf("sleep: %v", err)
	}
	actions := m.Actions()
	if len(actions) != 2 || actions[0] != "shutdown" || actions[1] != "sleep" {
		t.Fatalf("actions = %v", actions)
	}
}

func TestStartRunsAfterDelayAndReportsError(t *testing.T) {
	runner := &fakeRunner{err: errors.New("boom")}
	m := power.NewManager([]string{"sleep"}, runner)
	m.Delay = 40 * time.Millisecond
	started := time.Now()
	errCh := make(chan error, 1)
	m.Start("sleep", func(err error) { errCh <- err })
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected error callback")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("execution did not happen")
	}
	runner.mu.Lock()
	at := runner.at
	calls := append([]string(nil), runner.calls...)
	runner.mu.Unlock()
	if len(calls) != 1 || calls[0] != "sleep" {
		t.Fatalf("calls = %v", calls)
	}
	if at.Sub(started) < 30*time.Millisecond {
		t.Fatalf("executed too early: %v", at.Sub(started))
	}
}

func TestStartSuccessDoesNotCallError(t *testing.T) {
	runner := &fakeRunner{}
	m := power.NewManager([]string{"sleep"}, runner)
	m.Delay = time.Millisecond
	called := make(chan struct{}, 1)
	m.Start("sleep", func(error) { called <- struct{}{} })
	deadline := time.After(2 * time.Second)
	for len(runner.Calls()) == 0 {
		select {
		case <-deadline:
			t.Fatal("runner not called")
		case <-time.After(5 * time.Millisecond):
		}
	}
	select {
	case <-called:
		t.Fatal("error callback called on success")
	case <-time.After(30 * time.Millisecond):
	}
}

func scriptPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "deploy", "senator-connect-power")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("helper script missing: %v", err)
	}
	return path
}

func TestDeployHelperRejectsBadArguments(t *testing.T) {
	path := scriptPath(t)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat helper: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("helper is not executable: %v", info.Mode())
	}
	syntax := osexec.Command("/bin/sh", "-n", path)
	if out, err := syntax.CombinedOutput(); err != nil {
		t.Fatalf("sh -n failed: %v\n%s", err, out)
	}
	cases := [][]string{
		{},
		{"reboot", "extra"},
		{"explode"},
		{""},
	}
	for _, args := range cases {
		cmd := osexec.Command(path, args...)
		out, err := cmd.CombinedOutput()
		var exitErr *osexec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("args %v: expected exit 2, got err=%v out=%s", args, err, out)
		}
		if exitErr.ExitCode() != 2 {
			t.Fatalf("args %v: exit %d, want 2", args, exitErr.ExitCode())
		}
	}
}
