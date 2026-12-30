// Package clients хранит белый список привязанных устройств в clients.json:
// атомарная запись, права 0600, резервная копия .bak.
package clients

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"senator-connect/agent/internal/fsutil"
	"senator-connect/agent/internal/proto"
)

var ErrExists = errors.New("client already paired")

type Client struct {
	Pub     string `json:"pub"`
	Name    string `json:"name"`
	AddedAt int64  `json:"added_at"`
}

type Store struct {
	mu    sync.RWMutex
	path  string
	items []Client
}

func Open(path string) (*Store, error) {
	items, err := load(path)
	if err != nil {
		return nil, err
	}
	return &Store{path: path, items: items}, nil
}

func load(path string) ([]Client, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		items, parseErr := parse(data)
		if parseErr == nil {
			return items, nil
		}
		backupPath := path + ".bak"
		backup, backupErr := os.ReadFile(backupPath)
		if backupErr == nil {
			recovered, recoverErr := parse(backup)
			if recoverErr == nil {
				if writeErr := writeList(path, recovered); writeErr != nil {
					return nil, writeErr
				}
				return recovered, nil
			}
		}
		return nil, parseErr
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read clients: %w", err)
	}
	backup, backupErr := os.ReadFile(path + ".bak")
	if backupErr == nil {
		recovered, recoverErr := parse(backup)
		if recoverErr != nil {
			return nil, recoverErr
		}
		if writeErr := writeList(path, recovered); writeErr != nil {
			return nil, writeErr
		}
		return recovered, nil
	}
	if !errors.Is(backupErr, os.ErrNotExist) {
		return nil, fmt.Errorf("read clients backup: %w", backupErr)
	}
	return []Client{}, nil
}

func parse(data []byte) ([]Client, error) {
	var items []Client
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("parse clients: %w", err)
	}
	if items == nil {
		items = []Client{}
	}
	seen := make(map[string]bool, len(items))
	for i, client := range items {
		if err := validate(client); err != nil {
			return nil, fmt.Errorf("invalid client %d: %w", i, err)
		}
		if seen[client.Pub] {
			return nil, fmt.Errorf("duplicate client pub at %d", i)
		}
		seen[client.Pub] = true
	}
	return items, nil
}

func validate(client Client) error {
	if !proto.ValidPub(client.Pub) {
		return errors.New("pub must be 64 lowercase hex chars")
	}
	name := strings.TrimSpace(client.Name)
	if name == "" || utf8.RuneCountInString(client.Name) > 64 {
		return errors.New("name must be 1..64 characters")
	}
	if client.AddedAt <= 0 {
		return errors.New("added_at must be positive")
	}
	return nil
}

func writeList(path string, items []Client) error {
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal clients: %w", err)
	}
	data = append(data, '\n')
	return fsutil.WriteFileAtomic(path, data, 0o600)
}

func (s *Store) List() []Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Client(nil), s.items...)
}

func (s *Store) Has(pub string) (Client, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, client := range s.items {
		if client.Pub == pub {
			return client, true
		}
	}
	return Client{}, false
}

func (s *Store) Add(client Client) error {
	if err := validate(client); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.items {
		if existing.Pub == client.Pub {
			return ErrExists
		}
	}
	next := append(append([]Client{}, s.items...), client)
	if len(s.items) > 0 {
		if err := writeList(s.path+".bak", s.items); err != nil {
			return fmt.Errorf("write clients backup: %w", err)
		}
	}
	if err := writeList(s.path, next); err != nil {
		return fmt.Errorf("write clients: %w", err)
	}
	s.items = next
	return nil
}
