//go:build windows

package core

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var lockFileEx = kernel32.NewProc("LockFileEx")
var moveFileEx = kernel32.NewProc("MoveFileExW")

func TakeLock(ctx context.Context, path string) (func(), error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e := PrivatePath(path, false); e != nil {
		_ = f.Close() // preserve the primary error; no pending successful write
		return nil, e
	}
	for {
		var ov syscall.Overlapped
		r, _, err := lockFileEx.Call(f.Fd(), 3, 0, 1, 0, uintptr(unsafe.Pointer(&ov)))
		if r != 0 {
			return func() { _ = f.Close() }, nil // kernel releases lock on close
		}
		if err != syscall.Errno(33) {
			_ = f.Close() // preserve the primary error; no pending successful write
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = f.Close() // preserve the primary error; no pending successful write
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func ReplaceFile(from, to string) error {
	a, e := syscall.UTF16PtrFromString(from)
	if e != nil {
		return e
	}
	b, e := syscall.UTF16PtrFromString(to)
	if e != nil {
		return e
	}
	r, _, err := moveFileEx.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), 9)
	if r == 0 {
		return err
	}
	return nil
}

func SyncDir(string) error { return nil }

func ExecNative(path string, args, env []string) error {
	c := exec.Command(path, args...)
	c.Env = env
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	err := c.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		os.Exit(ee.ExitCode())
	}
	if err == nil {
		os.Exit(0)
	}
	return err
}
