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
	if cfg.Bot.Scenario != "follow" {
		t.Fatalf("в примере сценарий = %q, ожидался follow", cfg.Bot.Scenario)
	}
	if cfg.Scenario.Master != "Хозяин" || cfg.Scenario.Distance != 3 || cfg.Scenario.Band != 1 {
		t.Fatalf("в примере параметры follow = %+v", cfg.Scenario)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`# transport = "directplay"`, `# session =`, `# bridge =`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("в bot.example.toml нет закомментированного примера %q", want)
		}
	}
}

func followConfigBlock(master, distance, band, protocol string) string {
	return `
[bot]
name = "helper-bot"
scenario = "follow"

[server]
protocol = "` + protocol + `"
address = "127.0.0.1:7410"
login = "test"
password = "test"

[scenario]
master = "` + master + `"
distance = ` + distance + `
band = ` + band + `
`
}

func TestLoadFollowScenario(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		wantErr  string
		wantDist int
	}{
		{
			name:     "корректные параметры",
			content:  followConfigBlock("Хозяин", "3", "1", "fake"),
			wantDist: 3,
		},
		{
			name:    "пустое имя хозяина",
			content: followConfigBlock("", "3", "1", "fake"),
			wantErr: "scenario.master",
		},
		{
			name:    "имя хозяина из пробелов",
			content: followConfigBlock("   ", "3", "1", "fake"),
			wantErr: "scenario.master",
		},
		{
			name:    "дистанция меньше 1",
			content: followConfigBlock("Хозяин", "0", "0", "fake"),
			wantErr: "scenario.distance",
		},
		{
			name:    "отрицательный допуск",
			content: followConfigBlock("Хозяин", "3", "-1", "fake"),
			wantErr: "scenario.band",
		},
		{
			name:    "допуск не меньше дистанции",
			content: followConfigBlock("Хозяин", "3", "3", "fake"),
			wantErr: "scenario.band",
		},
		{
			name:    "rom1: имя хозяина длиннее 31 байта",
			content: followConfigBlock(strings.Repeat("а", 32), "3", "1", "rom1"),
			wantErr: "scenario.master",
		},
		{
			name:    "rom1: невыразимый символ в имени хозяина",
			content: followConfigBlock("хо…", "3", "1", "rom1"),
			wantErr: "scenario.master",
		},
		{
			name: "другому сценарию секция не нужна",
			content: `
[bot]
name = "helper-bot"
scenario = "greeter"

[server]
protocol = "fake"
address = "127.0.0.1:7410"
login = "test"
password = "test"
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, tc.content))
			if tc.wantErr != "" {
				if err == nil {
					t.Fatal("ожидалась ошибка проверки сценария")
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("в ошибке нет %q: %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if tc.wantDist != 0 && cfg.Scenario.Distance != tc.wantDist {
				t.Fatalf("distance = %d", cfg.Scenario.Distance)
			}
		})
	}
}

func transportConfig(protocol, transport, address, extra string) string {
	tr := ""
	if transport != "" {
		tr = "transport = \"" + transport + "\"\n"
	}
	return `
[bot]
name = "helper-bot"
scenario = "greeter"

[server]
protocol = "` + protocol + `"
address = "` + address + `"
login = "test"
password = "test"
` + tr + extra
}

func TestLoadRom1Transport(t *testing.T) {
	cases := []struct {
		name             string
		protocol         string
		transport        string
		address          string
		extra            string
		wantErr          string
		wantTransport    string
		wantSession      string
		wantBridge       string
	}{
		{
			name:          "старый конфиг без транспорта",
			protocol:      "rom1",
			address:       "127.0.0.1:16415",
			wantTransport: "tcp",
		},
		{
			name:      "неизвестный транспорт",
			protocol:  "rom1",
			transport: "ipx",
			address:   "127.0.0.1:16415",
			wantErr:   "server.transport",
		},
		{
			name:          "fake игнорирует транспорт",
			protocol:      "fake",
			transport:     "ipx",
			address:       "не адрес",
			wantTransport: "ipx",
		},
		{
			name:          "корректный адрес tcp",
			protocol:      "rom1",
			transport:     "tcp",
			address:       "127.0.0.1:16415",
			wantTransport: "tcp",
		},
		{
			name:      "адрес tcp без порта",
			protocol:  "rom1",
			transport: "tcp",
			address:   "127.0.0.1",
			wantErr:   "server.address",
		},
		{
			name:          "корректный адрес directplay",
			protocol:      "rom1",
			transport:     "directplay",
			address:       "127.0.0.1",
			extra:         "session = \"Игра\"\nbridge = \"C:\\\\tmp\\\\rom-dp-bridge.exe\"\n",
			wantTransport: "directplay",
			wantSession:   "Игра",
			wantBridge:    "C:\\tmp\\rom-dp-bridge.exe",
		},
		{
			name:      "адрес directplay с портом",
			protocol:  "rom1",
			transport: "directplay",
			address:   "127.0.0.1:16415",
			wantErr:   "server.address",
		},
		{
			name:          "пустой bridge допустим",
			protocol:      "rom1",
			transport:     "directplay",
			address:       "127.0.0.1",
			wantTransport: "directplay",
			wantBridge:    "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Load(writeConfig(t, transportConfig(tc.protocol, tc.transport, tc.address, tc.extra)))
			if tc.wantErr != "" {
				if err == nil {
					t.Fatal("ожидалась ошибка проверки транспорта")
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("в ошибке нет %q: %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Server.Transport != tc.wantTransport {
				t.Fatalf("transport = %q, ожидался %q", cfg.Server.Transport, tc.wantTransport)
			}
			if cfg.Server.Session != tc.wantSession || cfg.Server.Bridge != tc.wantBridge {
				t.Fatalf("session=%q bridge=%q", cfg.Server.Session, cfg.Server.Bridge)
			}
		})
	}
}
