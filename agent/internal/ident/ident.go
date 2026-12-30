// Package ident управляет постоянным Ed25519-ключом агента (идентичность для
// auth/pairing) и отдельной ECDSA P-256 парой для self-signed TLS-сертификата.
package ident

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"senator-connect/agent/internal/fsutil"
)

const (
	keyFileName    = "agent.key"
	tlsKeyFileName = "tls.key"
	certFileName   = "agent.crt"
	certLifetime   = 10 * 365 * 24 * time.Hour
)

type Identity struct {
	// Private и Public — Ed25519-идентичность для auth/pairing.
	Private ed25519.PrivateKey
	Public  ed25519.PublicKey
	// TLSKey — ECDSA P-256 ключ для TLS-сертификата.
	TLSKey     *ecdsa.PrivateKey
	Cert       *x509.Certificate
	CertDER    []byte
	CertSHA256 string
	CertPEM    []byte
}

func (id *Identity) PublicKeyHex() string { return hex.EncodeToString(id.Public) }

func (id *Identity) TLSCertificate() tls.Certificate {
	return tls.Certificate{
		Certificate: [][]byte{id.CertDER},
		PrivateKey:  id.TLSKey,
	}
}

// LoadOrCreate загружает ключи и сертификат или создаёт недостающие.
// Ed25519-ключ agent.key никогда не перезаписывается и не зависит от TLS-пары.
// Старый Ed25519-сертификат agent.crt заменяется на ECDSA P-256.
func LoadOrCreate(stateDir string) (*Identity, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	private, err := loadOrCreateKey(filepath.Join(stateDir, keyFileName))
	if err != nil {
		return nil, err
	}
	tlsKey, err := loadOrCreateTLSKey(filepath.Join(stateDir, tlsKeyFileName))
	if err != nil {
		return nil, err
	}
	certPath := filepath.Join(stateDir, certFileName)
	certPEM, cert, err := loadCert(certPath, tlsKey)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errCertMismatch) {
			return nil, err
		}
		certPEM, cert, err = createAndWriteCert(certPath, tlsKey)
		if err != nil {
			return nil, err
		}
	}
	return buildIdentity(private, tlsKey, cert, certPEM)
}

// Load требует уже созданные init идентичность, TLS-ключ и сертификат.
// Старый Ed25519-сертификат не принимается: нужен init для миграции.
func Load(stateDir string) (*Identity, error) {
	keyData, err := os.ReadFile(filepath.Join(stateDir, keyFileName))
	if err != nil {
		return nil, fmt.Errorf("read agent key: %w", err)
	}
	private, err := keyFromSeed(keyData)
	if err != nil {
		return nil, err
	}
	tlsKey, err := loadTLSKey(filepath.Join(stateDir, tlsKeyFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: run init to create an ECDSA P-256 TLS key", err)
		}
		return nil, err
	}
	certPath := filepath.Join(stateDir, certFileName)
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("read agent cert: %w", err)
	}
	cert, err := parseCert(certPEM, tlsKey)
	if err != nil {
		if errors.Is(err, errCertMismatch) {
			return nil, fmt.Errorf("%w: run init to regenerate an ECDSA P-256 certificate", err)
		}
		return nil, err
	}
	return buildIdentity(private, tlsKey, cert, certPEM)
}

var errCertMismatch = errors.New("certificate does not match ECDSA P-256 TLS key")

func loadOrCreateKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		return keyFromSeed(data)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read agent key: %w", err)
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, fmt.Errorf("generate agent key: %w", err)
	}
	if err := fsutil.WriteFileAtomic(path, seed, 0o600); err != nil {
		return nil, fmt.Errorf("write agent key: %w", err)
	}
	return keyFromSeed(seed)
}

func keyFromSeed(seed []byte) (ed25519.PrivateKey, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("agent key must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func buildIdentity(private ed25519.PrivateKey, tlsKey *ecdsa.PrivateKey, cert *x509.Certificate, certPEM []byte) (*Identity, error) {
	if cert == nil || tlsKey == nil {
		return nil, errors.New("nil certificate or TLS key")
	}
	sum := sha256.Sum256(cert.Raw)
	return &Identity{
		Private:    private,
		Public:     private.Public().(ed25519.PublicKey),
		TLSKey:     tlsKey,
		Cert:       cert,
		CertDER:    cert.Raw,
		CertSHA256: hex.EncodeToString(sum[:]),
		CertPEM:    certPEM,
	}, nil
}
