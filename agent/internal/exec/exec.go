// Package exec запускает shell-команды с таймаутом, лимитом вывода и
// убийством всей группы процессов.
package exec

import (
	"context"
	"errors"
	"fmt"
	osexec "os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	DefaultTimeoutMS      = 15000
	MinTimeoutMS          = 100
	MaxTimeoutMS          = 60000
	DefaultMaxOutputBytes = 65536
	MaxOutputBytesLimit   = 262144
	MaxCommandRunes       = 4096
	killGrace             = 2 * time.Second
)

var ErrBadRequest = errors.New("bad request")

type Request struct {
	Command        string
	Dir            string
	TimeoutMS      int
	MaxOutputBytes int
}

type Result struct {
	ExitCode   int
	Stdout     string
	Stderr     string
	Truncated  bool
	TimedOut   bool
	Duration   time.Duration
}

// Normalize проверяет команду и подставляет лимиты по умолчанию.
func (r Request) Normalize() (Request, error) {
	if strings.TrimSpace(r.Command) == "" {
		return Request{}, fmt.Errorf("%w: empty command", ErrBadRequest)
	}
	if !utf8.ValidString(r.Command) || utf8.RuneCountInString(r.Command) > MaxCommandRunes {
		return Request{}, fmt.Errorf("%w: command too long", ErrBadRequest)
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = DefaultTimeoutMS
	}
	if r.TimeoutMS < MinTimeoutMS || r.TimeoutMS > MaxTimeoutMS {
		return Request{}, fmt.Errorf("%w: timeout_ms out of range", ErrBadRequest)
	}
	if r.MaxOutputBytes == 0 {
		r.MaxOutputBytes = DefaultMaxOutputBytes
	}
	if r.MaxOutputBytes < 1 || r.MaxOutputBytes > MaxOutputBytesLimit {
		return Request{}, fmt.Errorf("%w: max_output_bytes out of range", ErrBadRequest)
	}
	return r, nil
}

// Run выполняет sh -c <command> в отдельной группе процессов.
func Run(ctx context.Context, r Request) (Result, error) {
	request, err := r.Normalize()
	if err != nil {
		return Result{}, err
	}
	start := time.Now()
	cmd := osexec.Command("sh", "-c", request.Command)
	cmd.Dir = request.Dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Не даём потомку, ушедшему из группы процессов, держать pipes вечно.
	cmd.WaitDelay = killGrace

	budget := &outputBudget{remaining: request.MaxOutputBytes}
	stdout := &limitedBuffer{budget: budget}
	stderr := &limitedBuffer{budget: budget}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start command: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	timer := time.NewTimer(time.Duration(request.TimeoutMS) * time.Millisecond)
	defer timer.Stop()

	result := Result{}
	var waitErr error
	select {
	case waitErr = <-done:
	case <-timer.C:
		result.TimedOut = true
		waitErr = killGroupAndWait(cmd, done)
	case <-ctx.Done():
		waitErr = killGroupAndWait(cmd, done)
	}

	result.Duration = time.Since(start)
	result.Stdout = stdout.String()
	result.Stderr = stderr.String()
	result.Truncated = budget.Truncated()
	if result.TimedOut {
		result.ExitCode = -1
		return result, nil
	}
	if ctx.Err() != nil {
		result.ExitCode = -1
		return result, ctx.Err()
	}
	result.ExitCode = exitCodeFromError(waitErr)
	return result, nil
}

func killGroupAndWait(cmd *osexec.Cmd, done <-chan error) error {
	pid := cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	select {
	case err := <-done:
		return err
	case <-time.After(killGrace):
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		return <-done
	}
}

func exitCodeFromError(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *osexec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return 1
}

// outputBudget общий лимит байт для stdout и stderr.
type outputBudget struct {
	mu        sync.Mutex
	remaining int
	truncated bool
}

func (b *outputBudget) take(n int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 {
		return 0
	}
	if b.remaining <= 0 {
		b.truncated = true
		return 0
	}
	if n > b.remaining {
		b.truncated = true
		n = b.remaining
	}
	b.remaining -= n
	return n
}

func (b *outputBudget) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

type limitedBuffer struct {
	budget *outputBudget
	mu     sync.Mutex
	buf    []byte
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	take := b.budget.take(len(p))
	if take > 0 {
		b.mu.Lock()
		b.buf = append(b.buf, p[:take]...)
		b.mu.Unlock()
	}
	// Возвращаем len(p): иначе os/exec решит, что запись сорвалась.
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
