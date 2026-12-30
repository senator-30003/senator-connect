package fsutil_test

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"senator-connect/agent/internal/fsutil"
)

func TestWriteFileAtomicCreatesAndReplaces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "state", "data.json")
	if err := fsutil.WriteFileAtomic(path, []byte("first"), 0o600); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	assertFile(t, path, []byte("first"), 0o600, 0o700)
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "data.json" {
		t.Fatalf("unexpected files left in state dir: %v", entries)
	}

	if err := fsutil.WriteFileAtomic(path, []byte("second-longer"), 0o640); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	assertFile(t, path, []byte("second-longer"), 0o640, 0o700)
}

func TestWriteFileAtomicConcurrentReadersSeeCompleteContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.bin")
	first := bytes.Repeat([]byte{'A'}, 4096)
	second := bytes.Repeat([]byte{'B'}, 4096)
	if err := fsutil.WriteFileAtomic(path, first, 0o600); err != nil {
		t.Fatalf("seed write: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				data, err := os.ReadFile(path)
				if err != nil {
					errCh <- err
					return
				}
				if !bytes.Equal(data, first) && !bytes.Equal(data, second) {
					errCh <- errPartialRead
					return
				}
			}
		}()
	}
	for i := 0; i < 50; i++ {
		data := first
		if i%2 == 1 {
			data = second
		}
		if err := fsutil.WriteFileAtomic(path, data, 0o600); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("reader saw broken state: %v", err)
	}
}

func TestWriteFileIfAbsentDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	existed, err := fsutil.WriteFileIfAbsent(path, []byte("one"), 0o600)
	if err != nil || existed {
		t.Fatalf("first write: existed=%v err=%v", existed, err)
	}
	existed, err = fsutil.WriteFileIfAbsent(path, []byte("two"), 0o600)
	if err != nil || !existed {
		t.Fatalf("second write: existed=%v err=%v", existed, err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "one" {
		t.Fatalf("content = %q err=%v", data, err)
	}
}

var errPartialRead = os.ErrInvalid

func assertFile(t *testing.T, path string, want []byte, wantPerm, wantDirPerm os.FileMode) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !bytes.Equal(data, want) {
		t.Fatalf("content = %q, want %q", data, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat file: %v", err)
	}
	if info.Mode().Perm() != wantPerm {
		t.Fatalf("file perm = %o, want %o", info.Mode().Perm(), wantPerm)
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if dirInfo.Mode().Perm() != wantDirPerm {
		t.Fatalf("dir perm = %o, want %o", dirInfo.Mode().Perm(), wantDirPerm)
	}
}
