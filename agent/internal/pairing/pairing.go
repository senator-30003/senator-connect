// Package pairing управляет одноразовым кодом привязки: генерация, TTL,
// лимит попыток и хранение только SHA-256 кода в памяти.
package pairing

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	CodeLength    = 12
	Alphabet      = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	DefaultTTL    = 5 * time.Minute
	MaxAttempts   = 5
	codeBitLength = 60
)

var (
	ErrInvalidCode     = errors.New("invalid pairing code")
	ErrExpired         = errors.New("pairing code expired")
	ErrTooManyAttempts = errors.New("too many pairing attempts")
	ErrNoCode          = errors.New("no active pairing code")
	ErrAlreadyClaimed  = errors.New("pairing already in progress")
)

type State int

const (
	StateIdle State = iota
	StateActive
	StatePaired
	StateExhausted
	StateExpired
)

type Manager struct {
	mu         sync.Mutex
	ttl        time.Duration
	now        func() time.Time
	hash       [32]byte
	hasCode    bool
	expiresAt  time.Time
	attempts   int
	claimed    bool
	expired    bool
	exhausted  bool
	paired     bool
	pairedName string
}

func NewManager() *Manager {
	return NewManagerWithClock(DefaultTTL, time.Now)
}

func NewManagerWithClock(ttl time.Duration, now func() time.Time) *Manager {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	if now == nil {
		now = time.Now
	}
	return &Manager{ttl: ttl, now: now}
}

func (m *Manager) TTL() time.Duration { return m.ttl }

// GenerateCode возвращает 12 символов Crockford Base32 (~60 бит).
func GenerateCode() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", errors.New("generate pairing code")
	}
	value := binary.BigEndian.Uint64(raw[:]) & ((1 << codeBitLength) - 1)
	var buf [CodeLength]byte
	for i := CodeLength - 1; i >= 0; i-- {
		buf[i] = Alphabet[value&31]
		value >>= 5
	}
	return string(buf[:]), nil
}

// Generate создаёт новый код, заменяя предыдущий.
func (m *Manager) Generate() (string, error) {
	code, err := GenerateCode()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hash = hashCode(code)
	m.hasCode = true
	m.expiresAt = m.now().Add(m.ttl)
	m.attempts = 0
	m.claimed = false
	m.expired = false
	m.exhausted = false
	m.paired = false
	m.pairedName = ""
	return code, nil
}

func hashCode(code string) [32]byte {
	return sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
}

// Check проверяет код constant-time и засчитывает попытку. Успешный Check
// закрепляет код за одной привязкой; после неё нужен Complete.
func (m *Manager) Check(code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.paired {
		return ErrNoCode
	}
	if m.exhausted {
		return ErrTooManyAttempts
	}
	if !m.hasCode {
		if m.expired {
			return ErrExpired
		}
		return ErrNoCode
	}
	if m.now().After(m.expiresAt) {
		m.hasCode = false
		m.expired = true
		return ErrExpired
	}
	if m.claimed {
		return ErrAlreadyClaimed
	}
	sum := hashCode(code)
	if subtle.ConstantTimeCompare(sum[:], m.hash[:]) != 1 {
		m.attempts++
		if m.attempts >= MaxAttempts {
			m.hasCode = false
			m.exhausted = true
			return ErrTooManyAttempts
		}
		return ErrInvalidCode
	}
	m.claimed = true
	return nil
}

// Complete фиксирует успешную привязку и уничтожает код.
func (m *Manager) Complete(clientName string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hasCode = false
	m.claimed = false
	m.paired = true
	m.pairedName = clientName
}

// Invalidate уничтожает код без успешной привязки (например, при неверной подписи).
func (m *Manager) Invalidate() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hasCode = false
	m.claimed = false
}

func (m *Manager) PairedName() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pairedName
}

func (m *Manager) ExpiresAt() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.expiresAt
}

func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.paired {
		return StatePaired
	}
	if m.exhausted {
		return StateExhausted
	}
	if m.hasCode {
		if m.now().After(m.expiresAt) {
			m.hasCode = false
			m.expired = true
			return StateExpired
		}
		return StateActive
	}
	if m.expired {
		return StateExpired
	}
	return StateIdle
}

// String нужен для понятных сообщений CLI.
func (s State) String() string {
	switch s {
	case StateActive:
		return "active"
	case StatePaired:
		return "paired"
	case StateExhausted:
		return "exhausted"
	case StateExpired:
		return "expired"
	default:
		return "idle"
	}
}
