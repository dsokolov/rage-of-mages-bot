package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bot.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	path := writeConfig(t, `
[bot]
name = "helper-bot"
scenario = "greeter"

[server]
protocol = "fake"
address = "127.0.0.1:7410"
login = "test"
password = "secret"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Bot.Name != "helper-bot" || cfg.Bot.Scenario != "greeter" ||
		cfg.Server.Protocol != "fake" || cfg.Server.Address != "127.0.0.1:7410" ||
		cfg.Server.Login != "test" || cfg.Server.Password != "secret" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.Bot.DataDir != "data" {
		t.Fatalf("data_dir по умолчанию = %q", cfg.Bot.DataDir)
	}
}

func TestLoadValidation(t *testing.T) {
	path := writeConfig(t, "[bot]\nname = \"x\"\n")
	_, err := Load(path)
	if err == nil {
		t.Fatal("ожидалась ошибка проверки конфига")
	}
	for _, want := range []string{"bot.scenario", "server.protocol", "server.address", "server.login", "server.password"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("в ошибке нет %q: %v", want, err)
		}
	}
}

func TestLoadCredentialsRequired(t *testing.T) {
	cases := []struct {
		name    string
		login   string
		pass    string
		missing []string
	}{
		{name: "пустой логин", login: `""`, pass: `"secret"`, missing: []string{"server.login"}},
		{name: "пустой пароль", login: `"test"`, pass: `""`, missing: []string{"server.password"}},
		{name: "логин из пробелов", login: `"   "`, pass: `"secret"`, missing: []string{"server.login"}},
		{name: "пароль из пробелов", login: `"test"`, pass: `"\t "`, missing: []string{"server.password"}},
		{name: "оба пустые", login: `""`, pass: `""`, missing: []string{"server.login", "server.password"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, `
[bot]
name = "helper-bot"
scenario = "greeter"

[server]
protocol = "fake"
address = "127.0.0.1:7410"
login = `+tc.login+`
password = `+tc.pass+`
`)
			_, err := Load(path)
			if err == nil {
				t.Fatal("ожидалась ошибка проверки конфига")
			}
			for _, want := range tc.missing {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("в ошибке нет %q: %v", want, err)
				}
			}
			for _, field := range []string{"server.login", "server.password"} {
				if !contains(tc.missing, field) && strings.Contains(err.Error(), field) {
					t.Errorf("неожиданная ошибка по %q: %v", field, err)
				}
			}
		})
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestLoadRom1Name(t *testing.T) {
	cases := []struct {
		name    string
		nameVal string
		wantErr bool
	}{
		{name: "кириллическое имя", nameVal: "Рениеста"},
		{name: "ровно 31 байт", nameVal: strings.Repeat("а", 30) + "a"},
		{name: "длинное имя", nameVal: strings.Repeat("а", 32), wantErr: true},
		{name: "невыразимый символ", nameVal: "бот…", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeConfig(t, `
[bot]
name = "`+tc.nameVal+`"
scenario = "greeter"

[server]
protocol = "rom1"
address = "127.0.0.1:16415"
login = "test"
password = "test"
`)
			_, err := Load(path)
			if tc.wantErr {
				if err == nil {
					t.Fatal("ожидалась ошибка проверки имени")
				}
				if !strings.Contains(err.Error(), "bot.name") {
					t.Errorf("в ошибке нет bot.name: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
		})
	}
}

func TestLoadFakeSkipsNameChecks(t *testing.T) {
	for _, nameVal := range []string{strings.Repeat("а", 64), "бот…"} {
		path := writeConfig(t, `
[bot]
name = "`+nameVal+`"
scenario = "greeter"

[server]
protocol = "fake"
address = "127.0.0.1:7410"
login = "test"
password = "test"
`)
		if _, err := Load(path); err != nil {
			t.Errorf("fake с именем %q: %v", nameVal, err)
		}
	}
}

func TestLoadExampleConfig(t *testing.T) {
	path := filepath.Join("..", "..", "bot.example.toml")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%s): %v", path, err)
	}
	if cfg.Server.Login == "" || cfg.Server.Password == "" {
		t.Fatalf("в примере нет учётных данных: %+v", cfg.Server)
	}
}
