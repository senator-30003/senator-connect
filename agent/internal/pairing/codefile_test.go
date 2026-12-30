package pairing_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"senator-connect/agent/internal/pairing"
)

func waitFor(t *testing.T, timeout time.Duration, cond func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(message)
}

func TestCodeFileRoundTripStoresOnlyHash(t *testing.T) {
	code, err := pairing.GenerateCode()
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	expires := time.Unix(1767000300, 0)
	path := filepath.Join(t.TempDir(), "state", pairing.CodeFileName)
	if err := pairing.WriteCodeFile(path, code, expires); err != nil {
		t.Fatalf("WriteCodeFile: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read code file: %v", err)
	}
	if strings.Contains(string(raw), code) {
		t.Fatal("plaintext pairing code leaked to disk")
	}
	file, err := pairing.ReadCodeFile(path)
	if err != nil {
		t.Fatalf("ReadCodeFile: %v", err)
	}
	if file.Hash != pairing.HashHex(code) || file.ExpiresAt != expires.Unix() {
		t.Fatalf("code file = %+v", file)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat code file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("code file perm = %o, want 0600", info.Mode().Perm())
	}
	if err := pairing.RemoveCodeFile(path); err != nil {
		t.Fatalf("RemoveCodeFile: %v", err)
	}
	if err := pairing.RemoveCodeFile(path); err != nil {
		t.Fatalf("RemoveCodeFile missing: %v", err)
	}
}

func TestReadCodeFileRejectsBadContent(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"bad json":     "{",
		"short hash":   `{"hash":"abc","expires_at":1}`,
		"uppercase":    `{"hash":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","expires_at":1}`,
		"zero expires": `{"hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","expires_at":0}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name+".json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			if _, err := pairing.ReadCodeFile(path); err == nil {
				t.Fatalf("bad code file accepted: %s", content)
			}
		})
	}
}

func TestActivateAndReleaseClaim(t *testing.T) {
	now := time.Unix(1767000000, 0)
	m := pairing.NewManagerWithClock(5*time.Minute, func() time.Time { return now })
	code, _ := pairing.GenerateCode()
	hash := pairing.HashHex(code)
	if err := m.Activate("not-a-hash", now.Add(time.Minute)); !errors.Is(err, pairing.ErrInvalidCode) {
		t.Fatalf("bad hash error = %v", err)
	}
	if err := m.Activate(hash, now); !errors.Is(err, pairing.ErrExpired) {
		t.Fatalf("expired activate error = %v", err)
	}
	if err := m.Activate(hash, now.Add(time.Minute)); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if m.State() != pairing.StateActive {
		t.Fatalf("state = %v, want active", m.State())
	}
	if err := m.Check(strings.ToLower(code)); err != nil {
		t.Fatalf("Check: %v", err)
	}
	m.ReleaseClaim()
	if err := m.Check(code); err != nil {
		t.Fatalf("Check after ReleaseClaim: %v", err)
	}
}

func TestWatchCodeFileActivatesAndRemovesAfterPair(t *testing.T) {
	now := time.Unix(1767000000, 0)
	m := pairing.NewManagerWithClock(5*time.Minute, func() time.Time { return now })
	path := filepath.Join(t.TempDir(), pairing.CodeFileName)
	code, _ := pairing.GenerateCode()
	if err := pairing.WriteCodeFile(path, code, now.Add(5*time.Minute)); err != nil {
		t.Fatalf("WriteCodeFile: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go pairing.WatchCodeFile(ctx, m, path, 10*time.Millisecond, nil)

	waitFor(t, 2*time.Second, func() bool { return m.State() == pairing.StateActive }, "code not activated")
	if err := m.Check(code); err != nil {
		t.Fatalf("Check: %v", err)
	}
	m.Complete("Test Phone")
	waitFor(t, 2*time.Second, func() bool {
		_, err := os.Stat(path)
		return errors.Is(err, os.ErrNotExist)
	}, "code file not removed after pairing")
}

func TestWatchCodeFileRemovesExpiredAndInvalidated(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1767000000, 0)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}
	m := pairing.NewManagerWithClock(5*time.Minute, clock)
	dir := t.TempDir()
	path := filepath.Join(dir, pairing.CodeFileName)
	code, _ := pairing.GenerateCode()
	if err := pairing.WriteCodeFile(path, code, now.Add(time.Minute)); err != nil {
		t.Fatalf("WriteCodeFile: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go pairing.WatchCodeFile(ctx, m, path, 10*time.Millisecond, nil)
	waitFor(t, 2*time.Second, func() bool { return m.State() == pairing.StateActive }, "code not activated")

	advance(2 * time.Minute)
	waitFor(t, 2*time.Second, func() bool {
		_, err := os.Stat(path)
		return errors.Is(err, os.ErrNotExist)
	}, "expired code file not removed")

	// Отмена: файл удалили, пока код был активен.
	code2, _ := pairing.GenerateCode()
	mu.Lock()
	expires2 := now.Add(5 * time.Minute)
	mu.Unlock()
	if err := pairing.WriteCodeFile(path, code2, expires2); err != nil {
		t.Fatalf("WriteCodeFile 2: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool { return m.Check(code2) == nil }, "second code not activated")
	m.ReleaseClaim()
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove file: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool { return m.State() == pairing.StateIdle }, "cancelled code not invalidated")
}
