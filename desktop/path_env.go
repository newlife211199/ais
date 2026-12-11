package main

import (
	"ais/core"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// augmentDesktopPath appends standard user and package-manager CLI directories
// to PATH when AIS Desktop is launched from a GUI session (Finder/Spotlight/Dock)
// where launchd/desktop environments only provide minimal system paths.
// Existing PATH entries always keep precedence.
func augmentDesktopPath(env []string, home string) []string {
	existing := core.EnvValue(env, "PATH")
	var outDirs []string
	seen := map[string]bool{}

	addDir := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || !filepath.IsAbs(dir) {
			return
		}
		cleaned := filepath.Clean(dir)
		if seen[cleaned] {
			return
		}
		seen[cleaned] = true
		outDirs = append(outDirs, cleaned)
	}

	for _, d := range filepath.SplitList(existing) {
		addDir(d)
	}

	addIfDir := func(dir string) {
		if dir == "" || !filepath.IsAbs(dir) {
			return
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return
		}
		addDir(dir)
	}

	if home != "" && filepath.IsAbs(home) {
		addIfDir(filepath.Join(home, ".local", "bin"))
		addIfDir(filepath.Join(home, ".antigravity", "antigravity", "bin"))
		addIfDir(filepath.Join(home, ".npm-global", "bin"))
		addIfDir(filepath.Join(home, ".bun", "bin"))
		addIfDir(filepath.Join(home, ".cargo", "bin"))
		addIfDir(filepath.Join(home, "bin"))

		if nvmBins, err := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin")); err == nil && len(nvmBins) > 0 {
			sort.Sort(sort.Reverse(sort.StringSlice(nvmBins)))
			for _, b := range nvmBins {
				addIfDir(b)
			}
		}
	}

	if runtime.GOOS == "darwin" {
		addIfDir("/opt/homebrew/bin")
		addIfDir("/opt/homebrew/sbin")
		addIfDir("/usr/local/bin")
		readPathsFile("/etc/paths", addIfDir)
		if entries, err := os.ReadDir("/etc/paths.d"); err == nil {
			for _, entry := range entries {
				if !entry.IsDir() {
					readPathsFile(filepath.Join("/etc/paths.d", entry.Name()), addIfDir)
				}
			}
		}
	} else if runtime.GOOS == "linux" {
		addIfDir("/usr/local/bin")
		addIfDir("/snap/bin")
	}

	joined := strings.Join(outDirs, string(os.PathListSeparator))
	inAntigravityHost := core.EnvValue(env, "ANTIGRAVITY_AGENT") != "" ||
		core.EnvValue(env, "ANTIGRAVITY_LS_ADDRESS") != "" ||
		core.EnvValue(env, "ANTIGRAVITY_CONVERSATION_ID") != ""
	updated := make([]string, 0, len(env)+1)
	replaced := false
	for _, item := range env {
		k, _, _ := strings.Cut(item, "=")
		// Do not let a parent Antigravity IDE/Agent session's active slot block
		// AIS Desktop from inspecting all Antigravity profiles.
		if inAntigravityHost && (k == "ANTIGRAVITY_APP_DATA_DIR" || k == "AGY_CLI_FORCE_FILE_TOKEN_STORAGE") {
			continue
		}
		if k == "PATH" {
			if !replaced {
				updated = append(updated, "PATH="+joined)
				replaced = true
			}
			continue
		}
		updated = append(updated, item)
	}
	if !replaced {
		updated = append(updated, "PATH="+joined)
	}
	return updated
}

func readPathsFile(path string, add func(string)) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			add(line)
		}
	}
}
