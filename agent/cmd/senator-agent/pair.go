package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"senator-connect/agent/internal/clients"
	"senator-connect/agent/internal/ident"
	"senator-connect/agent/internal/pairing"
)

const pairPollInterval = 250 * time.Millisecond

func cmdPair(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags, err := parseFlags("pair", args, stderr)
	if err != nil {
		return err
	}
	if _, err := ident.Load(flags.stateDir); err != nil {
		return fmt.Errorf("агент не инициализирован (выполните init): %w", err)
	}
	code, err := pairing.GenerateCode()
	if err != nil {
		return err
	}
	expiresAt := time.Now().Add(pairing.DefaultTTL)
	codePath := filepath.Join(flags.stateDir, pairing.CodeFileName)
	if err := pairing.WriteCodeFile(codePath, code, expiresAt); err != nil {
		return err
	}
	return waitForPair(ctx, stdout, stderr, flags.stateDir, codePath, code, expiresAt)
}

func waitForPair(ctx context.Context, stdout, stderr io.Writer, stateDir, codePath, code string,
	expiresAt time.Time) error {
	hash := pairing.HashHex(code)
	cleanup := func() {
		if err := removeOwnCodeFile(codePath, hash); err != nil {
			fmt.Fprintf(stderr, "предупреждение: %v\n", err)
		}
	}
	clientsPath := filepath.Join(stateDir, "clients.json")
	known, err := knownClientPubs(clientsPath)
	if err != nil {
		cleanup()
		return err
	}
	fmt.Fprintf(stdout, "Код привязки (действует до %s): %s\n",
		expiresAt.Local().Format("15:04:05"), code)
	fmt.Fprintln(stdout, "Ожидание привязки устройства...")

	ticker := time.NewTicker(pairPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			cleanup()
			return fmt.Errorf("ожидание привязки прервано: %w", ctx.Err())
		case <-ticker.C:
		}
		client, found, err := findNewClient(clientsPath, known)
		if err != nil {
			cleanup()
			return err
		}
		if found {
			cleanup()
			fmt.Fprintf(stdout, "Устройство привязано: %s\n", client.Name)
			return nil
		}
		if time.Now().After(expiresAt) {
			cleanup()
			return errors.New("код привязки истёк")
		}
		if err := checkCodeFile(codePath, hash, expiresAt); err != nil {
			return err
		}
	}
}

func knownClientPubs(clientsPath string) (map[string]bool, error) {
	store, err := clients.Open(clientsPath)
	if err != nil {
		return nil, fmt.Errorf("чтение списка клиентов: %w", err)
	}
	known := make(map[string]bool)
	for _, client := range store.List() {
		known[client.Pub] = true
	}
	return known, nil
}

func findNewClient(clientsPath string, known map[string]bool) (clients.Client, bool, error) {
	store, err := clients.Open(clientsPath)
	if err != nil {
		return clients.Client{}, false, fmt.Errorf("чтение списка клиентов: %w", err)
	}
	for _, client := range store.List() {
		if !known[client.Pub] {
			return client, true, nil
		}
	}
	return clients.Client{}, false, nil
}

func checkCodeFile(codePath, hash string, expiresAt time.Time) error {
	file, err := pairing.ReadCodeFile(codePath)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("код привязки больше не действует (использован, исчерпан или отменён)")
	}
	if err != nil {
		return fmt.Errorf("чтение файла кода: %w", err)
	}
	if file.Hash != hash || file.ExpiresAt != expiresAt.Unix() {
		return errors.New("файл кода изменён другим запуском pair")
	}
	return nil
}

func removeOwnCodeFile(codePath, hash string) error {
	file, err := pairing.ReadCodeFile(codePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("чтение файла кода: %w", err)
	}
	if file.Hash != hash {
		return nil
	}
	return pairing.RemoveCodeFile(codePath)
}
