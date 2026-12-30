// Package power проверяет разрешённые действия питания и выполняет их
// через root-хелпер после отправки ACK.
package power

import (
	"context"
	"errors"
	"fmt"
	osexec "os/exec"
	"time"
)

const (
	DefaultDelay  = 1500 * time.Millisecond
	HelperTimeout = 10 * time.Second
)

var (
	ErrUnsupportedAction = errors.New("unsupported power action")
	ErrActionDenied      = errors.New("power action denied")
	ErrHelperFailed      = errors.New("power helper failed")
)

var KnownActions = []string{"reboot", "shutdown", "sleep"}

// Runner — внешняя граница выполнения действия; в тестах подменяется.
type Runner interface {
	Execute(ctx context.Context, action string) error
}

// CommandRunner вызывает sudo -n <helper> <action> с фиксированным списком
// действий: аргументы клиента в команду не попадают.
type CommandRunner struct {
	Helper  string
	Timeout time.Duration
}

func (r CommandRunner) Execute(ctx context.Context, action string) error {
	if !IsKnownAction(action) {
		return ErrUnsupportedAction
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = HelperTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := osexec.CommandContext(ctx, "sudo", "-n", r.Helper, action)
	if err := cmd.Run(); err != nil {
		// stderr не пробрасываем: он может содержать пути и детали системы.
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: timeout", ErrHelperFailed)
		}
		var exitErr *osexec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("%w: exit %d", ErrHelperFailed, exitErr.ExitCode())
		}
		return ErrHelperFailed
	}
	return nil
}

type Manager struct {
	allowed map[string]bool
	runner  Runner
	Delay   time.Duration
}

func NewManager(allowed []string, runner Runner) *Manager {
	manager := &Manager{
		allowed: make(map[string]bool, len(allowed)),
		runner:  runner,
		Delay:   DefaultDelay,
	}
	for _, action := range allowed {
		if IsKnownAction(action) {
			manager.allowed[action] = true
		}
	}
	return manager
}

func IsKnownAction(action string) bool {
	for _, known := range KnownActions {
		if action == known {
			return true
		}
	}
	return false
}

// Validate возвращает ErrUnsupportedAction для неизвестного действия и
// ErrActionDenied для действия, запрещённого конфигом.
func (m *Manager) Validate(action string) error {
	if !IsKnownAction(action) {
		return ErrUnsupportedAction
	}
	if !m.allowed[action] {
		return ErrActionDenied
	}
	return nil
}

// Actions возвращает разрешённые действия в стабильном порядке протокола.
func (m *Manager) Actions() []string {
	actions := make([]string, 0, len(KnownActions))
	for _, action := range KnownActions {
		if m.allowed[action] {
			actions = append(actions, action)
		}
	}
	return actions
}

// Start запускает выполнение после задержки, чтобы ACK успел уйти клиенту.
func (m *Manager) Start(action string, onError func(error)) {
	delay := m.Delay
	if delay < 0 {
		delay = 0
	}
	go func() {
		if delay > 0 {
			time.Sleep(delay)
		}
		if m.runner == nil {
			if onError != nil {
				onError(ErrHelperFailed)
			}
			return
		}
		if err := m.runner.Execute(context.Background(), action); err != nil && onError != nil {
			onError(err)
		}
	}()
}
