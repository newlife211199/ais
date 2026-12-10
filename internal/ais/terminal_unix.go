//go:build darwin || linux

package ais

import (
	"os"
	"syscall"
	"unsafe"
)

func ioctlTermios(fd uintptr, request uintptr, value *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, request, uintptr(unsafe.Pointer(value)))
	if errno != 0 {
		return errno
	}
	return nil
}

func beginMenuRaw(input *os.File) (func() error, error) {
	fd := input.Fd()
	var previous syscall.Termios
	if err := ioctlTermios(fd, menuGetTermios, &previous); err != nil {
		return nil, err
	}
	current := previous
	current.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ISIG
	current.Cc[syscall.VMIN] = 0
	current.Cc[syscall.VTIME] = 1
	if err := ioctlTermios(fd, menuSetTermios, &current); err != nil {
		return nil, err
	}
	return func() error { return ioctlTermios(fd, menuSetTermios, &previous) }, nil
}

func readMenuRaw(input *os.File, buffer []byte) (int, error) {
	return syscall.Read(int(input.Fd()), buffer)
}
