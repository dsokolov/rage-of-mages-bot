// Package rom1 — адаптер оригинального сетевого протокола ROM.EXE.
//
// Пока это заглушка: протокол восстанавливается на стенде
// (выделенный сервер + клиент через прокси-логгер, см. DESIGN.md, решение 8).
// Планируемые слои внутри пакета: transport (TCP), codec (пакеты),
// session (лобби, вход в игру, ходы, чат).
package rom1

import (
	"context"
	"errors"
	"log/slog"

	"rom-bot/internal/game"
	"rom-bot/internal/protocol"
)

const name = "rom1"

func init() { protocol.Register(name, New) }

// ErrNotImplemented возвращается, пока клиент протокола не восстановлен.
var ErrNotImplemented = errors.New("rom1: клиент оригинального протокола ещё не реализован — см. стенд и реверс в DESIGN.md")

type Client struct {
	cfg game.Config
	log *slog.Logger
}

func New(cfg game.Config, log *slog.Logger) (game.Client, error) {
	return &Client{cfg: cfg, log: log}, nil
}

func (c *Client) Connect(context.Context) error                  { return ErrNotImplemented }
func (c *Client) Games(context.Context) ([]game.GameInfo, error) { return nil, ErrNotImplemented }
func (c *Client) Join(context.Context, string) error             { return ErrNotImplemented }
func (c *Client) Send(context.Context, game.Action) error        { return ErrNotImplemented }
func (c *Client) Events() <-chan game.Event                      { return nil }
func (c *Client) Close() error                                   { return nil }
