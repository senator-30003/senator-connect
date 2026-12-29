package ident_test

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"senator-connect/agent/internal/ident"
)

func TestCreateAndReload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	first, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if len(first.Private) != 64 || len(first.Public) != 32 {
		t.Fatalf("unexpected key sizes: %d %d", len(first.Private), len(first.Public))
	}
	keyInfo, err := os.Stat(filepath.Join(dir, "agent.key"))
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	if keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("agent.key perm = %o, want 0600", keyInfo.Mode().Perm())
	}
	keyBytes, _ := os.ReadFile(filepath.Join(dir, "agent.key"))
	if len(keyBytes) != 32 {
		t.Fatalf("agent.key must hold 32-byte seed, got %d", len(keyBytes))
	}
	if first.CertSHA256 != hex.EncodeToString(sha256Sum(first.CertDER)) {
		t.Fatal("cert sha mismatch")
	}

	second, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("second LoadOrCreate: %v", err)
	}
	if second.PublicKeyHex() != first.PublicKeyHex() || second.CertSHA256 != first.CertSHA256 {
		t.Fatal("repeated LoadOrCreate changed identity")
	}
	loaded, err := ident.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.PublicKeyHex() != first.PublicKeyHex() || loaded.CertSHA256 != first.CertSHA256 {
		t.Fatal("Load returned different identity")
	}
}

func TestCertificateProperties(t *testing.T) {
	dir := t.TempDir()
	id, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	cert := id.Cert
	if err := cert.CheckSignatureFrom(cert); err != nil {
		t.Fatalf("certificate is not validly self-signed: %v", err)
	}
	if !cert.IsCA {
		// Self-signed leaf without IsCA is допустим для pinning; фиксируем факт.
		t.Log("certificate is a self-signed leaf (pinning expected)")
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatalf("hostname: %v", err)
	}
	foundHost := false
	for _, name := range cert.DNSNames {
		if name == hostname {
			foundHost = true
		}
	}
	if !foundHost {
		t.Fatalf("SAN DNSNames %v missing hostname %q", cert.DNSNames, hostname)
	}
	foundLoopback := false
	for _, ip := range cert.IPAddresses {
		if ip.Equal(net.ParseIP("127.0.0.1")) {
			foundLoopback = true
		}
	}
	if !foundLoopback {
		t.Fatalf("SAN IPAddresses %v missing 127.0.0.1", cert.IPAddresses)
	}
	lifetime := cert.NotAfter.Sub(cert.NotBefore)
	if lifetime < 9*365*24*time.Hour || lifetime > 10*365*24*time.Hour+2*time.Hour {
		t.Fatalf("unexpected certificate lifetime: %v", lifetime)
	}
	tlsCert := id.TLSCertificate()
	if len(tlsCert.Certificate) != 1 || tlsCert.PrivateKey == nil {
		t.Fatal("bad TLS certificate")
	}
}

func TestCertRegeneratedOnMismatch(t *testing.T) {
	dir := t.TempDir()
	id, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	// Подменяем ключ: старый сертификат больше не подходит и должен пересоздаться.
	newSeed := make([]byte, 32)
	for i := range newSeed {
		newSeed[i] = byte(i + 1)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent.key"), newSeed, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	reloaded, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate with new key: %v", err)
	}
	if reloaded.PublicKeyHex() == id.PublicKeyHex() {
		t.Fatal("key was not replaced")
	}
	if err := reloaded.Cert.CheckSignatureFrom(reloaded.Cert); err != nil {
		t.Fatalf("regenerated cert invalid: %v", err)
	}
	if _, err := x509.ParseCertificate(reloaded.CertDER); err != nil {
		t.Fatalf("parse regenerated cert: %v", err)
	}
}

func TestLoadRequiresInit(t *testing.T) {
	if _, err := ident.Load(t.TempDir()); err == nil {
		t.Fatal("expected error for missing identity")
	}
}

func sha256Sum(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}
