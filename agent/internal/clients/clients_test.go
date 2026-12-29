package clients_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"senator-connect/agent/internal/clients"
)

func pub(t *testing.T, n int) string {
	t.Helper()
	return fmt.Sprintf("%064x", n+1)
}

func TestAddReloadAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "clients.json")
	store, err := clients.Open(path)
	if err != nil {
		t.Fatalf("Open empty: %v", err)
	}
	if len(store.List()) != 0 {
		t.Fatal("expected empty store")
	}
	client := clients.Client{Pub: pub(t, 1), Name: "Phone", AddedAt: 1767000000}
	if err := store.Add(client); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := store.Add(client); !errors.Is(err, clients.ErrExists) {
		t.Fatalf("duplicate Add: got %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("clients.json perm = %o, want 0600", info.Mode().Perm())
	}
	// «Перезапуск»: новый экземпляр читает файл.
	reopened, err := clients.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, ok := reopened.Has(client.Pub)
	if !ok || got.Name != client.Name || got.AddedAt != client.AddedAt {
		t.Fatalf("reopened has %+v %v", got, ok)
	}
}

func TestBackupFallbackOnCorruptMain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clients.json")
	store, err := clients.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	first := clients.Client{Pub: pub(t, 1), Name: "First", AddedAt: 1767000000}
	second := clients.Client{Pub: pub(t, 2), Name: "Second", AddedAt: 1767000001}
	if err := store.Add(first); err != nil {
		t.Fatalf("Add first: %v", err)
	}
	if err := store.Add(second); err != nil {
		t.Fatalf("Add second: %v", err)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	// Без .bak после первого Add бэкапа нет; теперь .bak содержит first.
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatalf("corrupt main: %v", err)
	}
	recovered, err := clients.Open(path)
	if err != nil {
		t.Fatalf("Open recovered: %v", err)
	}
	if _, ok := recovered.Has(first.Pub); !ok {
		t.Fatal("first client lost after recovery")
	}
	if _, ok := recovered.Has(second.Pub); ok {
		t.Fatal("second client should not be in backup")
	}
	// Основной файл восстановлен.
	fixed, err := clients.Open(path)
	if err != nil {
		t.Fatalf("Open fixed: %v", err)
	}
	if _, ok := fixed.Has(first.Pub); !ok {
		t.Fatal("main file not rewritten")
	}
}

func TestCorruptBothReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clients.json")
	if err := os.WriteFile(path, []byte("garbage"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := clients.Open(path); err == nil {
		t.Fatal("expected error for corrupt store")
	}
}

func TestRejectsInvalidClient(t *testing.T) {
	store, err := clients.Open(filepath.Join(t.TempDir(), "clients.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	cases := []clients.Client{
		{Pub: "short", Name: "Phone", AddedAt: 1},
		{Pub: pub(t, 1), Name: "  ", AddedAt: 1},
		{Pub: pub(t, 1), Name: "Phone", AddedAt: 0},
	}
	for _, c := range cases {
		if err := store.Add(c); err == nil {
			t.Fatalf("invalid client accepted: %+v", c)
		}
	}
	if len(store.List()) != 0 {
		t.Fatal("invalid clients were stored")
	}
}

func TestConcurrentAdds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clients.json")
	store, err := clients.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	const total = 24
	var wg sync.WaitGroup
	errs := make(chan error, total)
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			errs <- store.Add(clients.Client{Pub: pub(t, n), Name: fmt.Sprintf("Phone %d", n), AddedAt: int64(1767000000 + n)})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Add: %v", err)
		}
	}
	reopened, err := clients.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if len(reopened.List()) != total {
		t.Fatalf("got %d clients, want %d", len(reopened.List()), total)
	}
}
