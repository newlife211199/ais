//go:build !darwin && !linux

package ais

import (
	"errors"
	"os"
)

func beginMenuRaw(*os.File) (func() error, error) {
	return nil, errors.New("terminal key input is unavailable on this platform")
}

func readMenuRaw(*os.File, []byte) (int, error) {
	return 0, errors.New("terminal key input is unavailable on this platform")
}

func terminalSize(any) (int, int) {
	return 0, 0
}
