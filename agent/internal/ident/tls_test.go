package ident_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"senator-connect/agent/internal/ident"
)

func TestTLSHandshakeTLS12WithPinnedCert(t *testing.T) {
	dir := t.TempDir()
	id, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	ts.TLS = &tls.Config{
		Certificates: []tls.Certificate{id.TLSCertificate()},
		MinVersion:   tls.VersionTLS12,
	}
	ts.StartTLS()
	defer ts.Close()

	client := ts.Client()
	client.Transport = &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return fmt.Errorf("server sent no certificate")
				}
				sum := sha256.Sum256(rawCerts[0])
				if hex.EncodeToString(sum[:]) != id.CertSHA256 {
					return fmt.Errorf("pinned cert mismatch: got %x want %s", sum, id.CertSHA256)
				}
				return nil
			},
		},
	}
	resp, err := client.Get(ts.URL)
	if err != nil {
		t.Fatalf("TLS handshake/request failed: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "ok" {
		t.Fatalf("response body = %q err=%v", body, err)
	}
	state := resp.TLS
	if state == nil || state.Version < tls.VersionTLS12 {
		t.Fatalf("unexpected TLS state: %+v", state)
	}
	if len(state.PeerCertificates) != 1 {
		t.Fatalf("peer certs = %d, want 1", len(state.PeerCertificates))
	}
	if _, ok := state.PeerCertificates[0].PublicKey.(*ecdsa.PublicKey); !ok {
		t.Fatal("server TLS certificate does not use ECDSA")
	}
}

func TestMigrationFromLegacyEd25519Cert(t *testing.T) {
	dir := t.TempDir()
	seed := bytes.Repeat([]byte{0x42}, ed25519.SeedSize)
	private := ed25519.NewKeyFromSeed(seed)
	legacyPEM := legacyEd25519CertPEM(t, private)
	if err := os.WriteFile(filepath.Join(dir, "agent.key"), seed, 0o600); err != nil {
		t.Fatalf("write legacy key: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent.crt"), legacyPEM, 0o600); err != nil {
		t.Fatalf("write legacy cert: %v", err)
	}
	wantPub := hex.EncodeToString(private.Public().(ed25519.PublicKey))

	if _, err := ident.Load(dir); err == nil || !strings.Contains(err.Error(), "init") {
		t.Fatalf("Load on legacy state error = %v, want hint to run init", err)
	}

	migrated, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate migration: %v", err)
	}
	if migrated.PublicKeyHex() != wantPub {
		t.Fatal("migration changed Ed25519 identity key")
	}
	assertFileUnchanged(t, filepath.Join(dir, "agent.key"), seed)
	assertFileUnchanged(t, filepath.Join(dir, "agent.crt"), migrated.CertPEM)
	if bytes.Equal(migrated.CertPEM, legacyPEM) {
		t.Fatal("legacy Ed25519 certificate was not replaced")
	}
	pub, ok := migrated.Cert.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		t.Fatal("migrated certificate is not ECDSA P-256")
	}
	tlsKeyInfo, err := os.Stat(filepath.Join(dir, "tls.key"))
	if err != nil {
		t.Fatalf("tls.key not created: %v", err)
	}
	if tlsKeyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("tls.key perm = %o, want 0600", tlsKeyInfo.Mode().Perm())
	}
	loaded, err := ident.Load(dir)
	if err != nil {
		t.Fatalf("Load after migration: %v", err)
	}
	if loaded.PublicKeyHex() != wantPub || loaded.CertSHA256 != migrated.CertSHA256 {
		t.Fatal("Load after migration returned different identity")
	}
}

func TestCertMismatchRegeneratesCertWithSameTLSKey(t *testing.T) {
	dir := t.TempDir()
	id, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	keyBytesBefore, _ := os.ReadFile(filepath.Join(dir, "agent.key"))
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate other key: %v", err)
	}
	writeTLSKey(t, filepath.Join(dir, "tls.key"), other)
	newTLSKeyBytes, _ := os.ReadFile(filepath.Join(dir, "tls.key"))

	if _, err := ident.Load(dir); err == nil || !strings.Contains(err.Error(), "init") {
		t.Fatalf("Load with mismatched cert error = %v, want hint to run init", err)
	}
	reloaded, err := ident.LoadOrCreate(dir)
	if err != nil {
		t.Fatalf("LoadOrCreate with mismatched cert: %v", err)
	}
	if reloaded.CertSHA256 == id.CertSHA256 {
		t.Fatal("certificate was not regenerated for new tls.key")
	}
	if reloaded.PublicKeyHex() != id.PublicKeyHex() {
		t.Fatal("TLS cert rotation changed Ed25519 identity")
	}
	assertFileUnchanged(t, filepath.Join(dir, "agent.key"), keyBytesBefore)
	assertFileUnchanged(t, filepath.Join(dir, "tls.key"), newTLSKeyBytes)
	if err := reloaded.Cert.CheckSignatureFrom(reloaded.Cert); err != nil {
		t.Fatalf("regenerated cert invalid: %v", err)
	}
	if _, err := ident.Load(dir); err != nil {
		t.Fatalf("Load after cert regeneration: %v", err)
	}
}

