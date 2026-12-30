package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"path/filepath"

	"senator-connect/agent/internal/auth"
	"senator-connect/agent/internal/clients"
	"senator-connect/agent/internal/config"
	"senator-connect/agent/internal/ident"
	"senator-connect/agent/internal/metrics"
	"senator-connect/agent/internal/pairing"
	"senator-connect/agent/internal/power"
	"senator-connect/agent/internal/server"
)

func cmdRun(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags, err := parseFlags("run", args, stderr)
	if err != nil {
		return err
	}
	cfg, err := config.Load(flags.configPath)
	if err != nil {
		return fmt.Errorf("загрузка конфига: %w (выполните init)", err)
	}
	identity, err := ident.Load(flags.stateDir)
	if err != nil {
		return fmt.Errorf("загрузка идентичности: %w (выполните init)", err)
	}
	store, err := clients.Open(filepath.Join(flags.stateDir, "clients.json"))
	if err != nil {
		return fmt.Errorf("загрузка списка клиентов: %w", err)
	}
	codePath := filepath.Join(flags.stateDir, pairing.CodeFileName)
	logger := log.New(stderr, "senator-agent: ", log.LstdFlags)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	pairingManager := pairing.NewManager()
	go pairing.WatchCodeFile(runCtx, pairingManager, codePath, pairing.DefaultWatchInterval, logger.Printf)
	powerManager := power.NewManager(cfg.AllowPower, power.CommandRunner{Helper: cfg.PowerHelper})
	srv, err := server.New(server.Options{
		Listen:         cfg.Listen,
		Identity:       identity,
		Clients:        store,
		Pairing:        pairingManager,
		Auth:           auth.NewService(identity.Private),
		Metrics:        metrics.New(metrics.Options{Mounts: cfg.Mounts, AllowPower: cfg.AllowPower}),
		Power:          powerManager,
		ExecEnabled:    cfg.ExecEnabled,
		ExecWorkDir:    cfg.ExecWorkDir,
		Version:        version,
		MaxConnections: cfg.MaxConnections,
		Logger:         logger,
		OnPaired: func(name, _ string) {
			logger.Printf("client paired: %s", name)
			if err := pairing.RemoveCodeFile(codePath); err != nil {
				logger.Printf("%v", err)
			}
		},
	})
	if err != nil {
		return fmt.Errorf("создание сервера: %w", err)
	}
	logger.Printf("listen %s (wss /ws), exec_enabled=%v, allow_power=%v",
		cfg.Listen, cfg.ExecEnabled, cfg.AllowPower)
	if err := srv.ListenAndServe(runCtx); err != nil {
		return fmt.Errorf("сервер: %w", err)
	}
	return nil
}
