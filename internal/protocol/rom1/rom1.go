// Package rom1 — адаптер оригинального сетевого протокола ROM.EXE.
//
// Слои внутри пакета: transport (TCP + кадрирование), codec (поток пакетов),
// charset (шрифтовая кодировка строк), session (вход, мир, события, чат).
package rom1

import (
	"log/slog"

	"rom-bot/internal/game"
	"rom-bot/internal/protocol"
	"rom-bot/internal/protocol/rom1/session"
)

const name = "rom1"

func init() { protocol.Register(name, New) }

// New создаёт клиент протокола rom1.
func New(cfg game.Config, log *slog.Logger) (game.Client, error) {
	return session.New(cfg, log), nil
}
