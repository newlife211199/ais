package ais

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

type discoveredAI struct {
	Name, Kind, Path string
	Linkable         bool
}

type discoveredAccount struct {
	Provider      string
	SuggestedName string
	DataDir       string
	Source        string
	PermissionOK  bool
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
func (a *app) discoveredAccounts() []discoveredAccount {
	self, _ := os.Executable()
	return discoverAccounts(a.home, envValue(a.env, "PATH"), self)
}
func (a *app) registeredAccountPaths(st state) map[string]string {
	out := map[string]string{}
	for _, prof := range st.Profiles {
		root, err := a.s.profileRoot(prof)
		if err != nil {
			continue
		}
		effective := root
		switch prof.Provider {
		case "agy":
			if data, _, err := agyDataRoot(root, a.home); err == nil {
				effective = data
			}
		case "codex":
			if data, _, err := codexDataRoot(root, a.s.root); err == nil {
				effective = data
			}
		}
		out[prof.Provider+"\x00"+canonicalDir(effective)] = prof.Name
	}
	return out
}
func (a *app) unlinkedAccounts(st state, provider string) []discoveredAccount {
	regPaths := a.registeredAccountPaths(st)
	var out []discoveredAccount
	for _, acc := range a.discoveredAccounts() {
		if provider != "" && acc.Provider != provider {
			continue
		}
		if _, exists := regPaths[acc.Provider+"\x00"+canonicalDir(acc.DataDir)]; !exists {
			out = append(out, acc)
		}
	}
	return out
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
	accounts := a.discoveredAccounts()
	if len(accounts) > 0 {
		regPaths := a.registeredAccountPaths(st)
		if _, err := fmt.Fprintf(a.out, "Discovered accounts (%d):\n", len(accounts)); err != nil {
			return err
		}
		for _, acc := range accounts {
			status := "existing account; ais add " + acc.Provider + " " + acc.SuggestedName + " --from " + acc.DataDir
			if regName, ok := regPaths[acc.Provider+"\x00"+canonicalDir(acc.DataDir)]; ok {
				status = "AIS profile registered as " + regName
			}
			if !acc.PermissionOK {
				status += "; chmod 700 recommended"
			}
			if _, err := fmt.Fprintf(a.out, "  %-6s %-17s [%s] %s\n", acc.Provider, acc.SuggestedName, status, acc.DataDir); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *app) printInstalledSummary() error {
	_, err := fmt.Fprintf(a.out, "Detected AI: %d known installations. Details: ais doctor.\n", len(a.installed()))
	return err
}

func canonicalDir(path string) string {
	cleaned := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return resolved
	}
	return cleaned
}

func normalizeSuggestedName(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastSep := false
	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastSep = false
		case r == '-' || r == '_':
			if b.Len() > 0 && !lastSep {
				b.WriteRune(r)
				lastSep = true
			}
		default:
			if b.Len() > 0 && !lastSep {
				b.WriteByte('-')
				lastSep = true
			}
		}
		if b.Len() >= 48 {
			break
		}
	}
	name := strings.Trim(b.String(), "-_")
	if !validName(name) {
		return "account"
	}
	return name
}

func safeExternalDir(path string, requirePrivate bool) (permOK, ok bool) {
	if !filepath.IsAbs(path) {
		return false, false
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return false, false
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0 {
		return false, false
	}
	permOK = privatePath(path, true) == nil
	if requirePrivate && !permOK {
		return false, false
	}
	return permOK, true
}

func expandHomeRef(home, raw string) string {
	val := strings.TrimSpace(raw)
	val = strings.Trim(val, `"'`)
	switch {
	case val == "~":
		return home
	case strings.HasPrefix(val, "~/"):
		return filepath.Join(home, val[2:])
	case strings.HasPrefix(val, "$HOME/"):
		return filepath.Join(home, val[6:])
	case strings.HasPrefix(val, "${HOME}/"):
		return filepath.Join(home, val[8:])
	default:
		return val
	}
}

func extractShellAssignments(line, key string) []string {
	var values []string
	search := key + "="
	rest := line
	for {
		idx := strings.Index(rest, search)
		if idx < 0 {
			break
		}
		if idx > 0 {
			prev := rest[idx-1]
			if (prev >= 'A' && prev <= 'Z') || (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') || prev == '_' {
				rest = rest[idx+len(search):]
				continue
			}
		}
		after := rest[idx+len(search):]
		val := ""
		advance := len(after)
		if len(after) > 0 && (after[0] == '"' || after[0] == '\'') {
			q := after[0]
			if end := strings.IndexByte(after[1:], q); end >= 0 {
				val = after[1 : 1+end]
				advance = end + 2
			}
		} else {
			end := strings.IndexAny(after, " \t\r\n;'\"")
			if end < 0 {
				val = after
			} else {
				val = after[:end]
				advance = end
			}
		}
		if val != "" {
			values = append(values, val)
		}
		if advance >= len(after) {
			break
		}
		rest = after[advance:]
	}
	return values
}

func parseAliasName(line string) string {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "alias ") {
		return ""
	}
	rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "alias "))
	name, _, ok := strings.Cut(rest, "=")
	if !ok {
		return ""
	}
	return strings.TrimSpace(name)
}

