// Package ais implements local account selection without proxying native clients.
package ais

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Version is set by release builds.
var Version = "0.1.0-dev"

// Main runs AIS, or replaces a provider shim with its native CLI.
func Main() int {
	args := os.Args[1:]
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if !knownProvider(name) && len(args) == 1 && (args[0] == "--version" || args[0] == "--help" || args[0] == "-h") {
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
	root := os.Getenv("AIS_HOME")
	if root == "" {
		root = filepath.Join(home, ".ais")
	}
	// When integration exists but no AIS data has ever been created, passthrough
	// should not create user state or alter native startup.
	if knownProvider(name) {
		if _, e := os.Lstat(root); os.IsNotExist(e) {
			return passthrough(name, os.Environ())
		}
	}
	s, err := openStore(root)
	if err != nil {
		return report(err)
	}
	if knownProvider(name) {
		return launch(s, name)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	a := &app{s: s, home: home, env: os.Environ(), in: os.Stdin, out: os.Stdout, errOut: os.Stderr}
	a.login = func(ctx context.Context, p adapter, root string, env []string) error {
		self, e := os.Executable()
		if e != nil {
			return e
		}
		native, e := findNative(p.id, os.Getenv("PATH"), self)
		if e != nil {
			return e
		}
		return p.authenticate(ctx, native, env, os.Stdin, os.Stdout, os.Stderr)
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
	native, err := findNative(name, os.Getenv("PATH"), self)
	if err != nil {
		return report(err)
	}
	return report(execNative(native, os.Args[1:], env))
}
func launch(s *store, name string) int {
	st, err := s.read()
	if err != nil {
		return report(err)
	}
	p, err := adapterFor(name)
	if err != nil {
		return report(err)
	}
	// A native session may launch another native CLI after the global selection
	// changes. Its inherited managed root pins it to the same account, including
	// retained roots after re-login or logical removal.
	root, err := s.inheritedRoot(name, os.Getenv(p.envKey))
	if err != nil {
		return report(err)
	}
	if root == "" {
		selected := st.Active[name]
		if selected == "" {
			return passthrough(name, os.Environ())
		}
		if err = p.supported(); err != nil {
			return report(err)
		}
		profile, ok := st.find(name, selected)
		if !ok {
			return report(fmt.Errorf("selected profile missing"))
		}
		root, err = s.profileRoot(profile)
		if err != nil {
			return report(err)
		}
		if name == "codex" {
			root, _, err = codexDataRoot(root, s.root)
			if err != nil {
				return report(err)
			}
		}
	}
	if err := p.checkSettings(root); err != nil {
		return report(err)
	}
	env, err := p.environment(os.Environ(), root)
	if err != nil {
		return report(err)
	}
	if name == "agy" {
		self, err := os.Executable()
		if err != nil {
			return report(err)
		}
		native, err := findNative(name, os.Getenv("PATH"), self)
		if err != nil {
			return report(err)
		}
		if err := p.checkVersion(context.Background(), native); err != nil {
			return report(err)
		}
		credential, err := p.credentialPath(root, env)
		if err != nil || privatePath(credential, false) != nil {
			return report(fmt.Errorf("antigravity profile credential unavailable or unsafe; run ais login agy <name>"))
		}
		if filepath.Dir(credential) != root {
			if err := p.checkSettings(filepath.Dir(credential)); err != nil {
				return report(err)
			}
		}
		args, err := p.nativeArgs(root, env, os.Args[1:])
		if err != nil {
			return report(err)
		}
		return report(execNative(native, args, env))
	}
	// Other native startup paths remain fast.
	return passthrough(name, env)
}
func lockContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 5*time.Second)
}
