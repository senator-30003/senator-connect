// Package auth реализует каноническую строку протокола v1, подписи Ed25519,
// HMAC-proof привязки и challenge-состояние обычного подключения.
package auth

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"senator-connect/agent/internal/proto"
)

const (
	DomainPair          = "pair"
	DomainAuth          = "auth"
	DefaultChallengeTTL = 30 * time.Second
	canonicalPrefix     = "senator-connect-v1"
)

var (
	ErrBadInput         = errors.New("invalid auth input")
	ErrBadSignature     = errors.New("bad signature")
	ErrChallengeExpired = errors.New("challenge expired")
	ErrNonceReused      = errors.New("client nonce reused")
)

// Canonical собирает подписываемую строку протокола v1.
func Canonical(domain, clientPub, serverPub, clientNonce, serverNonce string) string {
	return canonicalPrefix + "\n" + domain + "\n" + clientPub + "\n" +
		serverPub + "\n" + clientNonce + "\n" + serverNonce
}

func RandomNonce() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func NormalizeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func PublicKeyHex(priv ed25519.PrivateKey) string {
	pub := priv.Public().(ed25519.PublicKey)
	return hex.EncodeToString(pub)
}

func Sign(priv ed25519.PrivateKey, message string) string {
	return hex.EncodeToString(ed25519.Sign(priv, []byte(message)))
}

func Verify(pubHex, message, sigHex string) error {
	if !proto.ValidPub(pubHex) || !proto.ValidSig(sigHex) {
		return ErrBadSignature
	}
	pub, err := hex.DecodeString(pubHex)
	if err != nil {
		return ErrBadSignature
	}
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return ErrBadSignature
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), []byte(message), sig) {
		return ErrBadSignature
	}
	return nil
}

func Proof(code, message string) string {
	mac := hmac.New(sha256.New, []byte(NormalizeCode(code)))
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func VerifyProof(code, message, proofHex string) error {
	if len(proofHex) != 64 || !proto.IsLowerHex(proofHex) {
		return ErrBadSignature
	}
	expected := Proof(code, message)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(proofHex)) != 1 {
		return ErrBadSignature
	}
	return nil
}

// PendingChallenge — выданный сервером challenge, ожидающий подпись клиента.
type PendingChallenge struct {
	ClientPub   string
	ClientNonce string
	ServerNonce string
	ServerSig   string
	Canonical   string
	ExpiresAt   time.Time
}

// Service выдаёт challenge и проверяет ответ клиента; следит за TTL и
// не даёт повторно использовать client_nonce после успешной авторизации.
type Service struct {
	mu         sync.Mutex
	priv       ed25519.PrivateKey
	pubHex     string
	ttl        time.Duration
	now        func() time.Time
	usedNonces map[string]bool
}

func NewService(priv ed25519.PrivateKey) *Service {
	return NewServiceWithClock(priv, DefaultChallengeTTL, time.Now)
}

func NewServiceWithClock(priv ed25519.PrivateKey, ttl time.Duration, now func() time.Time) *Service {
	if ttl <= 0 {
		ttl = DefaultChallengeTTL
	}
	if now == nil {
		now = time.Now
	}
	return &Service{
		priv:       priv,
		pubHex:     PublicKeyHex(priv),
		ttl:        ttl,
		now:        now,
		usedNonces: make(map[string]bool),
	}
}

func (s *Service) ServerPubHex() string { return s.pubHex }

func (s *Service) NewChallenge(clientPubHex, clientNonce string) (PendingChallenge, error) {
	if !proto.ValidPub(clientPubHex) || !proto.ValidNonce(clientNonce) {
		return PendingChallenge{}, ErrBadInput
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usedNonces[nonceKey(clientPubHex, clientNonce)] {
		return PendingChallenge{}, ErrNonceReused
	}
	serverNonce, err := RandomNonce()
	if err != nil {
		return PendingChallenge{}, err
	}
	canonical := Canonical(DomainAuth, clientPubHex, s.pubHex, clientNonce, serverNonce)
	return PendingChallenge{
		ClientPub:   clientPubHex,
		ClientNonce: clientNonce,
		ServerNonce: serverNonce,
		ServerSig:   Sign(s.priv, canonical),
		Canonical:   canonical,
		ExpiresAt:   s.now().Add(s.ttl),
	}, nil
}

func (s *Service) VerifyAuth(p PendingChallenge, clientSigHex string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now().After(p.ExpiresAt) {
		return ErrChallengeExpired
	}
	expected := Canonical(DomainAuth, p.ClientPub, s.pubHex, p.ClientNonce, p.ServerNonce)
	if expected != p.Canonical {
		return ErrBadInput
	}
	if err := Verify(p.ClientPub, expected, clientSigHex); err != nil {
		return err
	}
	key := nonceKey(p.ClientPub, p.ClientNonce)
	if s.usedNonces[key] {
		return ErrNonceReused
	}
	s.usedNonces[key] = true
	return nil
}

func nonceKey(clientPub, clientNonce string) string {
	return clientPub + "\n" + clientNonce
}
