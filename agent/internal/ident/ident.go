// Package ident управляет постоянным Ed25519-ключом агента и self-signed
// X.509-сертификатом для TLS.
package ident

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"

	"senator-connect/agent/internal/fsutil"
)

const (
	keyFileName  = "agent.key"
	certFileName = "agent.crt"
	certLifetime = 10 * 365 * 24 * time.Hour
)

type Identity struct {
	Private    ed25519.PrivateKey
	Public     ed25519.PublicKey
	Cert       *x509.Certificate
	CertDER    []byte
	CertSHA256 string
	CertPEM    []byte
}

func (id *Identity) PublicKeyHex() string { return hex.EncodeToString(id.Public) }

func (id *Identity) TLSCertificate() tls.Certificate {
	return tls.Certificate{
		Certificate: [][]byte{id.CertDER},
		PrivateKey:  id.Private,
	}
}

// LoadOrCreate загружает ключ и сертификат или создаёт недостающие.
// Существующий ключ никогда не перезаписывается.
func LoadOrCreate(stateDir string) (*Identity, error) {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, fmt.Errorf("create state dir: %w", err)
	}
	private, err := loadOrCreateKey(filepath.Join(stateDir, keyFileName))
	if err != nil {
		return nil, err
	}
	certPath := filepath.Join(stateDir, certFileName)
	certPEM, cert, err := loadCert(certPath, private)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errCertMismatch) {
			return nil, err
		}
		certPEM, cert, err = createAndWriteCert(certPath, private)
		if err != nil {
			return nil, err
		}
	}
	return buildIdentity(private, cert, certPEM)
}

// Load требует уже созданные init ключ и сертификат.
func Load(stateDir string) (*Identity, error) {
	keyData, err := os.ReadFile(filepath.Join(stateDir, keyFileName))
	if err != nil {
		return nil, fmt.Errorf("read agent key: %w", err)
	}
	private, err := keyFromSeed(keyData)
	if err != nil {
		return nil, err
	}
	certPath := filepath.Join(stateDir, certFileName)
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("read agent cert: %w", err)
	}
	cert, err := parseCert(certPEM, private)
	if err != nil {
		return nil, err
	}
	return buildIdentity(private, cert, certPEM)
}

var errCertMismatch = errors.New("certificate does not match agent key")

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

func loadCert(path string, private ed25519.PrivateKey) ([]byte, *x509.Certificate, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, os.ErrNotExist
		}
		return nil, nil, fmt.Errorf("read agent cert: %w", err)
	}
	cert, err := parseCert(data, private)
	if err != nil {
		return nil, nil, err
	}
	return data, cert, nil
}

func parseCert(data []byte, private ed25519.PrivateKey) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("parse agent cert: invalid PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse agent cert: %w", err)
	}
	pub, ok := cert.PublicKey.(ed25519.PublicKey)
	if !ok || !bytes.Equal(pub, private.Public().(ed25519.PublicKey)) {
		return nil, errCertMismatch
	}
	return cert, nil
}

func createAndWriteCert(path string, private ed25519.PrivateKey) ([]byte, *x509.Certificate, error) {
	der, err := createCertDER(private)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, fmt.Errorf("parse created cert: %w", err)
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := fsutil.WriteFileAtomic(path, pemData, 0o600); err != nil {
		return nil, nil, fmt.Errorf("write agent cert: %w", err)
	}
	return pemData, cert, nil
}

func createCertDER(private ed25519.PrivateKey) ([]byte, error) {
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, fmt.Errorf("generate serial: %w", err)
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "localhost"
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "senator-connect"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(certLifetime),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		DNSNames:              []string{hostname, "localhost"},
		IPAddresses:           localIPs(),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template,
		private.Public(), private)
	if err != nil {
		return nil, fmt.Errorf("create certificate: %w", err)
	}
	return der, nil
}

func localIPs() []net.IP {
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ips[:2]
	}
	seen := map[string]bool{}
	for _, ip := range ips {
		seen[ip.String()] = true
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		ip := ipNet.IP
		if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
			continue
		}
		if seen[ip.String()] {
			continue
		}
		seen[ip.String()] = true
		ips = append(ips, ip)
	}
	return ips
}

func buildIdentity(private ed25519.PrivateKey, cert *x509.Certificate, certPEM []byte) (*Identity, error) {
	if cert == nil {
		return nil, errors.New("nil certificate")
	}
	sum := sha256.Sum256(cert.Raw)
	return &Identity{
		Private:    private,
		Public:     private.Public().(ed25519.PublicKey),
		Cert:       cert,
		CertDER:    cert.Raw,
		CertSHA256: hex.EncodeToString(sum[:]),
		CertPEM:    certPEM,
	}, nil
}
