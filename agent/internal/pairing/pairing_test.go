package pairing_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"senator-connect/agent/internal/pairing"
)

func TestGenerateCodeFormat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		code, err := pairing.GenerateCode()
		if err != nil {
			t.Fatalf("GenerateCode: %v", err)
		}
		if len(code) != pairing.CodeLength {
			t.Fatalf("code length: %q", code)
		}
		for _, ch := range code {
			if !strings.ContainsRune(pairing.Alphabet, ch) {
				t.Fatalf("code %q has char outside alphabet", code)
			}
		}
		if seen[code] {
			t.Fatalf("duplicate code %q", code)
		}
		seen[code] = true
	}
}

func TestValidCodeOnce(t *testing.T) {
	now := time.Unix(1767000000, 0)
	m := pairing.NewManagerWithClock(5*time.Minute, func() time.Time { return now })
	code, err := m.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := m.Check(strings.ToLower(code)); err != nil {
		t.Fatalf("valid code rejected: %v", err)
	}
	// Пока привязка не завершена, второй pair_begin тем же кодом отклоняется.
	if err := m.Check(code); !errors.Is(err, pairing.ErrAlreadyClaimed) {
		t.Fatalf("second claim error = %v", err)
	}
	m.Complete("Test Phone")
	if m.State() != pairing.StatePaired || m.PairedName() != "Test Phone" {
		t.Fatalf("unexpected state: %v %q", m.State(), m.PairedName())
	}
	if err := m.Check(code); !errors.Is(err, pairing.ErrNoCode) {
		t.Fatalf("code reusable after success: %v", err)
	}
}

func TestWrongCodeAndAttemptLimit(t *testing.T) {
	m := pairing.NewManagerWithClock(5*time.Minute, time.Now)
	code, err := m.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	wrong := "000000000000"
	if code == wrong {
		wrong = "111111111111"
	}
	for i := 1; i < pairing.MaxAttempts; i++ {
		if err := m.Check(wrong); !errors.Is(err, pairing.ErrInvalidCode) {
			t.Fatalf("attempt %d: got %v, want ErrInvalidCode", i, err)
		}
	}
	if err := m.Check(wrong); !errors.Is(err, pairing.ErrTooManyAttempts) {
		t.Fatalf("5th attempt: got %v, want ErrTooManyAttempts", err)
	}
	if err := m.Check(wrong); !errors.Is(err, pairing.ErrTooManyAttempts) {
		t.Fatalf("6th attempt: got %v, want ErrTooManyAttempts", err)
	}
	// Даже верный код после исчерпания попыток не работает.
	if err := m.Check(code); !errors.Is(err, pairing.ErrTooManyAttempts) {
		t.Fatalf("valid code after exhaustion: %v", err)
	}
	if m.State() != pairing.StateExhausted {
		t.Fatalf("state = %v", m.State())
	}
}

func TestTTL(t *testing.T) {
	now := time.Unix(1767000000, 0)
	m := pairing.NewManagerWithClock(5*time.Minute, func() time.Time { return now })
	code, err := m.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	now = now.Add(5*time.Minute + time.Second)
	if err := m.Check(code); !errors.Is(err, pairing.ErrExpired) {
		t.Fatalf("expired code: got %v", err)
	}
	if m.State() != pairing.StateExpired {
		t.Fatalf("state = %v", m.State())
	}
	if err := m.Check(code); !errors.Is(err, pairing.ErrExpired) {
		t.Fatalf("expired code second check: %v", err)
	}
}

func TestInvalidateAndNoCode(t *testing.T) {
	m := pairing.NewManagerWithClock(time.Minute, time.Now)
	if err := m.Check("7K3M9Q2X4B8D"); !errors.Is(err, pairing.ErrNoCode) {
		t.Fatalf("no code: got %v", err)
	}
	code, err := m.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if err := m.Check(code); err != nil {
		t.Fatalf("Check: %v", err)
	}
	m.Invalidate()
	if err := m.Check(code); !errors.Is(err, pairing.ErrNoCode) {
		t.Fatalf("invalidated code: got %v", err)
	}
}

func TestNewCodeReplacesOld(t *testing.T) {
	m := pairing.NewManagerWithClock(time.Minute, time.Now)
	oldCode, _ := m.Generate()
	newCode, _ := m.Generate()
	if err := m.Check(oldCode); errors.Is(err, nil) {
		t.Fatal("old code accepted")
	}
	if err := m.Check(newCode); err != nil {
		t.Fatalf("new code rejected: %v", err)
	}
}
