//go:build darwin || linux

package core

import (
	"context"
	"fmt"
	"os"
	"syscall"
	"time"
)

func TakeLock(ctx context.Context, path string) (func(), error) {
	fd, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	if err := PrivatePath(path, false); err != nil {
		_ = f.Close() // preserve the primary error; no pending successful write
		return nil, err
	}
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = f.Close() }, nil // kernel releases lock on close
		}
		if err != syscall.EWOULDBLOCK && err != syscall.EAGAIN {
			_ = f.Close() // preserve the primary error; no pending successful write
			return nil, err
		}
		select {
		case <-ctx.Done():
			_ = f.Close() // preserve the primary error; no pending successful write
			return nil, fmt.Errorf("state is busy: %w", ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func ReplaceFile(from, to string) error { return os.Rename(from, to) }

func SyncDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer func() { _ = f.Close() }() // read/lock cleanup; no buffered writes
	return f.Sync()
}

func ExecNative(path string, args, env []string) error {
	return syscall.Exec(path, append([]string{path}, args...), env)
}
