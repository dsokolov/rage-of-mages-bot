package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bot.toml")
	content := `
[bot]
name = "helper-bot"
scenario = "greeter"

[server]
protocol = "fake"
address = "127.0.0.1:7410"
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Bot.Name != "helper-bot" || cfg.Bot.Scenario != "greeter" ||
		cfg.Server.Protocol != "fake" || cfg.Server.Address != "127.0.0.1:7410" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.Bot.DataDir != "data" {
		t.Fatalf("data_dir по умолчанию = %q", cfg.Bot.DataDir)
	}
}

func TestLoadValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bot.toml")
	if err := os.WriteFile(path, []byte("[bot]\nname = \"x\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("ожидалась ошибка проверки конфига")
	}
	for _, want := range []string{"bot.scenario", "server.protocol", "server.address"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("в ошибке нет %q: %v", want, err)
		}
	}
}
