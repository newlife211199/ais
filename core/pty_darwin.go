//go:build darwin

package core

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	tiocptygrant = 0x20007454
	tiocptygname = 0x40807453
	tiocptyunlk  = 0x20007452
	tiocswinsz   = 0x80087467
)

type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

func openPTY(rows, cols uint16) (master *os.File, slave *os.File, err error) {
	mfd, err := syscall.Open("/dev/ptmx", syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	cleanupMaster := true
	defer func() {
		if cleanupMaster {
			_ = syscall.Close(mfd)
		}
	}()

	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(mfd), uintptr(tiocptygrant), 0); errno != 0 {
		return nil, nil, errno
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(mfd), uintptr(tiocptyunlk), 0); errno != 0 {
		return nil, nil, errno
	}

	var nameBuf [128]byte
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(mfd), uintptr(tiocptygname), uintptr(unsafe.Pointer(&nameBuf[0]))); errno != 0 {
		return nil, nil, errno
	}
	slaveName := cStringBytes(nameBuf[:])
	if slaveName == "" {
		return nil, nil, fmt.Errorf("empty pty slave name")
	}

	ws := winsize{Row: rows, Col: cols}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, uintptr(mfd), uintptr(tiocswinsz), uintptr(unsafe.Pointer(&ws)))

	sfd, err := syscall.Open(slaveName, syscall.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}

	cleanupMaster = false
	return os.NewFile(uintptr(mfd), "/dev/ptmx"), os.NewFile(uintptr(sfd), slaveName), nil
}

func ptyProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}
}

func killProcessGroup(pid int) {
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

func cStringBytes(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}
