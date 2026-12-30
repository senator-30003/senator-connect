package pairing

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"senator-connect/agent/internal/fsutil"
	"senator-connect/agent/internal/proto"
)

// CodeFileName — файл обмена кодом между CLI `pair` и запущенным `run`.
// В нём хранится только SHA-256 кода, сам код на диск не попадает.
const CodeFileName = "pair-code.json"

type CodeFile struct {
	Hash      string `json:"hash"`
	ExpiresAt int64  `json:"expires_at"`
}

// HashHex возвращает SHA-256 нормализованного кода в hex.
func HashHex(code string) string {
	sum := hashCode(code)
	return hex.EncodeToString(sum[:])
}

func WriteCodeFile(path, code string, expiresAt time.Time) error {
	hash := HashHex(code)
	if err := validateHash(hash); err != nil {
		return err
	}
	data, err := json.MarshalIndent(CodeFile{Hash: hash, ExpiresAt: expiresAt.Unix()}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal pair code file: %w", err)
	}
	data = append(data, '\n')
	if err := fsutil.WriteFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("write pair code file: %w", err)
	}
	return nil
}

func ReadCodeFile(path string) (CodeFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CodeFile{}, err
	}
	var file CodeFile
	if err := json.Unmarshal(data, &file); err != nil {
		return CodeFile{}, fmt.Errorf("parse pair code file: %w", err)
	}
	if err := validateHash(file.Hash); err != nil {
		return CodeFile{}, fmt.Errorf("pair code file: %w", err)
	}
	if file.ExpiresAt <= 0 {
		return CodeFile{}, errors.New("pair code file: bad expires_at")
	}
	return file, nil
}

func RemoveCodeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove pair code file: %w", err)
	}
	return nil
}

func validateHash(hash string) error {
	if len(hash) != 64 || !proto.IsLowerHex(hash) {
		return errors.New("hash must be 64 lowercase hex chars")
	}
	return nil
}

// Activate включает код по его хешу (например, из файла от CLI pair).
func (m *Manager) Activate(hashHex string, expiresAt time.Time) error {
	if err := validateHash(hashHex); err != nil {
		return ErrInvalidCode
	}
	raw, err := hex.DecodeString(hashHex)
	if err != nil || len(raw) != 32 {
		return ErrInvalidCode
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.now().Before(expiresAt) {
		return ErrExpired
	}
	copy(m.hash[:], raw)
	m.hasCode = true
	m.expiresAt = expiresAt
	m.attempts = 0
	m.claimed = false
	m.expired = false
	m.exhausted = false
	m.paired = false
	m.pairedName = ""
	return nil
}

// ReleaseClaim освобождает код, если соединение оборвалось до pair_finish.
func (m *Manager) ReleaseClaim() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hasCode {
		m.claimed = false
	}
}
