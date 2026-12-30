package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"senator-connect/agent/internal/config"
)

func TestDefaultValid(t *testing.T) {
	cfg := config.Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	if cfg.Listen != config.DefaultListen || !cfg.ExecEnabled || cfg.MaxConnections != 8 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestParseKeepsDefaultsForMissingFields(t *testing.T) {
	raw := []byte(`{"listen":"127.0.0.1:9999","exec_enabled":false}`)
	cfg, err := config.Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Listen != "127.0.0.1:9999" || cfg.ExecEnabled {
		t.Fatalf("overrides lost: %+v", cfg)
	}
	if len(cfg.AllowPower) != 3 || cfg.MaxConnections != 8 || cfg.PowerHelper != config.DefaultPowerHelper {
		t.Fatalf("defaults lost: %+v", cfg)
	}
}

func TestParseRejectsBadConfig(t *testing.T) {
	cases := map[string]string{
		"bad json":         `{`,
		"unknown field":    `{"bogus":true}`,
		"bad listen":       `{"listen":"no-port"}`,
		"bad port":         `{"listen":"0.0.0.0:99999"}`,
		"unknown action":   `{"allow_power":["reboot","explode"]}`,
		"duplicate action": `{"allow_power":["sleep","sleep"]}`,
		"relative mount":   `{"mounts":["home"]}`,
		"empty mounts":     `{"mounts":[]}`,
		"too many conns":   `{"max_connections":9}`,
		"zero conns":       `{"max_connections":0}`,
		"empty workdir":    `{"exec_workdir":"  "}`,
		"empty helper":     `{"power_helper":""}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := config.Parse([]byte(raw)); err == nil {
				t.Fatalf("expected error for %s", name)
			}
		})
	}
}

func TestWriteSampleIfAbsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	existed, err := config.WriteSampleIfAbsent(path)
	if err != nil || existed {
		t.Fatalf("first write: existed=%v err=%v", existed, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600, got %o", info.Mode().Perm())
	}
	if _, err := config.Load(path); err != nil {
		t.Fatalf("sample does not load: %v", err)
	}
	original, _ := os.ReadFile(path)
	existed, err = config.WriteSampleIfAbsent(path)
	if err != nil || !existed {
		t.Fatalf("second write: existed=%v err=%v", existed, err)
	}
	again, _ := os.ReadFile(path)
	if string(again) != string(original) {
		t.Fatal("existing config was overwritten")
	}
	if !strings.Contains(string(original), `"listen"`) {
		t.Fatalf("unexpected sample: %s", original)
	}
}
