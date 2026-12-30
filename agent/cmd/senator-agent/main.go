// Команда senator-agent — CLI и WSS-сервер агента Senator Connect.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"senator-connect/agent/internal/config"
)

const version = "0.1.0"

type globalFlags struct {
	configPath string
	stateDir   string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	command := args[0]
	rest := args[1:]
	var err error
	switch command {
	case "version":
		if len(rest) > 0 {
			fmt.Fprintln(stderr, "version не принимает аргументов")
			return 2
		}
		fmt.Fprintf(stdout, "senator-agent %s\n", version)
		return 0
	case "init":
		err = cmdInit(rest, stdout, stderr)
	case "pair":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = cmdPair(ctx, rest, stdout, stderr)
	case "run":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = cmdRun(ctx, rest, stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "неизвестная команда %q\n", command)
		printUsage(stderr)
		return 2
	}
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "senator-agent: %v\n", err)
		return 1
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Использование: senator-agent <команда> [флаги]")
	fmt.Fprintln(w, "Команды:")
	fmt.Fprintln(w, "  init     создать ключ, сертификат и пример конфига")
	fmt.Fprintln(w, "  pair     выдать одноразовый код привязки и ждать устройство")
	fmt.Fprintln(w, "  run      запустить WSS-сервер агента")
	fmt.Fprintln(w, "  version  показать версию")
	fmt.Fprintln(w, "Флаги init|pair|run: -config PATH, -state-dir DIR")
}

func parseFlags(name string, args []string, stderr io.Writer) (globalFlags, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var flags globalFlags
	fs.StringVar(&flags.configPath, "config", "", "путь к config.json")
	fs.StringVar(&flags.stateDir, "state-dir", "", "каталог состояния агента")
	if err := fs.Parse(args); err != nil {
		return globalFlags{}, err
	}
	if fs.NArg() != 0 {
		return globalFlags{}, fmt.Errorf("лишние аргументы: %v", fs.Args())
	}
	if flags.configPath == "" {
		flags.configPath = config.DefaultConfigPath()
	}
	if flags.stateDir == "" {
		flags.stateDir = config.DefaultStateDir()
	}
	return flags, nil
}
