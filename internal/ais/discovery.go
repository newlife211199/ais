package ais

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type discoveredAI struct {
	Name, Kind, Path string
	Linkable         bool
}

var agySlotPattern = regexp.MustCompile(`^agy([2-9]|[1-9][0-9]+)$`)
var cliNames = map[string]bool{"codex": true, "claude": true, "agy": true, "gemini": true, "cursor": true, "cursor-agent": true, "opencode": true, "ollama": true, "aider": true, "amp": true, "goose": true, "crush": true, "qwen": true, "kimi": true, "windsurf": true, "droid": true}
var appNames = map[string]bool{"Antigravity.app": true, "Antigravity IDE.app": true, "Claude.app": true, "ChatGPT.app": true, "Cursor.app": true, "Ollama.app": true, "Windsurf.app": true, "Codex.app": true}

func scanInstalled(home, pathEnv, self string) []discoveredAI {
	out := []discoveredAI{}
	seen := map[string]bool{}
	nativeAgy := ""
	for _, dir := range filepath.SplitList(pathEnv) {
		if !filepath.IsAbs(dir) {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if !cliNames[name] && !agySlotPattern.MatchString(name) {
				continue
			}
			if seen[name] {
				continue
			}
			path := filepath.Join(dir, name)
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
				continue
			}
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil || filepath.Base(resolved) == "ais" || (self != "" && resolved == self) {
				continue
			}
			seen[name] = true
			out = append(out, discoveredAI{Name: name, Kind: "cli", Path: path})
			if name == "agy" && nativeAgy == "" {
				nativeAgy = path
			}
		}
	}
	for i := range out {
		if !agySlotPattern.MatchString(out[i].Name) {
			continue
		}
		slot := out[i].Name
		if nativeAgy != "" && validAgyWrapper(out[i].Path, nativeAgy, slot) {
			data := filepath.Join(home, ".gemini", "antigravity-cli-"+strings.TrimPrefix(slot, "agy"))
			if privatePath(data, true) == nil && privatePath(filepath.Join(data, "antigravity-oauth-token"), false) == nil {
				out[i].Linkable = true
			}
		}
	}
	for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if !appNames[name] {
				continue
			}
			path := filepath.Join(dir, name)
			if !entry.IsDir() || seen["app:"+name] {
				continue
			}
			seen["app:"+name] = true
			out = append(out, discoveredAI{Name: name, Kind: "app", Path: path})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out
}
func hasDiscovered(found []discoveredAI, name string) bool {
	for _, x := range found {
		if x.Name == name {
			return true
		}
	}
	return false
}
func canLinkAgySlot(found []discoveredAI, name string) bool {
	for _, x := range found {
		if x.Name == name {
			return x.Linkable
		}
	}
	return false
}
func validAgyWrapper(path, native, slot string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 3 || (lines[0] != "#!/usr/bin/env zsh" && lines[0] != "#!/bin/sh") || lines[1] != "export AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1" {
		return false
	}
	return lines[2] == "exec "+native+" --app_data_dir=antigravity-cli-"+strings.TrimPrefix(slot, "agy")+" \"$@\""
}

func (a *app) installed() []discoveredAI {
	self, _ := os.Executable()
	return scanInstalled(a.home, envValue(a.env, "PATH"), self)
}
func (a *app) printInstalled() error {
	found := a.installed()
	st, err := a.s.read()
	if err != nil {
		return err
	}
	registered := map[string]bool{}
	for _, profile := range st.Profiles {
		if profile.Provider != "agy" {
			continue
		}
		registered[profile.Name] = true
		if root, err := a.s.profileRoot(profile); err == nil {
			if _, linkedDir, err := agyDataRoot(root, a.home); err == nil && linkedDir != "" {
				registered["agy"+strings.TrimPrefix(linkedDir, "antigravity-cli-")] = true
			}
		}
	}
	if _, err := fmt.Fprintf(a.out, "Installed AI detected (%d; PATH and Applications):\n", len(found)); err != nil {
		return err
	}
	for _, item := range found {
		status := "installed"
		if item.Linkable && registered[item.Name] {
			status = "AIS profile registered"
		} else if item.Linkable {
			status = "existing account; ais add agy " + item.Name
		}
		if _, err := fmt.Fprintf(a.out, "  %-3s %-17s [%s] %s\n", item.Kind, item.Name, status, item.Path); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) printInstalledSummary() error {
	_, err := fmt.Fprintf(a.out, "Detected AI: %d known installations. Details: ais doctor.\n", len(a.installed()))
	return err
}
