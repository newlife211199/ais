package ais

import (
	"ais/core"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

func (a *app) workingDir() string {
	if a.cwd != "" {
		return a.cwd
	}
	cwd, _ := os.Getwd()
	return cwd
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (a *app) runCommand(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: ais run <provider> <profile> [-- <args...>]")
	}
	provider, profile := args[0], args[1]
	if !core.KnownProvider(provider) {
		return errors.New("unknown provider; use codex, claude, agy or opencode")
	}
	if profile != "default" && !core.ValidName(profile) {
		return errors.New("invalid profile name")
	}
	passArgs := args[2:]
	if len(passArgs) > 0 && passArgs[0] == "--" {
		passArgs = passArgs[1:]
	}
	if profile != "default" {
		st, err := a.s.Read()
		if err != nil {
			return err
		}
		if _, ok := st.Find(provider, profile); !ok {
			return fmt.Errorf("profile %s / %s not found; run ais add", provider, profile)
		}
	}
	if a.runExec != nil {
		return a.runExec(ctx, provider, profile, passArgs)
	}
	return core.ExecProvider(ctx, a.s, provider, profile, passArgs, a.env, false)
}

func (a *app) envCommand(args []string) error {
	var provider, profile string
	asJSON := false
	for _, arg := range args {
		if arg == "--json" {
			asJSON = true
			continue
		}
		if provider == "" {
			provider = arg
			continue
		}
		if profile == "" {
			profile = arg
			continue
		}
		return errors.New("usage: ais env <provider> [profile] [--json]")
	}
	if !core.KnownProvider(provider) {
		return errors.New("usage: ais env <provider> [profile] [--json]")
	}
	source := "explicit"
	if profile == "" {
		var err error
		profile, source, err = a.svc().ResolveEffectiveSelection(provider, a.workingDir())
		if err != nil {
			return err
		}
	} else if profile != "default" && !core.ValidName(profile) {
		return errors.New("invalid profile name")
	}

	p, err := core.AdapterFor(provider)
	if err != nil {
		return err
	}
	exports := map[string]string{}
	var unsets []string
	if profile == "default" {
		unsets = append(unsets, p.EnvKey)
		switch provider {
		case "agy":
			unsets = append(unsets, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE")
		case "opencode":
			unsets = append(unsets, "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "OPENCODE_DISABLE_AUTOUPDATE")
		}
	} else {
		resolvedEnv, err := a.svc().ResolveProfileEnv(provider, profile)
		if err != nil {
			return err
		}
		var keys []string
		switch provider {
		case "opencode":
			keys = []string{"AIS_OPENCODE_PROFILE_ROOT", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "OPENCODE_DISABLE_AUTOUPDATE"}
		case "agy":
			keys = []string{p.EnvKey, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE"}
		default:
			keys = []string{p.EnvKey}
		}
		for _, k := range keys {
			if v := core.EnvValue(resolvedEnv, k); v != "" {
				exports[k] = v
			}
		}
	}

	if asJSON {
		return writeJSON(a, map[string]any{
			"provider": provider,
			"profile":  profile,
			"source":   source,
			"exports":  exports,
			"unsets":   unsets,
		})
	}
	for _, u := range unsets {
		if _, err := fmt.Fprintf(a.out, "unset %s\n", u); err != nil {
			return err
		}
	}
	orderedKeys := []string{p.EnvKey, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE", "AGY_CLI_DISABLE_AUTO_UPDATE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "OPENCODE_DISABLE_AUTOUPDATE"}
	for _, k := range orderedKeys {
		if v, ok := exports[k]; ok {
			if _, err := fmt.Fprintf(a.out, "export %s=%s\n", k, shellSingleQuote(v)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *app) pinCommand(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: ais pin <provider> <profile>")
	}
	provider, profile := args[0], args[1]
	if !core.KnownProvider(provider) {
		return errors.New("unknown provider; use codex, claude, agy or opencode")
	}
	if profile != "default" && !core.ValidName(profile) {
		return errors.New("invalid profile name")
	}
	if profile != "default" {
		st, err := a.s.Read()
		if err != nil {
			return err
		}
		if _, ok := st.Find(provider, profile); !ok {
			return fmt.Errorf("profile %s / %s not found; run ais add", provider, profile)
		}
	}
	cwd := a.workingDir()
	if err := core.WriteProjectPin(cwd, provider, profile); err != nil {
		return err
	}
	_, err := fmt.Fprintf(a.out, "Pinned %s = %s in %s/.aisrc.\n", provider, profile, cwd)
	return err
}

func (a *app) unpinCommand(args []string) error {
	if len(args) != 1 || !core.KnownProvider(args[0]) {
		return errors.New("usage: ais unpin <provider>")
	}
	cwd := a.workingDir()
	if err := core.RemoveProjectPin(cwd, args[0]); err != nil {
		return err
	}
	_, err := fmt.Fprintf(a.out, "Unpinned %s from %s/.aisrc.\n", args[0], cwd)
	return err
}
