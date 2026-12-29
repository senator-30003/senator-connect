// Package config хранит настройки агента, пути по умолчанию и их проверку.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"senator-connect/agent/internal/fsutil"
)

const (
	DefaultListen      = "0.0.0.0:8787"
	DefaultPowerHelper = "/usr/local/libexec/senator-connect-power"
	MaxConnections     = 8
)

// KnownPowerActions — действия, которые понимает протокол и root-хелпер.
var KnownPowerActions = []string{"reboot", "shutdown", "sleep"}

type Config struct {
	Listen         string   `json:"listen"`
	AllowPower     []string `json:"allow_power"`
	Mounts         []string `json:"mounts"`
	ExecEnabled    bool     `json:"exec_enabled"`
	MaxConnections int      `json:"max_connections"`
	ExecWorkDir    string   `json:"exec_workdir"`
	PowerHelper    string   `json:"power_helper"`
}

func homeDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "."
}

func Default() Config {
	return Config{
		Listen:         DefaultListen,
		AllowPower:     append([]string(nil), KnownPowerActions...),
		Mounts:         []string{"/"},
		ExecEnabled:    true,
		MaxConnections: MaxConnections,
		ExecWorkDir:    homeDir(),
		PowerHelper:    DefaultPowerHelper,
	}
}

func DefaultConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = filepath.Join(homeDir(), ".config")
	}
	return filepath.Join(dir, "senator-connect", "config.json")
}

func DefaultStateDir() string {
	if stateHome := os.Getenv("XDG_STATE_HOME"); stateHome != "" {
		return filepath.Join(stateHome, "senator-connect")
	}
	return filepath.Join(homeDir(), ".local", "state", "senator-connect")
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	return Parse(data)
}

// Parse читает JSON поверх значений по умолчанию: пропущенные поля
// сохраняют дефолты, неизвестные поля считаются ошибкой.
func Parse(data []byte) (Config, error) {
	cfg := Default()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if dec.More() {
		return Config{}, errors.New("parse config: trailing data")
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) Validate() error {
	if err := validateListen(c.Listen); err != nil {
		return err
	}
	if err := validatePowerActions(c.AllowPower); err != nil {
		return err
	}
	if len(c.Mounts) == 0 {
		return errors.New("config: mounts must not be empty")
	}
	for _, mount := range c.Mounts {
		if mount == "" || !strings.HasPrefix(mount, "/") {
			return fmt.Errorf("config: mount %q must be an absolute path", mount)
		}
	}
	if c.MaxConnections < 1 || c.MaxConnections > MaxConnections {
		return fmt.Errorf("config: max_connections must be 1..%d", MaxConnections)
	}
	if strings.TrimSpace(c.ExecWorkDir) == "" {
		return errors.New("config: exec_workdir must not be empty")
	}
	if strings.TrimSpace(c.PowerHelper) == "" {
		return errors.New("config: power_helper must not be empty")
	}
	return nil
}

func validateListen(listen string) error {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("config: bad listen address %q: %w", listen, err)
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("config: bad listen port %q", port)
	}
	return nil
}

func validatePowerActions(actions []string) error {
	seen := make(map[string]bool, len(actions))
	for _, action := range actions {
		if !isKnownAction(action) {
			return fmt.Errorf("config: unknown power action %q", action)
		}
		if seen[action] {
			return fmt.Errorf("config: duplicate power action %q", action)
		}
		seen[action] = true
	}
	return nil
}

func isKnownAction(action string) bool {
	for _, known := range KnownPowerActions {
		if action == known {
			return true
		}
	}
	return false
}

// WriteSampleIfAbsent создаёт пример конфига с правами 0600, не перезаписывая существующий.
func WriteSampleIfAbsent(path string) (existed bool, err error) {
	data, err := json.MarshalIndent(Default(), "", "  ")
	if err != nil {
		return false, fmt.Errorf("marshal sample config: %w", err)
	}
	data = append(data, '\n')
	return fsutil.WriteFileIfAbsent(path, data, 0o600)
}
