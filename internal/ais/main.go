// Package ais implements the AIS CLI and process-replacing provider shims.
package ais

import (
	"ais/core"
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

// Version is set by release builds.
var Version = "0.1.0-dev"

// Main runs AIS, or replaces a provider shim with its native CLI.
func Main() int {
	core.Version = Version
	args := os.Args[1:]
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if !core.KnownProvider(name) && len(args) == 1 && (args[0] == "--version" || args[0] == "--help" || args[0] == "-h") {
		if args[0] == "--version" {
			fmt.Println("ais", Version)
		} else {
			fmt.Print(help)
		}
		return 0
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return report(err)
	}
	root := core.DefaultAISRoot(home, os.Environ())
	// When integration exists but no AIS data has ever been created, passthrough
	// should not create user state or alter native startup.
	if core.KnownProvider(name) {
		if _, e := os.Lstat(root); os.IsNotExist(e) {
			return passthrough(name, os.Environ())
		}
	}
	s, err := core.OpenStore(root)
	if err != nil {
		return report(err)
	}
	if core.KnownProvider(name) {
		return launch(s, name)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	self, _ := os.Executable()
	a := &app{s: s, home: home, env: os.Environ(), self: self, in: os.Stdin, out: os.Stdout, errOut: os.Stderr}
	a.login = func(ctx context.Context, p core.Adapter, root string, env []string) error {
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		native, e := core.FindNative(p.ID, os.Getenv("PATH"), exe)
		if e != nil {
			return e
		}
		return p.Authenticate(ctx, native, env, os.Stdin, os.Stdout, os.Stderr)
	}
	a.launch = func(ctx context.Context, provider, profileName string) error {
		return core.ExecProvider(ctx, s, provider, profileName, nil, os.Environ(), false)
	}
	a.runExec = func(ctx context.Context, provider, profileName string, passArgs []string) error {
		return core.ExecProvider(ctx, s, provider, profileName, passArgs, os.Environ(), false)
	}
	if err := a.run(ctx, args); err != nil {
		return report(err)
	}
	return 0
}

func report(err error) int { fmt.Fprintln(os.Stderr, "ais:", err); return 1 }

func passthrough(name string, env []string) int {
	self, err := os.Executable()
	if err != nil {
		return report(err)
	}
	native, err := core.FindNative(name, os.Getenv("PATH"), self)
	if err != nil {
		return report(err)
	}
	return report(core.ExecNative(native, os.Args[1:], env))
}

func launch(s *core.Store, name string) int {
	if err := core.ExecProvider(context.Background(), s, name, "", os.Args[1:], os.Environ(), true); err != nil {
		return report(err)
	}
	return 0
}
