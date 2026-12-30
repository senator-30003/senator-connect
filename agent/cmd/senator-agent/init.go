package main

import (
	"fmt"
	"io"

	"senator-connect/agent/internal/config"
	"senator-connect/agent/internal/ident"
)

func cmdInit(args []string, stdout, stderr io.Writer) error {
	flags, err := parseFlags("init", args, stderr)
	if err != nil {
		return err
	}
	identity, err := ident.LoadOrCreate(flags.stateDir)
	if err != nil {
		return fmt.Errorf("создание ключа и сертификата: %w", err)
	}
	existed, err := config.WriteSampleIfAbsent(flags.configPath)
	if err != nil {
		return fmt.Errorf("запись конфига: %w", err)
	}
	status := "создан"
	if existed {
		status = "уже существует"
	}
	fmt.Fprintf(stdout, "Конфиг: %s (%s)\n", flags.configPath, status)
	fmt.Fprintf(stdout, "Состояние: %s\n", flags.stateDir)
	fmt.Fprintf(stdout, "Публичный ключ агента: %s\n", identity.PublicKeyHex())
	fmt.Fprintf(stdout, "SHA-256 сертификата: %s\n", identity.CertSHA256)
	return nil
}
