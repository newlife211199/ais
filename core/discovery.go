package core

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

type DiscoveredAI struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Linkable bool   `json:"linkable"`
}

type DiscoveredAccount struct {
	Provider      string `json:"provider"`
	SuggestedName string `json:"suggestedName"`
	DataDir       string `json:"dataDir"`
	Source        string `json:"source"`
	Email         string `json:"email"`
	PermissionOK  bool   `json:"permissionOk"`
}

var AgySlotPattern = regexp.MustCompile(`^agy([2-9]|[1-9][0-9]+)$`)
var cliNames = map[string]bool{
	"codex": true, "claude": true, "agy": true,
	"gemini": true, "cursor": true, "cursor-agent": true, "opencode": true, "ollama": true,
	"aider": true, "amp": true, "goose": true, "crush": true, "qwen": true, "kimi": true,
	"windsurf": true, "droid": true, "copilot": true, "kiro": true, "kiro-cli": true,
	"trae": true, "cline": true, "roo": true, "zed": true,
}
var appNames = map[string]bool{
	"Antigravity.app": true, "Antigravity IDE.app": true, "Claude.app": true, "ChatGPT.app": true, "Codex.app": true,
	"Cursor.app": true, "OpenCode.app": true, "Ollama.app": true, "Windsurf.app": true,
	"Kiro.app": true, "Trae.app": true, "Zed.app": true, "Goose.app": true,
}

func ScanInstalled(home, pathEnv, self string) []DiscoveredAI {
	out := []DiscoveredAI{}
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
			if !cliNames[name] && !AgySlotPattern.MatchString(name) {
				continue
			}
			if seen[name] {
				continue
			}
			path := filepath.Join(dir, name)
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
				continue
			}
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil || filepath.Base(resolved) == "ais" || (self != "" && resolved == self) {
				continue
			}
			seen[name] = true
			out = append(out, DiscoveredAI{Name: name, Kind: "cli", Path: path})
			if name == "agy" && nativeAgy == "" {
				nativeAgy = path
			}
		}
	}
	for i := range out {
		if !AgySlotPattern.MatchString(out[i].Name) {
			continue
		}
		slot := out[i].Name
		if nativeAgy != "" && ValidAgyWrapper(out[i].Path, nativeAgy, slot) {
			data := filepath.Join(home, ".gemini", "antigravity-cli-"+strings.TrimPrefix(slot, "agy"))
			if PrivatePath(data, true) == nil && PrivatePath(filepath.Join(data, "antigravity-oauth-token"), false) == nil {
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
			out = append(out, DiscoveredAI{Name: name, Kind: "app", Path: path})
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

func HasDiscovered(found []DiscoveredAI, name string) bool {
	for _, x := range found {
		if x.Name == name {
			return true
		}
	}
	return false
}

func CanLinkAgySlot(found []DiscoveredAI, name string) bool {
	for _, x := range found {
		if x.Name == name {
			return x.Linkable
		}
	}
	return false
}

func ValidAgyWrapper(path, native, slot string) bool {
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

func CanonicalDir(path string) string {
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
	if !ValidName(name) {
		return "account"
	}
	return name
}

func SafeExternalDir(path string, requirePrivate bool) (permOK, ok bool) {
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
	permOK = PrivatePath(path, true) == nil
	if requirePrivate && !permOK {
		return false, false
	}
	return permOK, true
}

func ExpandHomeRef(home, raw string) string {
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

func DiscoverAccounts(home, pathEnv, self string) []DiscoveredAccount {
	if !filepath.IsAbs(home) {
		return nil
	}
	type candidate struct {
		account  DiscoveredAccount
		priority int
	}
	found := map[string]candidate{}
	addCandidate := func(provider, suggested, dir, source string, priority int, requirePrivate bool) {
		if !filepath.IsAbs(dir) {
			return
		}
		permOK, ok := SafeExternalDir(dir, requirePrivate)
		if !ok {
			return
		}
		switch provider {
		case "claude":
			if !hasClaudeCredentialEvidence(dir) {
				return
			}
		case "agy":
			if PrivatePath(filepath.Join(dir, "antigravity-oauth-token"), false) != nil {
				return
			}
		default:
			if PrivatePath(filepath.Join(dir, "auth.json"), false) != nil {
				return
			}
		}
		key := provider + "\x00" + CanonicalDir(dir)
		canon := CanonicalDir(dir)
		acc := DiscoveredAccount{
			Provider:      provider,
			SuggestedName: normalizeSuggestedName(suggested),
			DataDir:       canon,
			Source:        source,
			Email:         ResolveDataDirIdentity(provider, canon),
			PermissionOK:  permOK,
		}
		if existing, exists := found[key]; !exists || priority > existing.priority {
			found[key] = candidate{account: acc, priority: priority}
		}
	}

	// 1. Scan $HOME/.codex* and $HOME/.claude* directories.
	if entries, err := os.ReadDir(home); err == nil {
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() {
				continue
			}
			switch {
			case strings.HasPrefix(name, ".codex"):
				suggested := strings.TrimPrefix(name, ".")
				if name == ".codex" {
					suggested = "codex-default"
				}
				addCandidate("codex", suggested, filepath.Join(home, name), "~/"+name, 1, false)
			case strings.HasPrefix(name, ".claude"):
				suggested := strings.TrimPrefix(name, ".")
				if name == ".claude" {
					suggested = "claude-default"
				}
				addCandidate("claude", suggested, filepath.Join(home, name), "~/"+name, 1, false)
			}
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
				dir := ExpandHomeRef(home, rawVal)
				if aliasName != "" {
					addCandidate("codex", aliasName, dir, "alias "+aliasName, 2, false)
				} else {
					addCandidate("codex", filepath.Base(dir), dir, "~/"+rcName, 1, false)
				}
			}
			for _, rawVal := range extractShellAssignments(trimmed, "CLAUDE_CONFIG_DIR") {
				dir := ExpandHomeRef(home, rawVal)
				if aliasName != "" {
					addCandidate("claude", aliasName, dir, "alias "+aliasName, 2, false)
				} else {
					addCandidate("claude", filepath.Base(dir), dir, "~/"+rcName, 1, false)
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
			if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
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
					addCandidate("codex", name, ExpandHomeRef(home, rawVal), "wrapper "+name, 3, false)
				}
			}
			if strings.Contains(text, "CLAUDE_CONFIG_DIR=") && strings.Contains(text, "claude") {
				for _, rawVal := range extractShellAssignments(text, "CLAUDE_CONFIG_DIR") {
					addCandidate("claude", name, ExpandHomeRef(home, rawVal), "wrapper "+name, 3, false)
				}
			}
			if strings.Contains(text, "AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1") {
				if rel := parseAgyAppDataDir(text); rel != "" {
					addCandidate("agy", name, filepath.Join(geminiDir, rel), "wrapper "+name, 3, true)
				}
			}
		}
	}

	out := make([]DiscoveredAccount, 0, len(found))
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