func parseAgyAppDataDir(text string) string {
	for _, flag := range []string{"--app_data_dir=", "--app-data-dir="} {
		idx := strings.Index(text, flag)
		if idx < 0 {
			continue
		}
		after := text[idx+len(flag):]
		end := strings.IndexAny(after, " \t\r\n\"'")
		val := after
		if end >= 0 {
			val = after[:end]
		}
		val = strings.TrimSpace(val)
		if val != "" && val != "." && val != ".." && filepath.Base(val) == val && !strings.ContainsAny(val, `/\`) {
			return val
		}
	}
	return ""
}

func discoverAccounts(home, pathEnv, self string) []discoveredAccount {
	if !filepath.IsAbs(home) {
		return nil
	}
	type candidate struct {
		account  discoveredAccount
		priority int
	}
	found := map[string]candidate{}
	addCandidate := func(provider, suggested, dir, source string, priority int, requirePrivate bool) {
		if !filepath.IsAbs(dir) {
			return
		}
		permOK, ok := safeExternalDir(dir, requirePrivate)
		if !ok {
			return
		}
		credFile := "auth.json"
		if provider == "agy" {
			credFile = "antigravity-oauth-token"
		}
		if privatePath(filepath.Join(dir, credFile), false) != nil {
			return
		}
		key := provider + "\x00" + canonicalDir(dir)
		acc := discoveredAccount{
			Provider:      provider,
			SuggestedName: normalizeSuggestedName(suggested),
			DataDir:       canonicalDir(dir),
			Source:        source,
			PermissionOK:  permOK,
		}
		if existing, exists := found[key]; !exists || priority > existing.priority {
			found[key] = candidate{account: acc, priority: priority}
		}
	}

	// 1. Scan $HOME/.codex* directories.
	if entries, err := os.ReadDir(home); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, ".codex") || !entry.IsDir() {
				continue
			}
			suggested := strings.TrimPrefix(name, ".")
			if name == ".codex" {
				suggested = "codex-default"
			}
			addCandidate("codex", suggested, filepath.Join(home, name), "~/"+name, 1, false)
		}
	}

	// 2. Scan ~/.gemini/* directories for Antigravity file-backed accounts.
	geminiDir := filepath.Join(home, ".gemini")
	if entries, err := os.ReadDir(geminiDir); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if name == "antigravity-cli" || !entry.IsDir() {
				continue
			}
			suggested := name
			if suffix, ok := strings.CutPrefix(name, "antigravity-cli-"); ok && suffix != "" {
				suggested = "agy" + suffix
			}
			addCandidate("agy", suggested, filepath.Join(geminiDir, name), "~/.gemini/"+name, 1, true)
		}
	}

	// 3. Statically scan shell startup files for CODEX_HOME references.
	for _, rcName := range []string{".zshrc", ".bashrc", ".bash_profile", ".zprofile", ".profile"} {
		rcPath := filepath.Join(home, rcName)
		info, err := os.Lstat(rcPath)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Size() > 512<<10 {
			continue
		}
		f, err := os.Open(rcPath)
		if err != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, 512<<10))
		_ = f.Close()
		if readErr != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			aliasName := parseAliasName(trimmed)
			for _, rawVal := range extractShellAssignments(trimmed, "CODEX_HOME") {
				dir := expandHomeRef(home, rawVal)
				if aliasName != "" {
					addCandidate("codex", aliasName, dir, "alias "+aliasName, 2, false)
				} else {
					addCandidate("codex", filepath.Base(dir), dir, "~/"+rcName, 1, false)
				}
			}
		}
	}

	// 4. Scan wrapper scripts on PATH for CODEX_HOME or agy --app_data_dir.
	seenBins := map[string]bool{}
	for _, binDir := range filepath.SplitList(pathEnv) {
		if !filepath.IsAbs(binDir) {
			continue
		}
		entries, err := os.ReadDir(binDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if seenBins[name] {
				continue
			}
			path := filepath.Join(binDir, name)
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
				continue
			}
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil || filepath.Base(resolved) == "ais" || (self != "" && resolved == self) {
				continue
			}
			seenBins[name] = true
			linfo, lerr := os.Lstat(path)
			if lerr != nil || !linfo.Mode().IsRegular() || linfo.Size() > 4096 {
				continue
			}
			b, rerr := os.ReadFile(path)
			if rerr != nil {
				continue
			}
			text := string(b)
			if !strings.HasPrefix(text, "#!") {
				continue
			}
			if strings.Contains(text, "CODEX_HOME=") && strings.Contains(text, "codex") {
				for _, rawVal := range extractShellAssignments(text, "CODEX_HOME") {
					addCandidate("codex", name, expandHomeRef(home, rawVal), "wrapper "+name, 3, false)
				}
			}
			if strings.Contains(text, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1") {
				if rel := parseAgyAppDataDir(text); rel != "" {
					addCandidate("agy", name, filepath.Join(geminiDir, rel), "wrapper "+name, 3, true)
				}
			}
		}
	}

	out := make([]discoveredAccount, 0, len(found))
	for _, item := range found {
		out = append(out, item.account)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider != out[j].Provider {
			return out[i].Provider < out[j].Provider
		}
		if out[i].SuggestedName != out[j].SuggestedName {
			return out[i].SuggestedName < out[j].SuggestedName
		}
		return out[i].DataDir < out[j].DataDir
	})
	return out
}