func TestBrokenFilesGiveClearErrors(t *testing.T) {
	t.Run("broken tls.key", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := ident.LoadOrCreate(dir); err != nil {
			t.Fatalf("seed state: %v", err)
		}
		keyPath := filepath.Join(dir, "tls.key")
		if err := os.WriteFile(keyPath, []byte("not a key"), 0o600); err != nil {
			t.Fatalf("corrupt tls.key: %v", err)
		}
		assertErrorContains(t, func() error { _, err := ident.Load(dir); return err }, "tls key")
		assertErrorContains(t, func() error { _, err := ident.LoadOrCreate(dir); return err }, "tls key")
	})
	t.Run("non-ECDSA tls.key", func(t *testing.T) {
		dir := t.TempDir()
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("generate ed25519: %v", err)
		}
		der, err := x509.MarshalPKCS8PrivateKey(private)
		if err != nil {
			t.Fatalf("marshal key: %v", err)
		}
		pemData := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
		if err := os.WriteFile(filepath.Join(dir, "tls.key"), pemData, 0o600); err != nil {
			t.Fatalf("write tls.key: %v", err)
		}
		assertErrorContains(t, func() error { _, err := ident.LoadOrCreate(dir); return err }, "ECDSA P-256")
	})
	t.Run("broken agent.crt", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := ident.LoadOrCreate(dir); err != nil {
			t.Fatalf("seed state: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "agent.crt"), []byte("garbage"), 0o600); err != nil {
			t.Fatalf("corrupt agent.crt: %v", err)
		}
		assertErrorContains(t, func() error { _, err := ident.Load(dir); return err }, "agent cert")
		assertErrorContains(t, func() error { _, err := ident.LoadOrCreate(dir); return err }, "agent cert")
	})
	t.Run("broken agent.key", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "agent.key"), []byte("short"), 0o600); err != nil {
			t.Fatalf("corrupt agent.key: %v", err)
		}
		assertErrorContains(t, func() error { _, err := ident.Load(dir); return err }, "agent key")
		assertErrorContains(t, func() error { _, err := ident.LoadOrCreate(dir); return err }, "agent key")
	})
	t.Run("missing cert regenerates and keeps keys", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := ident.LoadOrCreate(dir); err != nil {
			t.Fatalf("seed state: %v", err)
		}
		agentKeyBefore, _ := os.ReadFile(filepath.Join(dir, "agent.key"))
		tlsKeyBefore, _ := os.ReadFile(filepath.Join(dir, "tls.key"))
		if err := os.Remove(filepath.Join(dir, "agent.crt")); err != nil {
			t.Fatalf("remove cert: %v", err)
		}
		id, err := ident.LoadOrCreate(dir)
		if err != nil {
			t.Fatalf("LoadOrCreate without cert: %v", err)
		}
		if id.Cert == nil {
			t.Fatal("certificate not recreated")
		}
		assertFileUnchanged(t, filepath.Join(dir, "agent.key"), agentKeyBefore)
		assertFileUnchanged(t, filepath.Join(dir, "tls.key"), tlsKeyBefore)
	})
}

func legacyEd25519CertPEM(t *testing.T, private ed25519.PrivateKey) []byte {
	t.Helper()
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatalf("serial: %v", err)
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "localhost"
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "senator-connect"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		DNSNames:              []string{hostname, "localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, private.Public(), private)
	if err != nil {
		t.Fatalf("create legacy cert: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func writeTLSKey(t *testing.T, path string, key *ecdsa.PrivateKey) {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal tls key: %v", err)
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(path, pemData, 0o600); err != nil {
		t.Fatalf("write tls.key: %v", err)
	}
}

func assertFileUnchanged(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s changed unexpectedly", filepath.Base(path))
	}
}

func assertErrorContains(t *testing.T, call func() error, want string) {
	t.Helper()
	err := call()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want substring %q", err, want)
	}
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func hasIP(list []net.IP, want string) bool {
	target := net.ParseIP(want)
	for _, ip := range list {
		if ip.Equal(target) {
			return true
		}
	}
	return false
}

func sha256Sum(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}
