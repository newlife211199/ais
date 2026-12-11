//go:build !darwin && !linux

package core

import (
	"errors"
	"os"
	"syscall"
)

var errPTYUnsupported = errors.New("pty probe is only supported on macOS and Linux")

func openPTY(_, _ uint16) (*os.File, *os.File, error) {
	return nil, nil, errPTYUnsupported
}

func ptyProcAttr() *syscall.SysProcAttr {
	return nil
}

func killProcessGroup(_ int) {}
