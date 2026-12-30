package ident_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/hex"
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
	for _, name := range []string{"agent.key", "tls.key", "agent.crt"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s perm = %o, want 0600", name, info.Mode().Perm())
		}
	}
	keyBytes, _ := os.ReadFile(filepath.Join(dir, "agent.key"))
	if len(keyBytes) != 32 {
		t.Fatalf("agent.key must hold 32-byte seed, got %d", len(keyBytes))
	}
	if first.CertSHA256 != hex.EncodeToString(sha256Sum(first.CertDER)) {
		t.Fatal("cert sha mismatch")
	}
	tlsKeyBefore, _ := os.ReadFile(filepath.Join(dir, "tls.key"))
	certBefore, _ := os.ReadFile(filepath.Join(dir, "agent.crt"))

	second, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("second LoadOrCreate: %v", err)
	}
	if second.PublicKeyHex() != first.PublicKeyHex() || second.CertSHA256 != first.CertSHA256 {
		t.Fatal("repeated LoadOrCreate changed identity")
	}
	assertFileUnchanged(t, filepath.Join(dir, "agent.key"), keyBytes)
	assertFileUnchanged(t, filepath.Join(dir, "tls.key"), tlsKeyBefore)
	assertFileUnchanged(t, filepath.Join(dir, "agent.crt"), certBefore)

	loaded, err := ident.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.PublicKeyHex() != first.PublicKeyHex() || loaded.CertSHA256 != first.CertSHA256 {
		t.Fatal("Load returned different identity")
	}
	if loaded.TLSKey == nil || loaded.TLSKey.Curve != elliptic.P256() {
		t.Fatal("loaded TLS key is not ECDSA P-256")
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
	if cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		t.Fatalf("KeyUsage %v missing DigitalSignature", cert.KeyUsage)
	}
	if len(cert.ExtKeyUsage) != 1 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("ExtKeyUsage = %v, want ServerAuth", cert.ExtKeyUsage)
	}
	pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() || !pub.Equal(&id.TLSKey.PublicKey) {
		t.Fatalf("certificate public key is not ECDSA P-256 matching TLS key")
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatalf("hostname: %v", err)
	}
	if !containsString(cert.DNSNames, hostname) {
		t.Fatalf("SAN DNSNames %v missing hostname %q", cert.DNSNames, hostname)
	}
	if !hasIP(cert.IPAddresses, "127.0.0.1") {
		t.Fatalf("SAN IPAddresses %v missing 127.0.0.1", cert.IPAddresses)
	}
	lifetime := cert.NotAfter.Sub(cert.NotBefore)
	if lifetime < 9*365*24*time.Hour || lifetime > 10*365*24*time.Hour+2*time.Hour {
		t.Fatalf("unexpected certificate lifetime: %v", lifetime)
	}
	tlsCert := id.TLSCertificate()
	if len(tlsCert.Certificate) != 1 || len(tlsCert.Certificate[0]) != len(id.CertDER) {
		t.Fatal("bad TLS certificate chain")
	}
	tlsKey, ok := tlsCert.PrivateKey.(*ecdsa.PrivateKey)
	if !ok || tlsKey.Curve != elliptic.P256() || !tlsKey.Equal(id.TLSKey) {
		t.Fatal("TLS certificate private key is not the identity ECDSA P-256 key")
	}
}

func TestLoadRequiresInit(t *testing.T) {
	if _, err := ident.Load(t.TempDir()); err == nil {
		t.Fatal("expected error for missing identity")
	}
}

