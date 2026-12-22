//go:build !(windows && 386)

// Package directplay — заглушка для платформ без 32-битного COM DirectPlay.
package directplay

import (
	"errors"

	"rom-bot/internal/dpbridge"
)

// Open возвращает ошибку: DirectPlay доступен только в 32-битной сборке Windows.
func Open() (dpbridge.DirectPlayAPI, error) {
	return nil, errors.New("directplay: DirectPlay поддерживается только 32-битной сборкой Windows (GOARCH=386)")
}
