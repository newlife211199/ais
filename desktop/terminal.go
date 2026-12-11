package main

import (
	"ais/core"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type terminalLaunchSpec struct {
	title   string
	native  string
	args    []string
	exports map[string]string
	unsets  []string
}

func resolveTerminalLaunchSpec(svc *core.Service, target, action, profileName string) (terminalLaunchSpec, error) {
	switch target {
	case "cursor":
		native, err := core.FindNative("cursor-agent", core.EnvValue(svc.Env, "PATH"), svc.Self)
		if err != nil {
			return terminalLaunchSpec{}, errors.New("cursor-agent CLI not found on PATH")
		}
		var args []string
		var title string
		switch action {
		case "login":
			args = []string{"login"}
			title = "AIS · Cursor Login (cursor-agent login)"
		case "logout":
			args = []string{"logout"}
			title = "AIS · Cursor Logout (cursor-agent logout)"
		case "run":
			args = nil
			title = "AIS · Cursor Agent"
		default:
			return terminalLaunchSpec{}, errors.New("unsupported Cursor terminal action")
		}
		return terminalLaunchSpec{title: title, native: native, args: args}, nil

	case "opencode":
		env, err := svc.ResolveProfileEnv("opencode", profileName)
		if err != nil {
			return terminalLaunchSpec{}, err
		}
		return resolveOpenCodeLaunchSpec(env, svc.Self, action, profileName)

	case "codex", "claude", "agy":
		if action != "run" {
			return terminalLaunchSpec{}, errors.New("unsupported terminal action")
		}
		return resolveCoreLaunchSpec(svc, target, profileName)

	default:
		return terminalLaunchSpec{}, errors.New("unsupported terminal target")
	}
}

func resolveCoreLaunchSpec(svc *core.Service, provider, profileName string) (terminalLaunchSpec, error) {
	p, err := core.AdapterFor(provider)
	if err != nil {
		return terminalLaunchSpec{}, err
	}
	if err := p.Supported(); err != nil {
		return terminalLaunchSpec{}, err
	}
	env, err := svc.ResolveProfileEnv(provider, profileName)
	if err != nil {
		return terminalLaunchSpec{}, err
	}
	native, err := core.FindNative(provider, core.EnvValue(env, "PATH"), svc.Self)
	if err != nil {
		return terminalLaunchSpec{}, err
	}
	label := profileName
	if label == "" || label == "default" {
		label = "default"
	}
	exports := map[string]string{}
	if pathVal := core.EnvValue(env, "PATH"); pathVal != "" {
		exports["PATH"] = pathVal
	}
	var unsets []string
	var args []string
	if label == "default" {
		unsets = append(unsets, p.EnvKey)
		if provider == "agy" {
			unsets = append(unsets, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE")
		}
	} else {
		root := core.EnvValue(env, p.EnvKey)
		if root != "" {
			exports[p.EnvKey] = root
		}
		if provider == "agy" {
			verCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err := p.CheckVersion(verCtx, native)
			cancel()
			if err != nil {
				return terminalLaunchSpec{}, err
			}
			for _, k := range []string{"AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE"} {
				if v := core.EnvValue(env, k); v != "" {
					exports[k] = v
				}
			}
			nativeArgs, argErr := p.NativeArgs(root, env, nil)
			if argErr != nil {
				return terminalLaunchSpec{}, argErr
			}
			args = nativeArgs
		}
	}
	return terminalLaunchSpec{
		title:   fmt.Sprintf("AIS · %s (%s)", core.ProviderTitle(provider), label),
		native:  native,
		args:    args,
		exports: exports,
		unsets:  unsets,
	}, nil
}

func resolveOpenCodeLaunchSpec(env []string, self, action, profileName string) (terminalLaunchSpec, error) {
	native, err := core.FindNative("opencode", core.EnvValue(env, "PATH"), self)
	if err != nil {
		return terminalLaunchSpec{}, errors.New("opencode CLI not found on PATH")
	}
	var args []string
	var suffix string
	switch action {
	case "auth-login":
		args = []string{"auth", "login", "--standalone"}
		suffix = "opencode auth login"
	case "auth-switch":
		args = []string{"auth", "switch", "--standalone"}
		suffix = "opencode auth switch"
	case "run":
		args = nil
		suffix = "opencode"
	default:
		return terminalLaunchSpec{}, errors.New("unsupported OpenCode terminal action")
	}
	label := profileName
	if label == "" || label == "default" {
		label = "default"
	}
	exports := map[string]string{}
	for _, k := range []string{"PATH", "AIS_OPENCODE_PROFILE_ROOT", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "OPENCODE_DISABLE_AUTOUPDATE"} {
		if v := core.EnvValue(env, k); v != "" {
			exports[k] = v
		}
	}
	return terminalLaunchSpec{
		title:   fmt.Sprintf("AIS · OpenCode (%s) — %s", label, suffix),
		native:  native,
		args:    args,
		exports: exports,
	}, nil
}

func writeCommandLauncherScript(spec terminalLaunchSpec) (string, error) {
	dir, err := os.MkdirTemp("", "ais-term-*")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	scriptPath := filepath.Join(dir, "launch.command")
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("set -u\n")
	b.WriteString("rm -rf -- " + shellSingleQuote(dir) + "\n")
	b.WriteString("printf '%s\\n\\n' " + shellSingleQuote(spec.title) + "\n")
	for _, u := range spec.unsets {
		b.WriteString("unset " + u + "\n")
	}
	keys := make([]string, 0, len(spec.exports))
	for k := range spec.exports {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := spec.exports[k]; v != "" {
			b.WriteString("export " + k + "=" + shellSingleQuote(v) + "\n")
		}
	}
	b.WriteString("exec " + shellSingleQuote(spec.native))
	for _, arg := range spec.args {
		b.WriteByte(' ')
		b.WriteString(shellSingleQuote(arg))
	}
	b.WriteByte('\n')

	if err := os.WriteFile(scriptPath, []byte(b.String()), 0700); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return scriptPath, nil
}

func launchCommandInSystemTerminal(spec terminalLaunchSpec) error {
	if runtime.GOOS != "darwin" {
		return errors.New("direct terminal launcher is currently supported on macOS; copy the CLI command instead")
	}
	scriptPath, err := writeCommandLauncherScript(spec)
	if err != nil {
		return err
	}
	cmd := exec.Command("open", "-a", "Terminal", scriptPath)
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(filepath.Dir(scriptPath))
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
