package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"senator-connect/agent/internal/clients"
	"senator-connect/agent/internal/pairing"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func setTestDirs(t *testing.T) (configDir, stateDir string) {
	t.Helper()
	root := t.TempDir()
	configDir = filepath.Join(root, "config")
	stateDir = filepath.Join(root, "state")
	t.Setenv("XDG_CONFIG_HOME", configDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("HOME", root)
	return filepath.Join(configDir, "senator-connect"), filepath.Join(stateDir, "senator-connect")
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(message)
}

func TestVersionUsageAndUnknownCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 {
		t.Fatalf("version exit = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "senator-agent 0.1.0") {
		t.Fatalf("version output = %q", out.String())
	}
	out.Reset()
	if code := run([]string{"help"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "init") {
		t.Fatalf("help exit=%d out=%q", code, out.String())
	}
	errOut.Reset()
	if code := run([]string{"bogus"}, &out, &errOut); code != 2 {
		t.Fatalf("unknown command exit = %d, want 2", code)
	}
	if code := run(nil, &out, &errOut); code != 2 {
		t.Fatalf("no args exit = %d, want 2", code)
	}
}

func TestInitIsIdempotent(t *testing.T) {
	configDir, stateDir := setTestDirs(t)
	var out, errOut bytes.Buffer
	if code := run([]string{"init"}, &out, &errOut); code != 0 {
		t.Fatalf("init exit=%d stderr=%s", code, errOut.String())
	}
	configPath := filepath.Join(configDir, "config.json")
	original, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	info, err := os.Stat(configPath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config perm = %v err=%v", info.Mode().Perm(), err)
	}
	for _, name := range []string{"agent.key", "tls.key", "agent.crt"} {
		info, err := os.Stat(filepath.Join(stateDir, name))
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s perm = %o, want 0600", name, info.Mode().Perm())
		}
	}
	tlsKeyBefore, err := os.ReadFile(filepath.Join(stateDir, "tls.key"))
	if err != nil {
		t.Fatalf("read tls.key: %v", err)
	}
	certBefore, err := os.ReadFile(filepath.Join(stateDir, "agent.crt"))
	if err != nil {
		t.Fatalf("read agent.crt: %v", err)
	}
	out.Reset()
	if code := run([]string{"init"}, &out, &errOut); code != 0 {
		t.Fatalf("second init exit=%d stderr=%s", code, errOut.String())
	}
	again, err := os.ReadFile(configPath)
	if err != nil || !bytes.Equal(original, again) {
		t.Fatal("init overwrote existing config")
	}
	againTLSKey, err := os.ReadFile(filepath.Join(stateDir, "tls.key"))
	if err != nil || !bytes.Equal(tlsKeyBefore, againTLSKey) {
		t.Fatal("second init changed tls.key")
	}
	againCert, err := os.ReadFile(filepath.Join(stateDir, "agent.crt"))
	if err != nil || !bytes.Equal(certBefore, againCert) {
		t.Fatal("second init changed agent.crt")
	}
	if !strings.Contains(out.String(), "уже существует") {
		t.Fatalf("second init output = %q", out.String())
	}
}

func TestPairWaitsForClientAndRemovesCodeFile(t *testing.T) {
	_, stateDir := setTestDirs(t)
	var initOut, initErr bytes.Buffer
	if code := run([]string{"init"}, &initOut, &initErr); code != 0 {
		t.Fatalf("init exit=%d stderr=%s", code, initErr.String())
	}
	out := &syncBuffer{}
	errOut := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- cmdPair(ctx, nil, out, errOut) }()

	codePath := filepath.Join(stateDir, pairing.CodeFileName)
	waitUntil(t, 2*time.Second, func() bool {
		return strings.Contains(out.String(), "Код привязки")
	}, "pair did not print code")
	line := strings.SplitN(out.String(), "\n", 2)[0]
	idx := strings.LastIndex(line, ": ")
	if idx < 0 {
		t.Fatalf("unexpected pair output line %q", line)
	}
	code := strings.TrimSpace(line[idx+2:])
	if len(code) != pairing.CodeLength {
		t.Fatalf("printed code %q has length %d", code, len(code))
	}
	raw, err := os.ReadFile(codePath)
	if err != nil {
		t.Fatalf("code file missing: %v", err)
	}
	if strings.Contains(string(raw), code) {
		t.Fatal("plaintext code written to disk")
	}
	file, err := pairing.ReadCodeFile(codePath)
	if err != nil || file.Hash != pairing.HashHex(code) {
		t.Fatalf("code file hash mismatch: %+v err=%v", file, err)
	}

	store, err := clients.Open(filepath.Join(stateDir, "clients.json"))
	if err != nil {
		t.Fatalf("open clients: %v", err)
	}
	if err := store.Add(clients.Client{
		Pub: strings.Repeat("ab", 32), Name: "Pixel", AddedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("add client: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("pair returned error: %v stderr=%s", err, errOut.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pair did not detect paired client")
	}
	if !strings.Contains(out.String(), "Pixel") {
		t.Fatalf("pair output missing client name: %q", out.String())
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("code file not removed: %v", err)
	}
}

func TestPairCancelRemovesOwnCodeFile(t *testing.T) {
	_, stateDir := setTestDirs(t)
	var initOut, initErr bytes.Buffer
	if code := run([]string{"init"}, &initOut, &initErr); code != 0 {
		t.Fatalf("init exit=%d stderr=%s", code, initErr.String())
	}
	out := &syncBuffer{}
	errOut := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- cmdPair(ctx, nil, out, errOut) }()
	codePath := filepath.Join(stateDir, pairing.CodeFileName)
	waitUntil(t, 2*time.Second, func() bool {
		_, err := os.Stat(codePath)
		return err == nil
	}, "pair did not write code file")
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pair cancel error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pair did not stop on cancel")
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancel did not remove code file: %v", err)
	}
}

func TestRunRequiresConfig(t *testing.T) {
	setTestDirs(t)
	var out, errOut bytes.Buffer
	err := cmdRun(context.Background(), nil, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), "загрузка конфига") {
		t.Fatalf("cmdRun error = %v", err)
	}
}
